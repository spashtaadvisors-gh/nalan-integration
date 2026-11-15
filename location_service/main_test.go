package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

type fakeLocationRedis struct {
	script string
	keys   []string
	args   []interface{}
	err    error
}

func (client *fakeLocationRedis) Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	client.script = script
	client.keys = append([]string(nil), keys...)
	client.args = append([]interface{}(nil), args...)
	command := redis.NewCmd(ctx)
	command.SetErr(client.err)
	return command
}

type fakeLocationStore struct {
	location        partnerLocation
	err             error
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

func (store *fakeLocationStore) Upsert(_ context.Context, location partnerLocation) error {
	store.upsertCallCount++
	store.location = location
	return store.err
}

func TestRedisLocationUpsertAddsPartnerToAvailabilitySet(t *testing.T) {
	client := &fakeLocationRedis{}
	store := redisLocationStore{
		client:          client,
		geoKey:          "partner-locations",
		timestampKey:    "partner-location-updated-at",
		availabilityKey: "available-partners",
	}
	location := partnerLocation{
		PartnerID: "7d047326-3289-4a6e-88db-c35ed10865b2",
		Latitude:  37.3,
		Longitude: -121.8,
		Timestamp: time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC),
	}
	if err := store.Upsert(context.Background(), location); err != nil {
		t.Fatalf("Upsert returned error: %v", err)
	}
	if len(client.keys) != 3 || client.keys[2] != "available-partners" {
		t.Fatalf("Redis keys = %v, want availability set as third key", client.keys)
	}
	if !strings.Contains(client.script, `redis.call("SADD", KEYS[3], ARGV[1])`) {
		t.Fatalf("Redis upsert script does not add the partner to the availability set")
	}
	if len(client.args) != 5 || client.args[0] != location.PartnerID {
		t.Fatalf("Redis script arguments = %v, want partner UUID as first argument", client.args)
	}
}

func TestLoadSettingsConfiguresRedisAvailabilityKey(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("REDIS_AVAILABLE_PARTNERS_KEY", "")
	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.availabilityKey != "available-partners" {
		t.Fatalf("availability key = %q, want available-partners", value.availabilityKey)
	}

	t.Setenv("REDIS_AVAILABLE_PARTNERS_KEY", "available_partners")
	value, err = loadSettings()
	if err != nil {
		t.Fatalf("loadSettings with custom key returned error: %v", err)
	}
	if value.availabilityKey != "available_partners" {
		t.Fatalf("availability key = %q, want configured key", value.availabilityKey)
	}
}

func TestLocationPingAuthenticatesAndUpsertsSessionPartner(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	auth := &fakeLocationAuthenticator{partnerID: partnerID}
	store := &fakeLocationStore{}
	handler := locationAPI{auth: auth, store: store}.updateLocation
	request := httptest.NewRequest(http.MethodPost, "/location",
		strings.NewReader(`{"latitude":37.3,"longitude":-121.8}`))
	request.Header.Set("Authorization", "Bearer mobile-access-token")
	response := httptest.NewRecorder()

	handler(response, request)

	if response.Code != http.StatusNoContent {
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
	if response.Body.Len() != 0 {
		t.Fatalf("success response body = %q, want empty", response.Body.String())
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

func TestLocationPingReturnsUnavailableWhenRedisUpsertFails(t *testing.T) {
	auth := &fakeLocationAuthenticator{partnerID: "partner"}
	store := &fakeLocationStore{err: errors.New("Redis unavailable")}
	handler := locationAPI{auth: auth, store: store}.updateLocation
	request := httptest.NewRequest(http.MethodPost, "/location",
		strings.NewReader(`{"latitude":1,"longitude":2}`))
	request.Header.Set("Authorization", "Bearer test-token")
	response := httptest.NewRecorder()

	handler(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if store.upsertCallCount != 1 {
		t.Fatalf("upserts = %d, want 1", store.upsertCallCount)
	}
}
