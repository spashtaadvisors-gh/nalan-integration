package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDeliveryRequestedEventReadsDeliveryServicePayload(t *testing.T) {
	var event deliveryRequestedEvent
	payload := `{"eventType":"DeliveryRequested","delivery_id":"7d047326-3289-4a6e-88db-c35ed10865b2","pickup_location":{"latitude":37.3,"longitude":-121.8}}`
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		t.Fatalf("decode delivery event: %v", err)
	}
	if event.eventType() != "DeliveryRequested" {
		t.Errorf("event type = %q, want DeliveryRequested", event.eventType())
	}
	if event.deliveryID() != "7d047326-3289-4a6e-88db-c35ed10865b2" {
		t.Errorf("delivery ID = %q", event.deliveryID())
	}
	latitude, longitude, err := event.pickupCoordinates()
	if err != nil {
		t.Fatalf("pickupCoordinates returned error: %v", err)
	}
	if latitude != 37.3 || longitude != -121.8 {
		t.Errorf("coordinates = (%v, %v), want (37.3, -121.8)", latitude, longitude)
	}
}

func TestLoadSettingsUsesMountedTLSSecrets(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("KAFKA_MATCHING_SERVICE_USERNAME", "matching-service")
	t.Setenv("KAFKA_MATCHING_SERVICE_PASSWORD", "test-password")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("TLS_CERT_FILE", "/unexpected/cert")
	t.Setenv("TLS_KEY_FILE", "/unexpected/key")
	t.Setenv("REDIS_PARTNER_GEO_KEY", "")
	t.Setenv("PARTNER_LOCATION_MAX_AGE", "")
	t.Setenv("OFFER_TTL", "")

	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.serverCertificateFile != "/run/secrets/tls-cert" {
		t.Errorf("server certificate file = %q, want /run/secrets/tls-cert", value.serverCertificateFile)
	}
	if value.serverKeyFile != "/run/secrets/tls-key" {
		t.Errorf("server key file = %q, want /run/secrets/tls-key", value.serverKeyFile)
	}
	if value.locationKey != "routerunner:partners:locations" {
		t.Errorf("location key = %q, want location service Redis GEO key", value.locationKey)
	}
	if value.locationMaxAge != 60*time.Minute {
		t.Errorf("location max age = %s, want 60m", value.locationMaxAge)
	}
	if value.offerTTL != 5*time.Minute {
		t.Errorf("offer TTL = %s, want 5m", value.offerTTL)
	}
}

func TestDeliveryRequestedEventRejectsInvalidCoordinates(t *testing.T) {
	event := deliveryRequestedEvent{PickupLocation: map[string]float64{"latitude": 91, "longitude": 0}}
	if _, _, err := event.pickupCoordinates(); err == nil {
		t.Fatal("expected out-of-range pickup coordinates to be rejected")
	}
}

func TestParseLocationTimestampSupportsRFC3339AndLegacyMilliseconds(t *testing.T) {
	rfc3339Timestamp, err := parseLocationTimestamp("2026-10-01T20:00:00.123456789Z")
	if err != nil {
		t.Fatalf("parse RFC3339 timestamp: %v", err)
	}
	if want := time.Date(2026, 10, 1, 20, 0, 0, 123456789, time.UTC); !rfc3339Timestamp.Equal(want) {
		t.Errorf("RFC3339 timestamp = %s, want %s", rfc3339Timestamp, want)
	}

	legacyTimestamp, err := parseLocationTimestamp("1790904000123")
	if err != nil {
		t.Fatalf("parse legacy Unix-millisecond timestamp: %v", err)
	}
	if want := time.UnixMilli(1790904000123); !legacyTimestamp.Equal(want) {
		t.Errorf("legacy timestamp = %s, want %s", legacyTimestamp, want)
	}
}

func TestLocationFreshnessIncludesExactSixtyMinuteBoundary(t *testing.T) {
	now := time.Date(2026, 11, 14, 16, 0, 0, 0, time.UTC)
	if !isLocationFresh(now.Add(-60*time.Minute), now, 60*time.Minute) {
		t.Fatal("location exactly 60 minutes old should be eligible")
	}
	if isLocationFresh(now.Add(-60*time.Minute-time.Nanosecond), now, 60*time.Minute) {
		t.Fatal("location older than 60 minutes should be rejected")
	}
}

func TestApplyRetryStateRecordReconstructsAndDeletesPendingState(t *testing.T) {
	deliveryID := uuid.New()
	state := matchingRetryState{
		DeliveryID: deliveryID.String(),
		EventTopic: deliveryEventsTopic,
		Partition:  2,
		Offset:     19,
		RetryAt:    time.Now().UTC().Add(matchingRetryDelay),
	}
	payload, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal retry state: %v", err)
	}
	states := make(map[string]matchingRetryState)
	if err := applyRetryStateRecord(kafka.Message{Key: []byte(deliveryID.String()), Value: payload}, states); err != nil {
		t.Fatalf("apply retry state: %v", err)
	}
	if got, ok := states[deliveryID.String()]; !ok || got.Offset != state.Offset {
		t.Fatalf("restored retry state = %+v, present = %t", got, ok)
	}
	if err := applyRetryStateRecord(kafka.Message{Key: []byte(deliveryID.String())}, states); err != nil {
		t.Fatalf("apply retry-state tombstone: %v", err)
	}
	if len(states) != 0 {
		t.Fatalf("pending retry states = %d, want 0", len(states))
	}
}

