package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/segmentio/kafka-go"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type recordingPublisher struct {
	events []outboxEvent
	err    error
}

type recordingKafkaWriter struct {
	messages []kafka.Message
}

func (writer *recordingKafkaWriter) WriteMessages(_ context.Context, messages ...kafka.Message) error {
	writer.messages = append(writer.messages, messages...)
	return nil
}

func (publisher *recordingPublisher) Publish(_ context.Context, event outboxEvent) error {
	publisher.events = append(publisher.events, event)
	return publisher.err
}

func TestKafkaPublisherRoutesDeliveryRequestedToDeliveryEvents(t *testing.T) {
	writer := &recordingKafkaWriter{}
	publisher := kafkaPublisher{writer: writer}
	event := outboxEvent{
		EventID:     "event",
		AggregateID: "delivery",
		EventType:   "DeliveryRequested",
		Payload:     []byte(`{"eventType":"DeliveryRequested"}`),
	}

	if err := publisher.Publish(context.Background(), event); err != nil {
		t.Fatalf("Publish returned error: %v", err)
	}
	if len(writer.messages) != 1 {
		t.Fatalf("published messages = %d, want 1", len(writer.messages))
	}
	message := writer.messages[0]
	if message.Topic != "delivery-events" {
		t.Errorf("message topic = %q, want %q", message.Topic, "delivery-events")
	}
	if string(message.Key) != event.AggregateID || string(message.Value) != string(event.Payload) {
		t.Errorf("unexpected Kafka message: %+v", message)
	}
}

func TestKafkaPublisherRoutesDeliveryLifecycleEventsToDeliveryEvents(t *testing.T) {
	for _, eventType := range []string{
		"OfferSentToPartner", "OfferAcceptedByPartner", "OfferRejectedByPartner",
		"OfferExpired", "DeliveryAssigned", "PartnerArrivedAtPickup", "ItemPickedUp",
		"PartnerArrivedAtDropoff", "ItemDelivered", "DeliveryCancelled", "DeliveryFailed",
	} {
		t.Run(eventType, func(t *testing.T) {
			writer := &recordingKafkaWriter{}
			publisher := kafkaPublisher{writer: writer}
			if err := publisher.Publish(context.Background(), outboxEvent{
				EventID: "event", AggregateID: "delivery", EventType: eventType, Payload: []byte(`{}`),
			}); err != nil {
				t.Fatalf("Publish returned error: %v", err)
			}
			if got := writer.messages[0].Topic; got != "delivery-events" {
				t.Fatalf("topic = %q, want delivery-events", got)
			}
		})
	}
}

func TestKafkaPublisherLeavesOtherEventTypesAsTopics(t *testing.T) {
	writer := &recordingKafkaWriter{}
	publisher := kafkaPublisher{writer: writer}
	event := outboxEvent{EventID: "event", EventType: "delivery.requested.v1", Payload: []byte(`{}`)}

	if err := publisher.Publish(context.Background(), event); err != nil {
		t.Fatalf("Publish returned error: %v", err)
	}
	if got := writer.messages[0].Topic; got != event.EventType {
		t.Errorf("message topic = %q, want %q", got, event.EventType)
	}
}

func TestKafkaPublisherRejectsInvalidTopicsAndPayloads(t *testing.T) {
	publisher := kafkaPublisher{}
	tests := []struct {
		name  string
		event outboxEvent
	}{
		{name: "empty topic", event: outboxEvent{EventID: "event", Payload: []byte(`{}`)}},
		{name: "topic contains separator", event: outboxEvent{EventID: "event", EventType: "delivery.requested.v1;drop", Payload: []byte(`{}`)}},
		{name: "empty payload", event: outboxEvent{EventID: "event", EventType: "delivery.requested.v1"}},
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
	t.Setenv("KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME", "outbox-service")
	t.Setenv("KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD", "secret")
	t.Setenv("KAFKA_SSL_CA_FILE", "/unexpected/ca.crt")
	t.Setenv("OUTBOX_POLL_INTERVAL", "500ms")
	t.Setenv("OUTBOX_BATCH_SIZE", "12")

	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.pollInterval != 500*time.Millisecond || value.batchSize != 12 {
		t.Fatalf("unexpected worker settings: interval=%s batch=%d", value.pollInterval, value.batchSize)
	}
	if value.kafkaCAFile != "/run/secrets/kafka-cert" {
		t.Errorf("Kafka CA file = %q, want /run/secrets/kafka-cert", value.kafkaCAFile)
	}
}

func TestLoadSettingsRejectsInvalidBatchConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME", "outbox-service")
	t.Setenv("KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD", "secret")
	t.Setenv("KAFKA_SSL_CA_FILE", "/unexpected/ca.crt")
	t.Setenv("OUTBOX_BATCH_SIZE", "0")

	if _, err := loadSettings(); err == nil {
		t.Fatal("expected invalid batch size to be rejected")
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

func TestPublishBatchLeavesEventsUnpublishedWhenKafkaFails(t *testing.T) {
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

	sender := &recordingPublisher{err: errors.New("broker unavailable")}
	count, err := publishBatch(context.Background(), database, sender, 10)
	if err == nil || !strings.Contains(err.Error(), "broker unavailable") {
		t.Fatalf("publishBatch error = %v, want broker failure", err)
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
			return 0, errors.New("temporary Kafka failure")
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
