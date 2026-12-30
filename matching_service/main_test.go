package main

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDeliveryRequestedEventReadsPickupState(t *testing.T) {
	var event deliveryRequestedEvent
	payload := `{"eventType":"DeliveryRequested","delivery_id":"7d047326-3289-4a6e-88db-c35ed10865b2","pickup":{"address":{"state":" ca "}}}`
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		t.Fatalf("decode delivery event: %v", err)
	}
	if event.eventType() != "DeliveryRequested" {
		t.Errorf("event type = %q, want DeliveryRequested", event.eventType())
	}
	if event.deliveryID() != "7d047326-3289-4a6e-88db-c35ed10865b2" {
		t.Errorf("delivery ID = %q", event.deliveryID())
	}
	if event.pickupState() != "CA" {
		t.Errorf("pickup state = %q, want CA", event.pickupState())
	}
}

func TestLoadSettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("EVENT_GRID_WEBHOOK_TOKEN", "test-webhook-token")

	if _, err := loadSettings(); err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
}

func TestDevelopmentNotifierLogsCodeWithoutSendingSMTP(t *testing.T) {
	for _, environment := range []string{"development", "dev"} {
		t.Run(environment, func(t *testing.T) {
			database, mock, closeDatabase := newMockDatabase(t)
			defer closeDatabase()
			deliveryID := uuid.New()
			partnerID := uuid.New()
			email := "partner@example.com"

			mock.ExpectQuery(`SELECT .* FROM "deliveries".*JOIN delivery_partners`).
				WithArgs(deliveryID, "ASSIGNED", 1).
				WillReturnRows(sqlmock.NewRows([]string{"user_id", "email"}).AddRow(partnerID, email))
			mock.ExpectBegin()
			mock.ExpectExec(`INSERT INTO "admin_email_challenges"`).
				WithArgs(sqlmock.AnyArg(), partnerID, deliveryID, sqlmock.AnyArg(), sqlmock.AnyArg(), nil, sqlmock.AnyArg()).
				WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectCommit()

			var logs bytes.Buffer
			previousOutput := log.Writer()
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(previousOutput) })

			notifier := smtpAssignmentNotifier{
				db: database,
				config: settings{
					appEnvironment: environment,
					smtpHost:       "127.0.0.1",
					smtpPort:       "invalid-port",
				},
			}
			if err := notifier.NotifyAssigned(context.Background(), deliveryID); err != nil {
				t.Fatalf("NotifyAssigned returned error: %v", err)
			}
			if !strings.Contains(logs.String(), "development mode; not sending assignment email; code for delivery "+deliveryID.String()+" is ") {
				t.Fatalf("development log does not contain assignment code: %q", logs.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("database expectations: %v", err)
			}
		})
	}
}