func TestMatchAtSearchRadiiExpandsOnlyWhenNoDriversAreFound(t *testing.T) {
	var searched []float64
	radii := []float64{1, 2, 3}
	radius, found, err := matchAtSearchRadii(radii, func(radius float64) (bool, error) {
		searched = append(searched, radius)
		return radius == 2, nil
	})
	if err != nil {
		t.Fatalf("matchAtSearchRadii returned error: %v", err)
	}
	if !found || radius != 2 {
		t.Fatalf("match result = (%.1f, %t), want (2.0, true)", radius, found)
	}
	if len(searched) != 2 || searched[0] != 1 || searched[1] != 2 {
		t.Fatalf("searched radii = %v, want [1 2]", searched)
	}
}

func TestMatchAtSearchRadiiReturnsFalseAfterThreeMiles(t *testing.T) {
	var searched []float64
	radii := []float64{1, 2, 3}
	radius, found, err := matchAtSearchRadii(radii, func(radius float64) (bool, error) {
		searched = append(searched, radius)
		return false, nil
	})
	if err != nil {
		t.Fatalf("matchAtSearchRadii returned error: %v", err)
	}
	if found || radius != 3 {
		t.Fatalf("match result = (%.1f, %t), want (3.0, false)", radius, found)
	}
	if len(searched) != 3 {
		t.Fatalf("searched radii = %v, want [1 2 3]", searched)
	}
}

func TestMatchingRetryDelayIsThreeMinutesWithoutDrivers(t *testing.T) {
	tests := []struct {
		name  string
		found bool
		want  time.Duration
	}{
		{name: "no drivers found", found: false, want: 3 * time.Minute},
		{name: "offers sent", found: true, want: 10 * time.Minute},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := retryDelayForMatch(test.found)
			if got != test.want {
				t.Errorf("retry delay = %s, want %s", got, test.want)
			}
		})
	}
}

func TestSelectTopPartnersUsesNearestEligiblePartners(t *testing.T) {
	candidates := make([]nearbyPartner, 6)
	for index := range candidates {
		candidates[index] = nearbyPartner{ID: uuid.New(), Distance: float64(6 - index)}
	}
	got := selectTopPartners(candidates, offersPerDelivery)
	if len(got) != offersPerDelivery {
		t.Fatalf("selected partners = %d, want %d", len(got), offersPerDelivery)
	}
	for index := 1; index < len(got); index++ {
		if got[index-1].Distance > got[index].Distance {
			t.Errorf("selected partner distances are not ascending: %+v", got)
			break
		}
	}
}

func TestExcludePreviouslyOfferedPartners(t *testing.T) {
	offeredID := uuid.New()
	newID := uuid.New()
	candidates := []nearbyPartner{
		{ID: offeredID, Distance: 0.2},
		{ID: newID, Distance: 1.4},
	}
	got := excludePreviouslyOffered(candidates, map[uuid.UUID]struct{}{offeredID: {}})
	if len(got) != 1 || got[0].ID != newID {
		t.Fatalf("remaining candidates = %+v, want only %s", got, newID)
	}
}

