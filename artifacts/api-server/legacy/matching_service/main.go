package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl/scram"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type settings struct {
	databaseURL           string
	redisURL              string
	kafkaEndpoint         string
	kafkaUsername         string
	kafkaPassword         string
	kafkaCAFile           string
	listenAddress         string
	serverCertificateFile string
	serverKeyFile         string
	gatewayCAFile         string
	locationKey           string
	locationTimestampKey  string
	availabilityKey       string
	locationMaxAge        time.Duration
	offerTTL              time.Duration
	internalMTLSEnabled   bool
	matchingServiceToken  string
	authOffLocalMode      bool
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
		databaseURL:           os.Getenv("DATABASE_URL"),
		redisURL:              envOrDefault("REDIS_URL", "redis://redis:6379/0"),
		kafkaEndpoint:         envOrDefault("KAFKA_ENDPOINT", "kafka:9092"),
		kafkaUsername:         os.Getenv("KAFKA_MATCHING_SERVICE_USERNAME"),
		kafkaPassword:         os.Getenv("KAFKA_MATCHING_SERVICE_PASSWORD"),
		kafkaCAFile:           envOrDefault("KAFKA_SSL_CA_FILE", "/run/secrets/kafka/ca.crt"),
		listenAddress:         envOrDefault("LISTEN_ADDR", ":8443"),
		serverCertificateFile: "/run/secrets/tls-cert",
		serverKeyFile:         "/run/secrets/tls-key",
		gatewayCAFile:         "/run/secrets/gateway-cert",
		locationKey:           envOrDefault("REDIS_PARTNER_GEO_KEY", "routerunner:partners:locations"),
		locationTimestampKey:  envOrDefault("REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY", "partner-location-updated-at"),
		availabilityKey:       envOrDefault("REDIS_AVAILABLE_PARTNERS_KEY", "available-partners"),
		locationMaxAge:        2 * time.Minute,
		offerTTL:              60 * time.Second,
		internalMTLSEnabled:   internalMTLSEnabled,
		matchingServiceToken:  strings.TrimSpace(os.Getenv("MATCHING_SERVICE_TOKEN")),
		authOffLocalMode:      authOffLocalMode,
	}
	for name, configured := range map[string]string{
		"DATABASE_URL":                    value.databaseURL,
		"KAFKA_MATCHING_SERVICE_USERNAME": value.kafkaUsername,
		"KAFKA_MATCHING_SERVICE_PASSWORD": value.kafkaPassword,
		"KAFKA_SSL_CA_FILE":               value.kafkaCAFile,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	if raw := strings.TrimSpace(os.Getenv("PARTNER_LOCATION_MAX_AGE")); raw != "" {
		duration, err := time.ParseDuration(raw)
		if err != nil || duration <= 0 {
			return settings{}, errors.New("PARTNER_LOCATION_MAX_AGE must be a positive duration")
		}
		value.locationMaxAge = duration
	}
	if raw := strings.TrimSpace(os.Getenv("OFFER_TTL")); raw != "" {
		duration, err := time.ParseDuration(raw)
		if err != nil || duration <= 0 {
			return settings{}, errors.New("OFFER_TTL must be a positive duration")
		}
		value.offerTTL = duration
	}
	if !value.internalMTLSEnabled && !value.authOffLocalMode && value.matchingServiceToken == "" {
		return settings{}, errors.New("MATCHING_SERVICE_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
	}
	if _, err := redis.ParseURL(value.redisURL); err != nil {
		return settings{}, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	return value, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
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

func normalizeDatabaseURL(databaseURL string) string {
	switch {
	case strings.HasPrefix(databaseURL, "postgresql+asyncpg://"):
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql+asyncpg://")
	case strings.HasPrefix(databaseURL, "postgresql://"):
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql://")
	default:
		return databaseURL
	}
}

func newKafkaReader(value settings, topic, group string) (*kafka.Reader, error) {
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
		Topic:       topic,
		GroupID:     group,
		StartOffset: kafka.FirstOffset,
		Dialer: &kafka.Dialer{
			Timeout:       10 * time.Second,
			SASLMechanism: mechanism,
			TLS:           &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: rootCAs},
		},
	}), nil
}

func newServerTLSConfig(value settings) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(value.serverCertificateFile, value.serverKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load matching service TLS certificate and key: %w", err)
	}
	caPEM, err := os.ReadFile(value.gatewayCAFile)
	if err != nil {
		return nil, fmt.Errorf("read gateway client CA file: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("gateway client CA file contains no valid certificates")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{certificate},
		ClientCAs:    clientCAs,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}, nil
}

func run(ctx context.Context) error {
	value, err := loadSettings()
	if err != nil {
		return err
	}
	database, err := gorm.Open(postgres.Open(normalizeDatabaseURL(value.databaseURL)), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	sqlDatabase, err := database.DB()
	if err != nil {
		return fmt.Errorf("get database connection pool: %w", err)
	}
	defer sqlDatabase.Close()

	redisOptions, err := redis.ParseURL(value.redisURL)
	if err != nil {
		return fmt.Errorf("parse REDIS_URL: %w", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("connect to Redis: %w", err)
	}

	deliveryReader, err := newKafkaReader(value, deliveryEventsTopic, "delivery-matching")
	if err != nil {
		return err
	}
	defer deliveryReader.Close()
	var tlsConfig *tls.Config
	if value.internalMTLSEnabled {
		tlsConfig, err = newServerTLSConfig(value)
		if err != nil {
			return err
		}
	}
	service := matchingService{db: database, redis: redisClient, config: value}
	server := &http.Server{
		Addr: value.listenAddress,
		Handler: newRouter(api{
redis:               redisClient,
availabilityKey:     value.availabilityKey,
			db:                  database,
			disableInternalMTLS: !value.internalMTLSEnabled,
			serviceToken:        value.matchingServiceToken,
			authOffLocalMode:    value.authOffLocalMode,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		TLSConfig:         tlsConfig,
	}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	workerErrors := make(chan error, 1)
	go func() { workerErrors <- service.consumeDeliveryEvents(workerCtx, deliveryReader) }()
	serverErrors := make(chan error, 1)
	go func() {
		var serveErr error
		if value.internalMTLSEnabled {
			log.Printf("matching API listening with gateway mTLS on %s", value.listenAddress)
			serveErr = server.ListenAndServeTLS("", "")
		} else {
			log.Printf("matching API listening over private Docker HTTP on %s", value.listenAddress)
			serveErr = server.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serverErrors <- fmt.Errorf("serve matching API: %w", serveErr)
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-workerErrors:
		if ctx.Err() == nil && err != nil {
			runErr = fmt.Errorf("matching Kafka worker stopped: %w", err)
		}
	case err := <-serverErrors:
		runErr = err
	}
	cancelWorkers()
	_ = deliveryReader.Close()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("matching API shutdown failed: %v", err)
	}
	return runErr
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
