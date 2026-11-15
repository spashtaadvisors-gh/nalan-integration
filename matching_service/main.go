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
	"strings"
	"sync"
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
	locationKey           string
	locationTimestampKey  string
	availabilityKey       string
	locationMaxAge        time.Duration
	offerTTL              time.Duration
}

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:           os.Getenv("DATABASE_URL"),
		redisURL:              envOrDefault("REDIS_URL", "redis://redis:6379/0"),
		kafkaEndpoint:         envOrDefault("KAFKA_ENDPOINT", "kafka:9092"),
		kafkaUsername:         os.Getenv("KAFKA_MATCHING_SERVICE_USERNAME"),
		kafkaPassword:         os.Getenv("KAFKA_MATCHING_SERVICE_PASSWORD"),
		kafkaCAFile:           envOrDefault("KAFKA_SSL_CA_FILE", "/run/secrets/kafka/kafka-broker_pubk.crt"),
		listenAddress:         envOrDefault("LISTEN_ADDR", ":8443"),
		serverCertificateFile: "/run/secrets/tls-cert",
		serverKeyFile:         "/run/secrets/tls-key",
		locationKey:           envOrDefault("REDIS_PARTNER_GEO_KEY", "routerunner:partners:locations"),
		locationTimestampKey:  envOrDefault("REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY", "partner-location-updated-at"),
		availabilityKey:       envOrDefault("REDIS_AVAILABLE_PARTNERS_KEY", "available-partners"),
		locationMaxAge:        60 * time.Minute,
		offerTTL:              60 * time.Second,
	}
	for name, configured := range map[string]string{
		"DATABASE_URL":                    value.databaseURL,
		"KAFKA_MATCHING_SERVICE_USERNAME": value.kafkaUsername,
		"KAFKA_MATCHING_SERVICE_PASSWORD": value.kafkaPassword,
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
	dialer, err := newKafkaDialer(value)
	if err != nil {
		return nil, err
	}
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{value.kafkaEndpoint},
		Topic:       topic,
		GroupID:     group,
		StartOffset: kafka.FirstOffset,
		Dialer:      dialer,
	}), nil
}

func newKafkaPartitionReader(value settings, topic string, partition int, offset int64) (*kafka.Reader, error) {
	dialer, err := newKafkaDialer(value)
	if err != nil {
		return nil, err
	}
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{value.kafkaEndpoint},
		Topic:       topic,
		Partition:   partition,
		StartOffset: kafka.FirstOffset,
		Dialer:      dialer,
	})
	if err := reader.SetOffset(offset); err != nil {
		closeErr := reader.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("seek Kafka reader to offset %d: %w (close reader: %v)", offset, err, closeErr)
		}
		return nil, fmt.Errorf("seek Kafka reader to offset %d: %w", offset, err)
	}
	return reader, nil
}

func newKafkaDialer(value settings) (*kafka.Dialer, error) {
	mechanism, err := scram.Mechanism(scram.SHA512, value.kafkaUsername, value.kafkaPassword)
	if err != nil {
		return nil, fmt.Errorf("create Kafka SCRAM mechanism: %w", err)
	}
	tlsConfig, err := newKafkaTLSConfig(value.kafkaCAFile)
	if err != nil {
		return nil, err
	}
	return &kafka.Dialer{
		Timeout:       10 * time.Second,
		SASLMechanism: mechanism,
		TLS:           tlsConfig,
	}, nil
}

func newKafkaWriter(value settings) (*kafka.Writer, error) {
	dialer, err := newKafkaDialer(value)
	if err != nil {
		return nil, err
	}
	return &kafka.Writer{
		Addr:         kafka.TCP(value.kafkaEndpoint),
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		Async:        false,
		Transport: &kafka.Transport{
			SASL:        dialer.SASLMechanism,
			TLS:         dialer.TLS,
			DialTimeout: dialer.Timeout,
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

func newServerTLSConfig(value settings) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(value.serverCertificateFile, value.serverKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load matching service TLS certificate and key: %w", err)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{certificate},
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
	retryStateReader, err := newKafkaPartitionReader(value, matchingRetryStateTopic, 0, kafka.FirstOffset)
	if err != nil {
		return err
	}
	defer retryStateReader.Close()
	retryStateWriter, err := newKafkaWriter(value)
	if err != nil {
		return err
	}
	defer func() {
		if err := retryStateWriter.Close(); err != nil {
			log.Printf("close matching retry-state Kafka writer: %v", err)
		}
	}()
	tlsConfig, err := newServerTLSConfig(value)
	if err != nil {
		return err
	}
	service := matchingService{
		db: database, redis: redisClient, retryStateWriter: retryStateWriter, config: value,
		retryStateMu: &sync.Mutex{},
	}
	server := &http.Server{
		Addr:              value.listenAddress,
		Handler:           newRouter(api{db: database}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		TLSConfig:         tlsConfig,
	}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	workerErrors := make(chan error, 2)
	go func() { workerErrors <- service.consumeDeliveryEvents(workerCtx, deliveryReader) }()
	go func() { workerErrors <- service.consumeRetryStates(workerCtx, retryStateReader) }()
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("matching API listening with TLS on %s", value.listenAddress)
		if err := server.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- fmt.Errorf("serve matching API: %w", err)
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
