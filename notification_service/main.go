package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl/scram"
)

const (
	deliveryEventsTopic = "delivery-events"
	retryBaseDelay      = 250 * time.Millisecond
	retryMaxDelay       = 30 * time.Second
)

type settings struct {
	redisURL            string
	redisPrefix         string
	kafkaEndpoint       string
	kafkaUsername       string
	kafkaPassword       string
	kafkaCAFile         string
	consumerGroup       string
	clientCertFile      string
	clientKeyFile       string
	gatewayCAFile       string
	gatewayServerName   string
	internalMTLSEnabled bool
	gatewayToken        string
	authOffLocalMode    bool
}

func loadSettings() (settings, error) {
	authOffLocalMode, err := boolEnvOrDefault("AUTH_OFF_LOCAL_MODE", false)
	if err != nil {
		return settings{}, err
	}
	if authOffLocalMode && strings.ToLower(envOrDefault("APP_ENV", "production")) != "development" {
		return settings{}, errors.New("AUTH_OFF_LOCAL_MODE is allowed only when APP_ENV=development")
	}
	internalMTLSEnabled, err := boolEnvOrDefault("INTERNAL_MTLS_ENABLED", !authOffLocalMode)
	if err != nil {
		return settings{}, err
	}
	if authOffLocalMode && internalMTLSEnabled {
		return settings{}, errors.New("INTERNAL_MTLS_ENABLED must be false when AUTH_OFF_LOCAL_MODE is true")
	}
	value := settings{
		redisURL:            envOrDefault("REDIS_URL", "redis://redis:6379/0"),
		redisPrefix:         envOrDefault("REDIS_CONNECTION_PREFIX", "routerunner:ws"),
		kafkaEndpoint:       envOrDefault("KAFKA_ENDPOINT", "kafka:9092"),
		kafkaUsername:       strings.TrimSpace(os.Getenv("KAFKA_NOTIFICATION_SERVICE_USERNAME")),
		kafkaPassword:       os.Getenv("KAFKA_NOTIFICATION_SERVICE_PASSWORD"),
		kafkaCAFile:         "/run/secrets/kafka-cert",
		consumerGroup:       envOrDefault("KAFKA_NOTIFICATION_CONSUMER_GROUP", "delivery-notifications"),
		clientCertFile:      "/run/secrets/tls-cert",
		clientKeyFile:       "/run/secrets/tls-key",
		gatewayCAFile:       envOrDefault("GATEWAY_TLS_CA_FILE", "/run/secrets/gateway-cert"),
		gatewayServerName:   envOrDefault("GATEWAY_TLS_SERVER_NAME", "websocket-gateway"),
		internalMTLSEnabled: internalMTLSEnabled,
		gatewayToken:        strings.TrimSpace(os.Getenv("NOTIFICATION_SERVICE_TOKEN")),
		authOffLocalMode:    authOffLocalMode,
	}
	for name, configured := range map[string]string{
		"KAFKA_NOTIFICATION_SERVICE_USERNAME": value.kafkaUsername,
		"KAFKA_NOTIFICATION_SERVICE_PASSWORD": value.kafkaPassword,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	if !value.internalMTLSEnabled && !value.authOffLocalMode && value.gatewayToken == "" {
		return settings{}, errors.New("NOTIFICATION_SERVICE_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
	}
	if _, err := redis.ParseURL(value.redisURL); err != nil {
		return settings{}, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	if strings.ContainsAny(value.gatewayServerName, "/?#@") || strings.TrimSpace(value.gatewayServerName) == "" {
		return settings{}, errors.New("GATEWAY_TLS_SERVER_NAME must be a DNS name or IP address")
	}
	if strings.ContainsAny(value.redisPrefix, " \t\r\n") || strings.Trim(value.redisPrefix, ":") == "" {
		return settings{}, errors.New("REDIS_CONNECTION_PREFIX must be a non-empty Redis key prefix")
	}
	if _, err := url.ParseRequestURI("https://" + value.gatewayServerName); err != nil {
		return settings{}, fmt.Errorf("invalid GATEWAY_TLS_SERVER_NAME: %w", err)
	}
	return value, nil
}

func boolEnvOrDefault(name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return value, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

type deliveryEvent struct {
	EventType              string `json:"eventType"`
	EventTypeSnake         string `json:"event_type"`
	DeliveryID             string `json:"deliveryId"`
	DeliveryIDSnake        string `json:"delivery_id"`
	CustomerID             string `json:"customer_id"`
	CustomerIDCamel        string `json:"customerId"`
	DeliveryPartnerID      string `json:"delivery_partner_id"`
	DeliveryPartnerIDCamel string `json:"deliveryPartnerId"`
	PartnerUserID          string `json:"partnerUserId"`
	PartnerUserIDSnake     string `json:"partner_user_id"`
}

func (event deliveryEvent) eventType() string {
	if event.EventType != "" {
		return event.EventType
	}
	return event.EventTypeSnake
}

func (event deliveryEvent) deliveryID() string {
	if event.DeliveryID != "" {
		return event.DeliveryID
	}
	return event.DeliveryIDSnake
}

func (event deliveryEvent) customerID() string {
	if event.CustomerID != "" {
		return event.CustomerID
	}
	return event.CustomerIDCamel
}

func (event deliveryEvent) deliveryPartnerID() string {
	if event.DeliveryPartnerID != "" {
		return event.DeliveryPartnerID
	}
	if event.DeliveryPartnerIDCamel != "" {
		return event.DeliveryPartnerIDCamel
	}
	if event.PartnerUserID != "" {
		return event.PartnerUserID
	}
	return event.PartnerUserIDSnake
}

type gatewayConnection struct {
	ConnectionID string
	UserID       string
	GatewayURL   string
}

type connectionFinder interface {
	FindByUser(context.Context, string) ([]gatewayConnection, error)
}

type redisConnectionFinder struct {
	client *redis.Client
	prefix string
}

func (finder redisConnectionFinder) FindByUser(ctx context.Context, userID string) ([]gatewayConnection, error) {
	indexKey := finder.prefix + ":user:" + userID
	now := time.Now().UnixMilli()
	if err := finder.client.ZRemRangeByScore(ctx, indexKey, "-inf", fmt.Sprint(now)).Err(); err != nil {
		return nil, fmt.Errorf("prune expired connection index for user %s: %w", userID, err)
	}
	connectionIDs, err := finder.client.ZRange(ctx, indexKey, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("read connection index for user %s: %w", userID, err)
	}
	connections := make([]gatewayConnection, 0, len(connectionIDs))
	for _, connectionID := range connectionIDs {
		values, err := finder.client.HGetAll(ctx,
			finder.prefix+":connection:"+connectionID).Result()
		if err != nil {
			return nil, fmt.Errorf("read connection %s from Redis: %w", connectionID, err)
		}
		if len(values) == 0 {
			if err := finder.client.ZRem(ctx, indexKey, connectionID).Err(); err != nil {
				return nil, fmt.Errorf("remove expired connection %s from Redis index: %w", connectionID, err)
			}
			continue
		}
		if values["connection_id"] != connectionID || values["user_id"] != userID {
			return nil, fmt.Errorf("Redis connection index %s contains inconsistent record %s", indexKey, connectionID)
		}
		if strings.TrimSpace(values["gateway_url"]) == "" {
			return nil, fmt.Errorf("Redis connection %s has no gateway URL; reconnect it through an updated gateway", connectionID)
		}
		connections = append(connections, gatewayConnection{
			ConnectionID: connectionID,
			UserID:       userID,
			GatewayURL:   strings.TrimRight(values["gateway_url"], "/"),
		})
	}
	return connections, nil
}

type invalidEventError struct {
	message string
}

func (err invalidEventError) Error() string { return err.message }

type gatewayNotifier interface {
	Notify(context.Context, gatewayConnection, string, json.RawMessage) error
}

type notificationRequest struct {
	ConnectionID string          `json:"connectionId"`
	UserID       string          `json:"userId"`
	Message      json.RawMessage `json:"message"`
}

type httpGatewayNotifier struct {
	client       *http.Client
	serviceToken string
}

func (notifier httpGatewayNotifier) Notify(ctx context.Context, connection gatewayConnection, path string, message json.RawMessage) error {
	requestBody, err := json.Marshal(notificationRequest{
		ConnectionID: connection.ConnectionID,
		UserID:       connection.UserID,
		Message:      message,
	})
	if err != nil {
		return fmt.Errorf("encode gateway notification request: %w", err)
	}
	endpoint := strings.TrimRight(connection.GatewayURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(requestBody)))
	if err != nil {
		return fmt.Errorf("create gateway notification request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if notifier.serviceToken != "" {
		request.Header.Set("Authorization", "Bearer "+notifier.serviceToken)
	}
	response, err := notifier.client.Do(request)
	if err != nil {
		return fmt.Errorf("call gateway %s: %w", endpoint, err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("gateway %s returned HTTP %d", endpoint, response.StatusCode)
	}
	return nil
}

type notificationService struct {
	connections connectionFinder
	notifier    gatewayNotifier
}

func (service notificationService) NotifyEvent(ctx context.Context, message kafka.Message) (bool, error) {
	var event deliveryEvent
	if err := json.Unmarshal(message.Value, &event); err != nil {
		return false, invalidEventError{message: fmt.Sprintf("decode delivery event: %v", err)}
	}
	eventType := event.eventType()
	if !isNotificationEvent(eventType) {
		return false, nil
	}
	recipients, err := service.recipients(event)
	if err != nil {
		return false, err
	}
	if len(recipients) == 0 {
		return false, nil
	}
	for _, recipient := range recipients {
		connections, err := service.connections.FindByUser(ctx, recipient.userID)
		if err != nil {
			return true, fmt.Errorf("find %s connections: %w", recipient.role, err)
		}
		if len(connections) == 0 {
			return true, fmt.Errorf("no active gateway connection for %s %s (%s)",
				recipient.role, recipient.userID, eventType)
		}
		for _, connection := range connections {
			if err := service.notifier.Notify(ctx, connection, recipient.path, message.Value); err != nil {
				return true, fmt.Errorf("notify %s %s connection %s: %w",
					recipient.role, recipient.userID, connection.ConnectionID, err)
			}
		}
	}
	return true, nil
}

func isNotificationEvent(eventType string) bool {
	switch eventType {
	case "OfferSentToPartner", "DeliveryAssigned", "ItemPickedUp",
		"PartnerArrivedAtPickup", "PartnerArrivedAtDropoff", "ItemDelivered",
		"DeliveryCancelled", "DeliveryFailed":
		return true
	default:
		return false
	}
}

type deliveryRecipient struct {
	role   string
	userID string
	path   string
}

func (service notificationService) recipients(event deliveryEvent) ([]deliveryRecipient, error) {
	switch event.eventType() {
	case "OfferSentToPartner":
		partnerID, err := uuid.Parse(event.deliveryPartnerID())
		if err != nil {
			return nil, invalidEventError{message: "event delivery_partner_id must be a UUID"}
		}
		return []deliveryRecipient{{
			role: "partner", userID: partnerID.String(), path: "/offers",
		}}, nil
	case "DeliveryAssigned":
		partnerID, err := uuid.Parse(event.deliveryPartnerID())
		if err != nil {
			return nil, invalidEventError{message: "event delivery_partner_id must be a UUID"}
		}
		recipients := []deliveryRecipient{
			{role: "partner", userID: partnerID.String(), path: "/delivery"},
		}
		if rawCustomerID := event.customerID(); rawCustomerID != "" {
			customerID, err := uuid.Parse(rawCustomerID)
			if err != nil {
				return nil, invalidEventError{message: "event customer_id must be a UUID"}
			}
			recipients = append(recipients, deliveryRecipient{
				role: "customer", userID: customerID.String(), path: "/delivery",
			})
		}
		return recipients, nil
	case "PartnerArrivedAtPickup", "ItemPickedUp", "PartnerArrivedAtDropoff",
		"ItemDelivered", "DeliveryCancelled", "DeliveryFailed":
		customerID, err := uuid.Parse(event.customerID())
		if err != nil {
			return nil, invalidEventError{message: "event customer_id must be a UUID"}
		}
		return []deliveryRecipient{{
			role: "customer", userID: customerID.String(), path: "/delivery",
		}}, nil
	default:
		return nil, nil
	}
}

type messageReader interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
}

func consumeDeliveryEvents(ctx context.Context, reader messageReader, service notificationService) error {
	fetchRetryAttempt := 0
	for {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("fetch delivery event failed; retrying: %v", err)
			if waitForRetry(ctx, fetchRetryAttempt) != nil {
				return nil
			}
			fetchRetryAttempt++
			continue
		}
		fetchRetryAttempt = 0
		retryAttempt := 0
		for {
			handled, err := service.NotifyEvent(ctx, message)
			if err == nil {
				if !handled {
					log.Printf("ignoring unsupported delivery event at partition=%d offset=%d",
						message.Partition, message.Offset)
				}
				break
			}
			var invalid invalidEventError
			if errors.As(err, &invalid) {
				log.Printf("discarding invalid delivery event partition=%d offset=%d: %v",
					message.Partition, message.Offset, err)
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("delivery event notification failed partition=%d offset=%d; retrying: %v",
				message.Partition, message.Offset, err)
			if waitForRetry(ctx, retryAttempt) != nil {
				return nil
			}
			retryAttempt++
		}
		if err := commitWithRetry(ctx, reader, message); err != nil {
			return nil
		}
	}
}

func commitWithRetry(ctx context.Context, reader messageReader, message kafka.Message) error {
	for attempt := 0; ; attempt++ {
		if err := reader.CommitMessages(ctx, message); err == nil {
			return nil
		} else {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("commit delivery event partition=%d offset=%d failed; retrying: %v",
				message.Partition, message.Offset, err)
		}
		if err := waitForRetry(ctx, attempt); err != nil {
			return err
		}
	}
}

func waitForRetry(ctx context.Context, attempt int) error {
	delay := retryBaseDelay
	for range attempt {
		if delay >= retryMaxDelay/2 {
			delay = retryMaxDelay
			break
		}
		delay *= 2
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func newKafkaReader(value settings) (*kafka.Reader, error) {
	mechanism, err := scram.Mechanism(scram.SHA512, value.kafkaUsername, value.kafkaPassword)
	if err != nil {
		return nil, fmt.Errorf("create Kafka SCRAM mechanism: %w", err)
	}
	caPEM, err := os.ReadFile(value.kafkaCAFile)
	if err != nil {
		return nil, fmt.Errorf("read Kafka CA file: %w", err)
	}
	rootCAs := x509.NewCertPool()
	if !rootCAs.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("Kafka CA file contains no valid certificates")
	}
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{value.kafkaEndpoint},
		Topic:       deliveryEventsTopic,
		GroupID:     value.consumerGroup,
		StartOffset: kafka.FirstOffset,
		Dialer: &kafka.Dialer{
			Timeout:       10 * time.Second,
			SASLMechanism: mechanism,
			TLS:           &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: rootCAs},
		},
	}), nil
}

func newGatewayHTTPClient(value settings) (*http.Client, error) {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: value.gatewayServerName}
	if value.internalMTLSEnabled {
		certificate, err := tls.LoadX509KeyPair(value.clientCertFile, value.clientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("load notification service TLS certificate and key: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{certificate}
	} else if !value.authOffLocalMode && strings.TrimSpace(value.gatewayToken) == "" {
		return nil, errors.New("NOTIFICATION_SERVICE_TOKEN is required when internal mTLS is disabled")
	}
	caPEM, err := os.ReadFile(value.gatewayCAFile)
	if err != nil {
		return nil, fmt.Errorf("read gateway TLS CA file: %w", err)
	}
	rootCAs := x509.NewCertPool()
	if !rootCAs.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("gateway TLS CA file contains no valid certificates")
	}
	tlsConfig.RootCAs = rootCAs
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: tlsConfig},
	}, nil
}

func run(ctx context.Context) error {
	value, err := loadSettings()
	if err != nil {
		return err
	}
	redisOptions, err := redis.ParseURL(value.redisURL)
	if err != nil {
		return fmt.Errorf("parse REDIS_URL: %w", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	httpClient, err := newGatewayHTTPClient(value)
	if err != nil {
		return err
	}
	defer httpClient.CloseIdleConnections()
	reader, err := newKafkaReader(value)
	if err != nil {
		return err
	}
	defer reader.Close()

	service := notificationService{
		connections: redisConnectionFinder{client: redisClient, prefix: value.redisPrefix},
		notifier:    httpGatewayNotifier{client: httpClient, serviceToken: value.gatewayToken},
	}
	log.Printf("notification service started topic=%s consumer_group=%s",
		deliveryEventsTopic, value.consumerGroup)
	return consumeDeliveryEvents(ctx, reader, service)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