func TestPersistOffersWritesOfferAndOutboxAtomically(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	deliveryID := uuid.New()
	partnerID := uuid.New()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"delivery_id", "status"}).
			AddRow(deliveryID, "REQUESTED"))
	mock.ExpectExec(`INSERT INTO "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), deliveryID, partnerID, "SENT", sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "OfferSentToPartner", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	service := matchingService{db: database, config: settings{offerTTL: time.Minute}}
	err := service.persistOffers(context.Background(), deliveryID, []nearbyPartner{{ID: partnerID}})
	if err != nil {
		t.Fatalf("persistOffers returned error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestOfferAcceptanceDoesNotRequireClientCertificate(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/offers", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	newRouter(api{}).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestOffersGinEndpointAcceptsOffer(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	offerID := uuid.New()
	deliveryID := uuid.New()
	partnerID := uuid.New()
	customerID := uuid.New()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers"`).
		WithArgs(offerID, partnerID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"delivery_id"}).AddRow(deliveryID))
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "customer_user_id", "partner_user_id", "status",
		}).AddRow(deliveryID, customerID, nil, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers".*FOR UPDATE`).
		WithArgs(offerID, partnerID, "SENT", sqlmock.AnyArg(), 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"offer_id", "delivery_id", "partner_user_id", "status", "offered_at", "responded_at", "expires_at",
		}).AddRow(offerID, deliveryID, partnerID, "SENT", time.Now(), nil, time.Now().Add(time.Minute)))
	mock.ExpectExec(`UPDATE "deliveries"`).
		WithArgs(sqlmock.AnyArg(), partnerID, "ASSIGNED", deliveryID, "REQUESTED", "MATCHING").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), "ACCEPTED", offerID, "SENT").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), "CANCELLED", deliveryID, offerID, "SENT").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "OfferAcceptedByPartner",
			assignmentPayloadMatcher{
				eventType: "OfferAcceptedByPartner", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID, offerID: offerID,
			}, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "delivery_event_audit"`).
		WithArgs(sqlmock.AnyArg(), deliveryID, "OfferAcceptedByPartner",
			assignmentPayloadMatcher{
				eventType: "OfferAcceptedByPartner", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID, offerID: offerID,
			}, sqlmock.AnyArg()).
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

	request := httptest.NewRequest(http.MethodPost, "/offers", strings.NewReader(
		`{"eventType":"OfferAcceptedByPartner","offerId":"`+offerID.String()+
			`","partnerUserId":"`+partnerID.String()+`"}`,
	))
	response := httptest.NewRecorder()
	newRouter(api{db: database}).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	var result struct {
		DeliveryID string `json:"delivery_id"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode endpoint response: %v", err)
	}
	if result.DeliveryID != deliveryID.String() || result.Status != "ASSIGNED" {
		t.Fatalf("unexpected endpoint response: %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAcceptOfferUpdatesStateAndWritesAssignmentEvents(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	offerID := uuid.New()
	deliveryID := uuid.New()
	partnerID := uuid.New()
	customerID := uuid.New()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers"`).
		WithArgs(offerID, partnerID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"delivery_id"}).AddRow(deliveryID))
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "customer_user_id", "partner_user_id", "status",
		}).AddRow(deliveryID, customerID, nil, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers".*FOR UPDATE`).
		WithArgs(offerID, partnerID, "SENT", sqlmock.AnyArg(), 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"offer_id", "delivery_id", "partner_user_id", "status", "offered_at", "responded_at", "expires_at",
		}).AddRow(offerID, deliveryID, partnerID, "SENT", time.Now(), nil, time.Now().Add(time.Minute)))
	mock.ExpectExec(`UPDATE "deliveries"`).
		WithArgs(sqlmock.AnyArg(), partnerID, "ASSIGNED", deliveryID, "REQUESTED", "MATCHING").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), "ACCEPTED", offerID, "SENT").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), "CANCELLED", deliveryID, offerID, "SENT").
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "OfferAcceptedByPartner",
			assignmentPayloadMatcher{
				eventType: "OfferAcceptedByPartner", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID, offerID: offerID,
			}, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "delivery_event_audit"`).
		WithArgs(sqlmock.AnyArg(), deliveryID, "OfferAcceptedByPartner",
			assignmentPayloadMatcher{
				eventType: "OfferAcceptedByPartner", deliveryID: deliveryID,
				customerID: customerID, partnerID: partnerID, offerID: offerID,
			}, sqlmock.AnyArg()).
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

	result, err := acceptOffer(context.Background(), database, offerID, partnerID)
	if err != nil {
		t.Fatalf("acceptOffer returned error: %v", err)
	}
	if result.DeliveryID != deliveryID {
		t.Errorf("delivery ID = %s, want %s", result.DeliveryID, deliveryID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAcceptOfferRejectsUnknownOffer(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers"`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), 1).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectRollback()

	_, err := acceptOffer(context.Background(), database, uuid.New(), uuid.New())
	if !errors.Is(err, errOfferNotAcceptable) {
		t.Fatalf("acceptOffer error = %v, want %v", err, errOfferNotAcceptable)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
	}
}

func TestAcceptOfferRejectsDeliveryAlreadyAssigned(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	offerID := uuid.New()
	deliveryID := uuid.New()
	partnerID := uuid.New()
	assignedPartnerID := uuid.New()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers"`).
		WithArgs(offerID, partnerID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"delivery_id"}).AddRow(deliveryID))
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "customer_user_id", "partner_user_id", "status",
		}).AddRow(deliveryID, uuid.New(), assignedPartnerID, "ASSIGNED"))
	mock.ExpectRollback()

	_, err := acceptOffer(context.Background(), database, offerID, partnerID)
	if !errors.Is(err, errOfferNotAcceptable) {
		t.Fatalf("acceptOffer error = %v, want %v", err, errOfferNotAcceptable)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("database expectations: %v", err)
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
	partnerID, offerID     uuid.UUID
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
		OfferID           uuid.UUID `json:"offerId"`
		Timestamp         string    `json:"timestamp"`
		Version           int       `json:"version"`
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
		payload.Timestamp != "" &&
		payload.Version == 1 &&
		payload.OfferID == matcher.offerID
}
