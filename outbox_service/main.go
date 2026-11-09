package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl/scram"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var topicPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)

type settings struct {
	databaseURL   string
	kafkaEndpoint string
	kafkaUsername string
	kafkaPassword string
	kafkaCAFile   string
	pollInterval  time.Duration
	batchSize     int
}

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:   os.Getenv("DATABASE_URL"),
		kafkaEndpoint: envOrDefault("KAFKA_ENDPOINT", "kafka:9092"),
		kafkaUsername: os.Getenv("KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME"),
		kafkaPassword: os.Getenv("KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD"),
		kafkaCAFile:   envOrDefault("KAFKA_SSL_CA_FILE", "/run/secrets/kafka/kafka-broker_pubk.crt"),
		pollInterval:  2 * time.Second,
		batchSize:     50,
	}
	for name, configured := range map[string]string{
		"DATABASE_URL":                         value.databaseURL,
		"KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME": value.kafkaUsername,
		"KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD": value.kafkaPassword,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	if raw := strings.TrimSpace(os.Getenv("OUTBOX_POLL_INTERVAL")); raw != "" {
		interval, err := time.ParseDuration(raw)
		if err != nil || interval <= 0 {
			return settings{}, fmt.Errorf("OUTBOX_POLL_INTERVAL must be a positive duration")
		}
		value.pollInterval = interval
	}
	if raw := strings.TrimSpace(os.Getenv("OUTBOX_BATCH_SIZE")); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil || size < 1 || size > 1000 {
			return settings{}, fmt.Errorf("OUTBOX_BATCH_SIZE must be an integer from 1 to 1000")
		}
		value.batchSize = size
	}
	return value, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

type outboxEvent struct {
	EventID     string    `gorm:"column:event_id;primaryKey"`
	AggregateID string    `gorm:"column:aggregate_id"`
	EventType   string    `gorm:"column:event_type"`
	Payload     []byte    `gorm:"column:payload"`
	CreatedAt   time.Time `gorm:"column:created_at"`
}

func (outboxEvent) TableName() string { return "outbox_events" }

type publisher interface {
	Publish(context.Context, outboxEvent) error
}

type kafkaWriter interface {
	WriteMessages(context.Context, ...kafka.Message) error
}

type kafkaPublisher struct {
	writer kafkaWriter
}

func topicForEventType(eventType string) string {
	switch eventType {
	case "DeliveryRequested", "OfferSentToPartner", "OfferAcceptedByPartner",
		"OfferRejectedByPartner", "OfferExpired", "DeliveryAssigned",
		"PartnerArrivedAtPickup", "ItemPickedUp", "PartnerArrivedAtDropoff",
		"ItemDelivered", "DeliveryCancelled", "DeliveryFailed":
		return "delivery-events"
	default:
		return eventType
	}
}

func (publisher kafkaPublisher) Publish(ctx context.Context, event outboxEvent) error {
	topic := topicForEventType(event.EventType)
	if !topicPattern.MatchString(topic) {
		return fmt.Errorf("outbox event %s has invalid Kafka topic %q", event.EventID, topic)
	}
	if len(event.Payload) == 0 {
		return fmt.Errorf("outbox event %s has an empty payload", event.EventID)
	}
	publishContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return publisher.writer.WriteMessages(publishContext, kafka.Message{
		Topic: topic,
		Key:   []byte(event.AggregateID),
		Value: event.Payload,
		Time:  event.CreatedAt,
	})
}

func newKafkaPublisher(value settings) (*kafka.Writer, error) {
	mechanism, err := scram.Mechanism(scram.SHA512, value.kafkaUsername, value.kafkaPassword)
	if err != nil {
		return nil, fmt.Errorf("create Kafka SCRAM mechanism: %w", err)
	}
	tlsConfig, err := newKafkaTLSConfig(value.kafkaCAFile)
	if err != nil {
		return nil, err
	}
	return &kafka.Writer{
		Addr:         kafka.TCP(value.kafkaEndpoint),
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		Async:        false,
		Transport: &kafka.Transport{
			SASL:        mechanism,
			TLS:         tlsConfig,
			DialTimeout: 10 * time.Second,
		},
	}, nil
}

func newKafkaTLSConfig(caFile string) (*tls.Config, error) {
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read Kafka CA certificate %q: %w", caFile, err)
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("load system CA certificates: %w", err)
	}
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("Kafka CA certificate file %q contains no valid PEM certificates", caFile)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, nil
}

func publishBatch(ctx context.Context, database *gorm.DB, sender publisher, batchSize int) (int, error) {
	publishedCount := 0
	err := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var events []outboxEvent
		if err := transaction.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("published = ?", false).
			Order("created_at ASC, event_id ASC").
			Limit(batchSize).
			Find(&events).Error; err != nil {
			return fmt.Errorf("load unpublished outbox events: %w", err)
		}
		for _, event := range events {
			if err := sender.Publish(ctx, event); err != nil {
				return fmt.Errorf("publish outbox event %s to %s: %w", event.EventID, topicForEventType(event.EventType), err)
			}
			now := time.Now().UTC()
			result := transaction.Model(&outboxEvent{}).
				Where("event_id = ? AND published = ?", event.EventID, false).
				Updates(map[string]any{"published": true, "published_at": now})
			if result.Error != nil {
				return fmt.Errorf("mark outbox event %s published: %w", event.EventID, result.Error)
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("mark outbox event %s published: expected one updated row, got %d", event.EventID, result.RowsAffected)
			}
			publishedCount++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return publishedCount, nil
}

func normalizeDatabaseURL(databaseURL string) string {
	if strings.HasPrefix(databaseURL, "postgresql+asyncpg://") {
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql+asyncpg://")
	}
	if strings.HasPrefix(databaseURL, "postgresql://") {
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql://")
	}
	return databaseURL
}

type batchPublisher func(context.Context, int) (int, error)

func runOutboxWorker(ctx context.Context, publish batchPublisher, batchSize int, pollInterval time.Duration) error {
	for {
		count, err := publish(ctx, batchSize)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("outbox batch failed; pending events will be retried: %v", err)
		} else if count > 0 {
			log.Printf("published %d outbox events", count)
			continue
		}

		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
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

	writer, err := newKafkaPublisher(value)
	if err != nil {
		return err
	}
	defer func() {
		if err := writer.Close(); err != nil {
			log.Printf("close Kafka writer: %v", err)
		}
	}()
	sender := kafkaPublisher{writer: writer}

	log.Printf("outbox service started endpoint=%s poll_interval=%s batch_size=%d",
		value.kafkaEndpoint, value.pollInterval, value.batchSize)
	return runOutboxWorker(ctx,
		func(ctx context.Context, batchSize int) (int, error) {
			return publishBatch(ctx, database, sender, batchSize)
		},
		value.batchSize,
		value.pollInterval,
	)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
