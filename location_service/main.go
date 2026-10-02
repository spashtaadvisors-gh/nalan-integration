package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl/scram"
)

const locationTopic = "partner-location"

const (
	retryBaseDelay = 250 * time.Millisecond
	retryMaxDelay  = 30 * time.Second
)

const upsertLocationScript = `
local current = redis.call("HGET", KEYS[2], ARGV[1])
if current then
  local currentMillis = string.match(current, "^%d+$")
  if currentMillis then
    if tonumber(currentMillis) >= tonumber(ARGV[5]) then
      return 0
    end
  elseif current >= ARGV[4] then
    return 0
  end
end
redis.call("GEOADD", KEYS[1], ARGV[2], ARGV[3], ARGV[1])
redis.call("HSET", KEYS[2], ARGV[1], ARGV[4])
return 1
`

type settings struct {
	redisURL      string
	geoKey        string
	timestampKey  string
	kafkaEndpoint string
	kafkaUsername string
	kafkaPassword string
	kafkaCAFile   string
	consumerGroup string
}

func loadSettings() (settings, error) {
	value := settings{
		redisURL:      envOrDefault("REDIS_URL", "redis://redis:6379/0"),
		geoKey:        envOrDefault("REDIS_PARTNER_GEO_KEY", "routerunner:partners:locations"),
		timestampKey:  envOrDefault("REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY", "partner-location-updated-at"),
		kafkaEndpoint: envOrDefault("KAFKA_ENDPOINT", "kafka:9092"),
		kafkaUsername: strings.TrimSpace(os.Getenv("KAFKA_LOCATION_SERVICE_USERNAME")),
		kafkaPassword: os.Getenv("KAFKA_LOCATION_SERVICE_PASSWORD"),
		kafkaCAFile:   envOrDefault("KAFKA_SSL_CA_FILE", "/run/secrets/kafka/ca.crt"),
		consumerGroup: envOrDefault("KAFKA_LOCATION_CONSUMER_GROUP", "location-service"),
	}
	for name, configured := range map[string]string{
		"KAFKA_LOCATION_SERVICE_USERNAME": value.kafkaUsername,
		"KAFKA_LOCATION_SERVICE_PASSWORD": value.kafkaPassword,
		"KAFKA_SSL_CA_FILE":               value.kafkaCAFile,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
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

type partnerLocation struct {
	PartnerID string    `json:"partnerId"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Timestamp time.Time `json:"timestamp"`
}

type locationStore interface {
	Upsert(context.Context, partnerLocation) (bool, error)
}

type redisLocationStore struct {
	client       *redis.Client
	geoKey       string
	timestampKey string
}

func (store redisLocationStore) Upsert(ctx context.Context, location partnerLocation) (bool, error) {
	timestamp := location.Timestamp.UTC().Format("2006-01-02T15:04:05.000000000Z")
	result, err := store.client.Eval(ctx, upsertLocationScript,
		[]string{store.geoKey, store.timestampKey},
		location.PartnerID,
		location.Longitude,
		location.Latitude,
		timestamp,
		location.Timestamp.UnixMilli(),
	).Int()
	if err != nil {
		return false, fmt.Errorf("atomically upsert partner location in Redis: %w", err)
	}
	return result == 1, nil
}

func decodeLocation(message kafka.Message) (partnerLocation, error) {
	key := string(message.Key)
	var location partnerLocation
	if err := json.Unmarshal(message.Value, &location); err != nil {
		return partnerLocation{}, fmt.Errorf("decode location event: %w", err)
	}
	keyPartnerID, err := uuid.Parse(key)
	if err != nil {
		return partnerLocation{}, fmt.Errorf("Kafka key must be delivery_partner_id UUID: %w", err)
	}
	payloadPartnerID, err := uuid.Parse(location.PartnerID)
	if err != nil {
		return partnerLocation{}, fmt.Errorf("partnerId must be a UUID: %w", err)
	}
	if payloadPartnerID != keyPartnerID {
		return partnerLocation{}, fmt.Errorf("Kafka key %q does not match payload partnerId %q", key, location.PartnerID)
	}
	location.PartnerID = payloadPartnerID.String()
	if math.IsNaN(location.Latitude) || math.IsInf(location.Latitude, 0) ||
		location.Latitude < -90 || location.Latitude > 90 {
		return partnerLocation{}, errors.New("latitude must be between -90 and 90")
	}
	if math.IsNaN(location.Longitude) || math.IsInf(location.Longitude, 0) ||
		location.Longitude < -180 || location.Longitude > 180 {
		return partnerLocation{}, errors.New("longitude must be between -180 and 180")
	}
	if location.Timestamp.IsZero() {
		return partnerLocation{}, errors.New("timestamp is required and must be RFC3339")
	}
	location.Timestamp = location.Timestamp.UTC()
	return location, nil
}

type messageReader interface {
	FetchMessage(context.Context) (kafka.Message, error)
	CommitMessages(context.Context, ...kafka.Message) error
}

func consumeLocations(ctx context.Context, reader messageReader, store locationStore) error {
	for {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("fetch partner location message failed; retrying: %v", err)
			if err := waitForRetry(ctx, 0); err != nil {
				return nil
			}
			continue
		}
		location, err := decodeLocation(message)
		if err != nil {
			log.Printf("rejecting invalid partner location message topic=%s partition=%d offset=%d: %v",
				message.Topic, message.Partition, message.Offset, err)
			if err := commitWithRetry(ctx, reader, message); err != nil {
				return nil
			}
			continue
		}
		retryAttempt := 0
		var updated bool
		for {
			updated, err = store.Upsert(ctx, location)
			if err == nil {
				break
			}
			log.Printf("upsert partner location failed partner_id=%s topic=%s partition=%d offset=%d; retrying: %v",
				location.PartnerID, message.Topic, message.Partition, message.Offset, err)
			if err := waitForRetry(ctx, retryAttempt); err != nil {
				return nil
			}
			retryAttempt++
		}
		if err := commitWithRetry(ctx, reader, message); err != nil {
			return nil
		}
		if updated {
			log.Printf("updated partner location partner_id=%s", location.PartnerID)
		}
	}
}

func commitWithRetry(ctx context.Context, reader messageReader, message kafka.Message) error {
	retryAttempt := 0
	for {
		if err := reader.CommitMessages(ctx, message); err == nil {
			return nil
		} else {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("commit partner location message failed topic=%s partition=%d offset=%d; retrying: %v",
				message.Topic, message.Partition, message.Offset, err)
		}
		if err := waitForRetry(ctx, retryAttempt); err != nil {
			return err
		}
		retryAttempt++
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
		Topic:       locationTopic,
		GroupID:     value.consumerGroup,
		StartOffset: kafka.FirstOffset,
		Dialer: &kafka.Dialer{
			Timeout:       10 * time.Second,
			SASLMechanism: mechanism,
			TLS:           &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: rootCAs},
		},
	}), nil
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
	for retryAttempt := 0; ; retryAttempt++ {
		if err := redisClient.Ping(ctx).Err(); err == nil {
			break
		} else if ctx.Err() != nil {
			return nil
		} else {
			log.Printf("connect to Redis failed; retrying: %v", err)
		}
		if err := waitForRetry(ctx, retryAttempt); err != nil {
			return nil
		}
	}
	reader, err := newKafkaReader(value)
	if err != nil {
		return err
	}
	defer reader.Close()

	log.Printf("location service started topic=%s consumer_group=%s redis_geo_key=%s",
		locationTopic, value.consumerGroup, value.geoKey)
	return consumeLocations(ctx, reader, redisLocationStore{
		client:       redisClient,
		geoKey:       value.geoKey,
		timestampKey: value.timestampKey,
	})
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
