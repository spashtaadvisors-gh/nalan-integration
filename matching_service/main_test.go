package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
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

func TestOfferAcceptanceRequiresGatewayCertificate(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/offers", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	newRouter(api{}).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestOffersGinEndpointAcceptsOffer(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	offerID := uuid.New()
	deliveryID := uuid.New()
	partnerID := uuid.New()

	mock.ExpectBegin()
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
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "OfferAcceptedByPartner", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "DeliveryAssigned", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	request := httptest.NewRequest(http.MethodPost, "/offers", strings.NewReader(
		`{"eventType":"OfferAcceptedByPartner","offerId":"`+offerID.String()+
			`","partnerUserId":"`+partnerID.String()+`"}`,
	))
	request.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{}}}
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

func TestAcceptOfferUpdatesStateAndWritesTwoOutboxEvents(t *testing.T) {
	database, mock, closeDatabase := newMockDatabase(t)
	defer closeDatabase()
	offerID := uuid.New()
	deliveryID := uuid.New()
	partnerID := uuid.New()

	mock.ExpectBegin()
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
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "OfferAcceptedByPartner", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WithArgs(sqlmock.AnyArg(), "delivery", deliveryID, "DeliveryAssigned", sqlmock.AnyArg(), sqlmock.AnyArg()).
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
	mock.ExpectQuery(`SELECT .* FROM "delivery_offers".*FOR UPDATE`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "SENT", sqlmock.AnyArg(), 1).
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
