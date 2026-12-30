package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type recordingPublisher struct {
	events []outboxEvent
	err    error
}

type recordingTokenCredential struct {
	calls  int
	scopes []string
	err    error
}

func (credential *recordingTokenCredential) GetToken(_ context.Context, options policy.TokenRequestOptions) (azcore.AccessToken, error) {
	credential.calls++
	credential.scopes = options.Scopes
	if credential.err != nil {
		return azcore.AccessToken{}, credential.err
	}
	return azcore.AccessToken{Token: "entra-token", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func (publisher *recordingPublisher) Publish(_ context.Context, event outboxEvent) error {
	publisher.events = append(publisher.events, event)
	return publisher.err
}

func TestEventGridPublisherSendsEventGridSchema(t *testing.T) {
	var received []eventGridEvent
	requestCount := 0
	credential := &recordingTokenCredential{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount++
		if got := request.Header.Get("Authorization"); got != "Bearer entra-token" {
			t.Errorf("Authorization = %q, want bearer token", got)
		}
		if got := request.Header.Get("aeg-sas-key"); got != "" {
			t.Errorf("aeg-sas-key = %q, want no topic key", got)
		}
		if got := request.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		var batch []eventGridEvent
		if err := json.NewDecoder(request.Body).Decode(&batch); err != nil {
			t.Errorf("decode Event Grid batch: %v", err)
		}
		received = append(received, batch...)
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	publisher := &eventGridPublisher{
		endpoint: server.URL, credential: credential, client: server.Client(),
	}
	event := outboxEvent{
		EventID:     "event",
		AggregateID: "delivery",
		EventType:   "DeliveryRequested",
		Payload:     []byte(`{"eventType":"DeliveryRequested"}`),
		CreatedAt:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}

	if err := publisher.Publish(context.Background(), event); err != nil {
		t.Fatalf("Publish returned error: %v", err)
	}
	if err := publisher.Publish(context.Background(), event); err != nil {
		t.Fatalf("second Publish returned error: %v", err)
	}
	if requestCount != 2 || len(received) != 2 {
		t.Fatalf("published requests/events = %d/%d, want 2/2", requestCount, len(received))
	}
	if credential.calls != 1 {
		t.Fatalf("credential calls = %d, want cached token to be reused", credential.calls)
	}
	if len(credential.scopes) != 1 || credential.scopes[0] != eventGridScope {
		t.Fatalf("credential scopes = %v, want %q", credential.scopes, eventGridScope)
	}
	got := received[0]
	if got.ID != event.EventID || got.EventType != event.EventType ||
		got.Subject != "/deliveries/"+event.AggregateID ||
		string(got.Data) != string(event.Payload) ||
		got.DataVersion != "1.0" || !got.EventTime.Equal(event.CreatedAt) {
		t.Errorf("unexpected Event Grid event: %+v", got)
	}
}

func TestEventGridPublisherRejectsNonSuccessStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	publisher := &eventGridPublisher{
		endpoint: server.URL, credential: &recordingTokenCredential{}, client: server.Client(),
	}
	if err := publisher.Publish(context.Background(), outboxEvent{
		EventID: "event", EventType: "DeliveryRequested", Payload: []byte(`{}`),
	}); err == nil {
		t.Fatal("expected Event Grid error response to be returned")
	}
}

func TestEventGridPublisherRejectsInvalidEventTypesAndPayloads(t *testing.T) {
	publisher := eventGridPublisher{}
	tests := []struct {
		name  string
		event outboxEvent
	}{
		{name: "empty event type", event: outboxEvent{EventID: "event", Payload: []byte(`{}`)}},
		{name: "invalid event type", event: outboxEvent{EventID: "event", EventType: "bad type", Payload: []byte(`{}`)}},
		{name: "empty payload", event: outboxEvent{EventID: "event", EventType: "delivery.requested.v1"}},
		{name: "invalid JSON", event: outboxEvent{EventID: "event", EventType: "DeliveryRequested", Payload: []byte(`{`)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := publisher.Publish(context.Background(), test.event)
			if err == nil {
				t.Fatal("expected invalid outbox event to be rejected")
			}
		})
	}
}

func TestNormalizeDatabaseURL(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{
			input: "postgresql+asyncpg://app:secret@postgres:5432/routerunner",
			want:  "postgres://app:secret@postgres:5432/routerunner",
		},
		{
			input: "postgresql://app:secret@postgres:5432/routerunner",
			want:  "postgres://app:secret@postgres:5432/routerunner",
		},
		{
			input: "postgres://app:secret@postgres:5432/routerunner",
			want:  "postgres://app:secret@postgres:5432/routerunner",
		},
	}
	for _, test := range tests {
		if got := normalizeDatabaseURL(test.input); got != test.want {
			t.Errorf("normalizeDatabaseURL(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestLoadSettingsValidatesWorkerConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("EVENT_GRID_TOPIC_ENDPOINT", "https://example.eventgrid.azure.net/api/events?api-version=2018-01-01")
	t.Setenv("OUTBOX_POLL_INTERVAL", "500ms")
	t.Setenv("OUTBOX_BATCH_SIZE", "12")

	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.pollInterval != 500*time.Millisecond || value.batchSize != 12 {
		t.Fatalf("unexpected worker settings: interval=%s batch=%d", value.pollInterval, value.batchSize)
	}
}

func TestLoadSettingsRejectsInvalidBatchConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("EVENT_GRID_TOPIC_ENDPOINT", "https://example.eventgrid.azure.net/api/events?api-version=2018-01-01")
	t.Setenv("OUTBOX_BATCH_SIZE", "0")

	if _, err := loadSettings(); err == nil {
		t.Fatal("expected invalid batch size to be rejected")
	}
}

func TestLoadSettingsRequiresHTTPSForEventGrid(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("EVENT_GRID_TOPIC_ENDPOINT", "http://example.eventgrid.azure.net/api/events")

	if _, err := loadSettings(); err == nil {
		t.Fatal("expected non-HTTPS Event Grid endpoint to be rejected")
	}
}

func TestRecordingPublisherPropagatesErrors(t *testing.T) {
	wantErr := errors.New("broker unavailable")
	publisher := recordingPublisher{err: wantErr}
	err := publisher.Publish(context.Background(), outboxEvent{EventID: "event"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Publish error = %v, want %v", err, wantErr)
	}
}

func TestPublishBatchPublishesThenMarksEventPublished(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()

	eventID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	aggregateID := "c886a5c7-8ded-49cb-8aa4-a2c226cc2bbf"
	payload := []byte(`{"event_id":"7d047326-3289-4a6e-88db-c35ed10865b2"}`)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "outbox_events".*FOR UPDATE SKIP LOCKED`).
		WithArgs(false, 10).
		WillReturnRows(sqlmock.NewRows([]string{
			"event_id", "aggregate_id", "event_type", "payload", "created_at",
		}).AddRow(eventID, aggregateID, "DeliveryRequested", payload, time.Now()))
	mock.ExpectExec(`UPDATE "outbox_events"`).
		WithArgs(true, sqlmock.AnyArg(), eventID, false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	sender := &recordingPublisher{}
	count, err := publishBatch(context.Background(), database, sender, 10)
	if err != nil {
		t.Fatalf("publishBatch returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("published count = %d, want 1", count)
	}
	if len(sender.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(sender.events))
	}
	publishedEvent := sender.events[0]
	if publishedEvent.EventType != "DeliveryRequested" ||
		publishedEvent.AggregateID != aggregateID ||
		string(publishedEvent.Payload) != string(payload) {
		t.Fatalf("unexpected published event: %+v", publishedEvent)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestPublishBatchLeavesEventsUnpublishedWhenEventGridFails(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()

	eventID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "outbox_events".*FOR UPDATE SKIP LOCKED`).
		WithArgs(false, 10).
		WillReturnRows(sqlmock.NewRows([]string{
			"event_id", "aggregate_id", "event_type", "payload", "created_at",
		}).AddRow(eventID, "c886a5c7-8ded-49cb-8aa4-a2c226cc2bbf",
			"delivery.requested.v1", []byte(`{}`), time.Now()))
	mock.ExpectRollback()

	sender := &recordingPublisher{err: errors.New("Event Grid unavailable")}
	count, err := publishBatch(context.Background(), database, sender, 10)
	if err == nil || !strings.Contains(err.Error(), "Event Grid unavailable") {
		t.Fatalf("publishBatch error = %v, want Event Grid failure", err)
	}
	if count != 0 {
		t.Fatalf("published count = %d, want 0", count)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestOutboxWorkerKeepsRetryingUntilContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	attempts := 0
	err := runOutboxWorker(ctx, func(_ context.Context, batchSize int) (int, error) {
		attempts++
		if batchSize != 12 {
			t.Errorf("batch size = %d, want 12", batchSize)
		}
		switch attempts {
		case 1:
			return 0, errors.New("temporary Event Grid failure")
		case 2:
			return 3, nil
		default:
			cancel()
			return 0, nil
		}
	}, 12, time.Millisecond)
	if err != nil {
		t.Fatalf("runOutboxWorker returned error: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("worker attempts = %d, want 3", attempts)
	}
}

func newMockDatabase(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	database, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 connection,
		PreferSimpleProtocol: true,
	}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open mocked database: %v", err)
	}
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatalf("get mocked database connection: %v", err)
	}
	return database, mock, func() {
		mock.ExpectClose()
		if err := sqlDatabase.Close(); err != nil {
			t.Errorf("close mocked database: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("database expectations: %v", err)
		}
	}
}