func TestEventGridWebhookValidatesSubscriptionAndRequiresToken(t *testing.T) {
	service := matchingService{config: settings{eventGridWebhookToken: "secret-token"}}
	body := `[{"id":"validation","eventType":"Microsoft.EventGrid.SubscriptionValidationEvent","data":{"validationCode":"abc123"}}]`

	request := httptest.NewRequest(http.MethodPost, "/api/events?webhook-token=secret-token", strings.NewReader(body))
	response := httptest.NewRecorder()
	service.handleEventGrid(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("validation status = %d, want %d", response.Code, http.StatusOK)
	}
	var responseBody map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatalf("decode validation response: %v", err)
	}
	if responseBody["validationResponse"] != "abc123" {
		t.Fatalf("validation response = %q, want abc123", responseBody["validationResponse"])
	}

	request = httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(body))
	response = httptest.NewRecorder()
	service.handleEventGrid(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing-token status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestEventGridWebhookAcceptsUnknownEventsAfterValidation(t *testing.T) {
	service := matchingService{config: settings{eventGridWebhookToken: "secret-token"}}
	request := httptest.NewRequest(http.MethodPost, "/api/events?webhook-token=secret-token",
		strings.NewReader(`[{"id":"event-1","eventType":"OtherEvent","data":{}}]`))
	response := httptest.NewRecorder()
	newRouter(api{eventHandler: service.handleEventGrid}).ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestEventGridWebhookPersistsRetryForUnmappedDelivery(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	deliveryID := uuid.New()
	payload := `{"eventType":"DeliveryRequested","deliveryId":"` + deliveryID.String() +
		`","pickup":{"address":{"state":"CA"}}}`

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "freshmart_customer_id", "driver_id", "status",
		}).AddRow(deliveryID, uuid.New(), nil, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_state_partners"`).
		WithArgs("CA", 1).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO "matching_event_retries"`).
		WithArgs(deliveryID, "event-1", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	service := matchingService{
		db:     database,
		config: settings{eventGridWebhookToken: "secret-token"},
	}
	body := `[{"id":"event-1","eventType":"DeliveryRequested","data":` + payload + `}]`
	request := httptest.NewRequest(http.MethodPost,
		"/api/events?webhook-token=secret-token", strings.NewReader(body))
	response := httptest.NewRecorder()
	service.handleEventGrid(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusNoContent, response.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestWriteRetryStatePersistsDeliveryPayload(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	deliveryID := uuid.New()
	payload := []byte(`{"eventType":"DeliveryRequested","deliveryId":"` + deliveryID.String() + `"}`)
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO "matching_event_retries"`).
		WithArgs(deliveryID, "event-1", payload, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := (matchingService{db: database}).writeRetryState(context.Background(), matchingRetryState{
		DeliveryID: deliveryID,
		EventID:    "event-1",
		Payload:    payload,
		RetryAt:    time.Now().UTC().Add(matchingNoPartnerRetryDelay),
		CreatedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("writeRetryState returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAssignDeliveryByPickupStateWritesAtomicAssignment(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	deliveryID := uuid.New()
	customerID := uuid.New()
	partnerID := uuid.New()
	state := "CA"
	event := deliveryRequestedEvent{}
	event.DeliveryID = deliveryID.String()
	event.Pickup.Address.State = &state

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "freshmart_customer_id", "driver_id", "status",
		}).AddRow(deliveryID, customerID, nil, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_state_partners"`).
		WithArgs("CA", 1).
		WillReturnRows(sqlmock.NewRows([]string{"state_code", "partner_user_id"}).AddRow("CA", partnerID))
	mock.ExpectExec(`UPDATE "deliveries".*driver_id`).
		WithArgs(sqlmock.AnyArg(), partnerID, "ASSIGNED", deliveryID, "REQUESTED", "MATCHING").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "DeliveryAssigned",
			assignmentPayloadMatcher{
				eventType: "DeliveryAssigned", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID,
			}, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "delivery_event_audit"`).
		WithArgs(sqlmock.AnyArg(), deliveryID, "DeliveryAssigned",
			assignmentPayloadMatcher{
				eventType: "DeliveryAssigned", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID,
			}, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	outcome, err := (matchingService{db: database}).assignDelivery(context.Background(), event)
	if err != nil {
		t.Fatalf("assignDelivery returned error: %v", err)
	}
	if outcome != assignmentComplete {
		t.Fatalf("assignDelivery outcome = %v, want complete", outcome)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAssignDeliveryLeavesRequestPendingWhenStateHasNoMapping(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	deliveryID := uuid.New()
	customerID := uuid.New()
	state := "NY"
	event := deliveryRequestedEvent{}
	event.DeliveryID = deliveryID.String()
	event.Pickup.Address.State = &state

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "freshmart_customer_id", "driver_id", "status",
		}).AddRow(deliveryID, customerID, nil, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_state_partners"`).
		WithArgs("NY", 1).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectCommit()

	outcome, err := (matchingService{db: database}).assignDelivery(context.Background(), event)
	if err != nil {
		t.Fatalf("assignDelivery returned error: %v", err)
	}
	if outcome != assignmentPending {
		t.Fatalf("assignDelivery outcome = %v, want pending", outcome)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestMatchingAPIHasNoOfferAcceptanceEndpoint(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/offers", nil)
	response := httptest.NewRecorder()
	newRouter(api{}).ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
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

type assignmentPayloadMatcher struct {
	eventType              string
	deliveryID, customerID uuid.UUID
	partnerID              uuid.UUID
}

func (matcher assignmentPayloadMatcher) Match(value driver.Value) bool {
	var data []byte
	switch value := value.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		return false
	}
	var payload struct {
		EventID           uuid.UUID `json:"event_id"`
		EventType         string    `json:"eventType"`
		DeliveryID        uuid.UUID `json:"deliveryId"`
		CustomerID        uuid.UUID `json:"customer_id"`
		DeliveryPartnerID uuid.UUID `json:"delivery_partner_id"`
		PartnerUserID     uuid.UUID `json:"partnerUserId"`
		PickupState       string    `json:"pickup_state"`
		Status            string    `json:"status"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return false
	}
	return payload.EventID != uuid.Nil &&
		payload.EventType == matcher.eventType &&
		payload.DeliveryID == matcher.deliveryID &&
		payload.CustomerID == matcher.customerID &&
		payload.DeliveryPartnerID == matcher.partnerID &&
		payload.PartnerUserID == matcher.partnerID &&
		payload.PickupState == "CA" &&
		payload.Status == "ASSIGNED"
}
