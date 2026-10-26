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

	"github.com/segmentio/kafka-go"
)

type fakeLocationStore struct {
	updated         bool
	location        partnerLocation
	err             error
	errorsRemaining int
	upsertCallCount int
}

type fakeLocationAuthenticator struct {
	partnerID string
	err       error
	token     string
}

func (auth *fakeLocationAuthenticator) AuthenticateDriver(_ context.Context, token string) (string, error) {
	auth.token = token
	return auth.partnerID, auth.err
}

func (store *fakeLocationStore) Upsert(_ context.Context, location partnerLocation) (bool, error) {
	store.upsertCallCount++
	store.location = location
	if store.errorsRemaining > 0 {
		store.errorsRemaining--
		return false, store.err
	}
	return store.updated, nil
}

func TestLocationPingAuthenticatesAndUpsertsSessionPartner(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	auth := &fakeLocationAuthenticator{partnerID: partnerID}
	store := &fakeLocationStore{updated: true}
	handler := locationAPI{auth: auth, store: store}.updateLocation
	request := httptest.NewRequest(http.MethodPost, "/location",
		strings.NewReader(`{"latitude":37.3,"longitude":-121.8}`))
	request.Header.Set("Authorization", "Bearer mobile-access-token")
	response := httptest.NewRecorder()

	handler(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	if auth.token != "mobile-access-token" {
		t.Fatalf("authenticated token = %q", auth.token)
	}
	if store.upsertCallCount != 1 || store.location.PartnerID != partnerID ||
		store.location.Latitude != 37.3 || store.location.Longitude != -121.8 ||
		store.location.Timestamp.IsZero() {
		t.Fatalf("stored location = %+v (calls %d)", store.location, store.upsertCallCount)
	}
	var result struct {
		Updated   bool      `json:"updated"`
		Timestamp time.Time `json:"timestamp"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !result.Updated || !result.Timestamp.Equal(store.location.Timestamp) {
		t.Fatalf("response = %+v", result)
	}
}

func TestLocationPingRejectsInvalidInputBeforeAuthentication(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"out of range", `{"latitude":91,"longitude":2}`},
		{"missing coordinate", `{"latitude":1}`},
		{"unknown partner id", `{"latitude":1,"longitude":2,"partnerId":"attacker"}`},
		{"multiple JSON values", `{"latitude":1,"longitude":2} {}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auth := &fakeLocationAuthenticator{partnerID: "partner"}
			store := &fakeLocationStore{}
			handler := locationAPI{auth: auth, store: store}.updateLocation
			request := httptest.NewRequest(http.MethodPost, "/location", strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer token")
			response := httptest.NewRecorder()

			handler(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
			if auth.token != "" || store.upsertCallCount != 0 {
				t.Fatalf("invalid input reached auth/storage: token=%q calls=%d", auth.token, store.upsertCallCount)
			}
		})
	}
}

func TestLocationPingRejectsOversizedBody(t *testing.T) {
	auth := &fakeLocationAuthenticator{partnerID: "partner"}
	store := &fakeLocationStore{}
	handler := locationAPI{auth: auth, store: store}.updateLocation
	request := httptest.NewRequest(http.MethodPost, "/location",
		strings.NewReader(strings.Repeat(" ", maxLocationBody+1)))
	response := httptest.NewRecorder()

	handler(response, request)

	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
	if auth.token != "" || store.upsertCallCount != 0 {
		t.Fatalf("oversized input reached auth/storage: token=%q calls=%d", auth.token, store.upsertCallCount)
	}
}

func TestLocationPingRequiresValidDriverSession(t *testing.T) {
	tests := []struct {
		name       string
		authError  error
		wantStatus int
	}{
		{"missing token", nil, http.StatusUnauthorized},
		{"invalid token", errInvalidLocationToken, http.StatusUnauthorized},
		{"not a driver", errNotDeliveryPartner, http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auth := &fakeLocationAuthenticator{partnerID: "partner", err: test.authError}
			store := &fakeLocationStore{}
			handler := locationAPI{auth: auth, store: store}.updateLocation
			request := httptest.NewRequest(http.MethodPost, "/location",
				strings.NewReader(`{"latitude":1,"longitude":2}`))
			if test.name != "missing token" {
				request.Header.Set("Authorization", "Bearer token")
			}
			response := httptest.NewRecorder()

			handler(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if store.upsertCallCount != 0 {
				t.Fatalf("upserts = %d, want 0", store.upsertCallCount)
			}
		})
	}
}

type fakeMessageReader struct {
	message               kafka.Message
	fetched               bool
	fetchErrorsRemaining  int
	commitErrorsRemaining int
	commits               int
	onCommit              func()
}

func (reader *fakeMessageReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	if reader.fetchErrorsRemaining > 0 {
		reader.fetchErrorsRemaining--
		return kafka.Message{}, errors.New("Kafka temporarily unavailable")
	}
	if !reader.fetched {
		reader.fetched = true
		return reader.message, nil
	}
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (reader *fakeMessageReader) CommitMessages(_ context.Context, messages ...kafka.Message) error {
	if reader.commitErrorsRemaining > 0 {
		reader.commitErrorsRemaining--
		return errors.New("Kafka commit temporarily unavailable")
	}
	reader.commits += len(messages)
	if reader.onCommit != nil {
		reader.onCommit()
	}
	return nil
}

func TestDecodeLocationChecksKeyAndPayload(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	payload, err := json.Marshal(partnerLocation{
		PartnerID: partnerID,
		Latitude:  37.3,
		Longitude: -121.8,
		Timestamp: time.Date(2026, time.October, 1, 20, 0, 0, 123, time.FixedZone("PDT", -7*60*60)),
	})
	if err != nil {
		t.Fatal(err)
	}
	location, err := decodeLocation(kafka.Message{Key: []byte(partnerID), Value: payload})
	if err != nil {
		t.Fatalf("decodeLocation returned error: %v", err)
	}
	if location.PartnerID != partnerID || location.Latitude != 37.3 || location.Longitude != -121.8 {
		t.Fatalf("decoded location = %+v", location)
	}
	if location.Timestamp.Location() != time.UTC {
		t.Fatalf("timestamp location = %v, want UTC", location.Timestamp.Location())
	}
}

func TestDecodeLocationRejectsInvalidData(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		payload string
	}{
		{"key mismatch", "018f6240-3f7d-7cc0-8c8a-001122334455", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":2,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"invalid latitude", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":91,"longitude":2,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"invalid longitude", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":181,"timestamp":"2026-10-01T20:00:00Z"}`},
		{"missing timestamp", "7d047326-3289-4a6e-88db-c35ed10865b2", `{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":1,"longitude":2}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeLocation(kafka.Message{Key: []byte(test.key), Value: []byte(test.payload)}); err == nil {
				t.Fatal("expected invalid location to be rejected")
			}
		})
	}
}

func TestConsumeLocationsCommitsAfterUpsert(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}}
	store := &fakeLocationStore{updated: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if reader.commits != 1 {
		t.Fatalf("commits = %d, want 1", reader.commits)
	}
	if store.location.PartnerID != partnerID {
		t.Fatalf("stored partner ID = %q", store.location.PartnerID)
	}
}

func TestConsumeLocationsCommitsIgnoredStaleUpdate(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}}
	store := &fakeLocationStore{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if reader.commits != 1 {
		t.Fatalf("commits = %d, want 1 for an ignored stale update", reader.commits)
	}
}

func TestConsumeLocationsRetriesFetchUpsertAndCommitFailures(t *testing.T) {
	partnerID := "7d047326-3289-4a6e-88db-c35ed10865b2"
	reader := &fakeMessageReader{message: kafka.Message{
		Key:   []byte(partnerID),
		Value: []byte(`{"partnerId":"7d047326-3289-4a6e-88db-c35ed10865b2","latitude":37.3,"longitude":-121.8,"timestamp":"2026-10-01T20:00:00Z"}`),
	}, fetchErrorsRemaining: 1, commitErrorsRemaining: 1}
	store := &fakeLocationStore{updated: true, err: errors.New("Redis unavailable"), errorsRemaining: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	if err := consumeLocations(ctx, reader, store); err != nil {
		t.Fatalf("consumeLocations returned error: %v", err)
	}
	if store.upsertCallCount != 2 {
		t.Fatalf("upsert calls = %d, want 2", store.upsertCallCount)
	}
	if reader.commits != 1 {
		t.Fatalf("successful commits = %d, want 1", reader.commits)
	}
	if reader.fetchErrorsRemaining != 0 || reader.commitErrorsRemaining != 0 {
		t.Fatal("expected both Kafka errors to be retried")
	}
}
