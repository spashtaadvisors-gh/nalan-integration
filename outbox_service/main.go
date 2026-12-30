package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var eventTypePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

const eventGridScope = "https://eventgrid.azure.net/.default"

type settings struct {
	databaseURL       string
	eventGridEndpoint string
	pollInterval      time.Duration
	batchSize         int
}

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:       os.Getenv("DATABASE_URL"),
		eventGridEndpoint: strings.TrimSpace(os.Getenv("EVENT_GRID_TOPIC_ENDPOINT")),
		pollInterval:      2 * time.Second,
		batchSize:         50,
	}
	for name, configured := range map[string]string{
		"DATABASE_URL":              value.databaseURL,
		"EVENT_GRID_TOPIC_ENDPOINT": value.eventGridEndpoint,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	endpoint, err := url.Parse(value.eventGridEndpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" ||
		endpoint.User != nil || endpoint.Fragment != "" {
		return settings{}, fmt.Errorf("EVENT_GRID_TOPIC_ENDPOINT must be an absolute HTTPS URL")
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

type eventGridEvent struct {
	ID          string          `json:"id"`
	Subject     string          `json:"subject"`
	EventType   string          `json:"eventType"`
	EventTime   time.Time       `json:"eventTime"`
	DataVersion string          `json:"dataVersion"`
	Data        json.RawMessage `json:"data"`
}

type eventGridPublisher struct {
	endpoint   string
	credential azcore.TokenCredential
	client     *http.Client
	tokenMu    sync.Mutex
	token      azcore.AccessToken
}

func (publisher *eventGridPublisher) accessToken(ctx context.Context) (string, error) {
	if publisher.credential == nil {
		return "", fmt.Errorf("Event Grid token credential is not configured")
	}

	publisher.tokenMu.Lock()
	defer publisher.tokenMu.Unlock()
	if publisher.token.Token != "" && time.Until(publisher.token.ExpiresOn) > time.Minute {
		return publisher.token.Token, nil
	}

	token, err := publisher.credential.GetToken(ctx, policy.TokenRequestOptions{
		Scopes: []string{eventGridScope},
	})
	if err != nil {
		return "", fmt.Errorf("acquire Microsoft Entra token for Event Grid: %w", err)
	}
	if token.Token == "" || !token.ExpiresOn.After(time.Now()) {
		return "", fmt.Errorf("acquire Microsoft Entra token for Event Grid: credential returned an empty or expired token")
	}
	publisher.token = token
	return token.Token, nil
}

func (publisher *eventGridPublisher) Publish(ctx context.Context, event outboxEvent) error {
	if !eventTypePattern.MatchString(event.EventType) {
		return fmt.Errorf("outbox event %s has invalid Event Grid event type %q", event.EventID, event.EventType)
	}
	if len(event.Payload) == 0 {
		return fmt.Errorf("outbox event %s has an empty payload", event.EventID)
	}
	if !json.Valid(event.Payload) {
		return fmt.Errorf("outbox event %s has invalid JSON payload", event.EventID)
	}
	batch, err := json.Marshal([]eventGridEvent{{
		ID:          event.EventID,
		Subject:     "/deliveries/" + event.AggregateID,
		EventType:   event.EventType,
		EventTime:   event.CreatedAt.UTC(),
		DataVersion: "1.0",
		Data:        json.RawMessage(event.Payload),
	}})
	if err != nil {
		return fmt.Errorf("encode Event Grid event %s: %w", event.EventID, err)
	}
	publishContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	token, err := publisher.accessToken(publishContext)
	if err != nil {
		return fmt.Errorf("authenticate to Event Grid for event %s: %w", event.EventID, err)
	}
	request, err := http.NewRequestWithContext(publishContext, http.MethodPost, publisher.endpoint, bytes.NewReader(batch))
	if err != nil {
		return fmt.Errorf("create Event Grid request for event %s: %w", event.EventID, err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := publisher.client.Do(request)
	if err != nil {
		return fmt.Errorf("send Event Grid event %s: %w", event.EventID, err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Event Grid rejected event %s with HTTP status %d", event.EventID, response.StatusCode)
	}
	return nil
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
				return fmt.Errorf("publish outbox event %s to Event Grid: %w", event.EventID, err)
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

	credential, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return fmt.Errorf("create Azure credential: %w", err)
	}
	sender := &eventGridPublisher{
		endpoint:   value.eventGridEndpoint,
		credential: credential,
		client: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	log.Printf("outbox service started with Event Grid publishing poll_interval=%s batch_size=%d",
		value.pollInterval, value.batchSize)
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
