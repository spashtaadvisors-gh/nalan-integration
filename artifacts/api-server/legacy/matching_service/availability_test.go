package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type availabilityRedis struct {
	redis.UniversalClient
	available bool
	fail      bool
	key       string
}

func (r *availabilityRedis) SIsMember(_ context.Context, key string, _ interface{}) *redis.BoolCmd {
	r.key = key
	if r.fail {
		return redis.NewBoolResult(false, errors.New("redis offline"))
	}
	return redis.NewBoolResult(r.available, nil)
}
func (r *availabilityRedis) SAdd(_ context.Context, key string, _ ...interface{}) *redis.IntCmd {
	r.key = key
	if r.fail {
		return redis.NewIntResult(0, errors.New("redis offline"))
	}
	r.available = true
	return redis.NewIntResult(1, nil)
}
func (r *availabilityRedis) SRem(_ context.Context, key string, _ ...interface{}) *redis.IntCmd {
	r.key = key
	if r.fail {
		return redis.NewIntResult(0, errors.New("redis offline"))
	}
	r.available = false
	return redis.NewIntResult(1, nil)
}

func TestAvailabilityPersistenceAndActivation(t *testing.T) {
	for _, tc := range []struct {
		name, status, body string
		initial, fail      bool
		want               int
		final              bool
	}{
		{"enable", "ACTIVE", `{"isAvailable":true}`, false, false, 200, true},
		{"disable", "ACTIVE", `{"isAvailable":false}`, true, false, 200, false},
		{"idempotent", "ACTIVE", `{"isAvailable":true}`, true, false, 200, true},
		{"inactive", "SUSPENDED", `{"isAvailable":true}`, false, false, 403, false},
		{"inactive can disable", "SUSPENDED", `{"isAvailable":false}`, true, false, 200, false},
		{"read saved", "ACTIVE", "", true, false, 200, true},
{"missing entry defaults unavailable", "ACTIVE", "", false, false, 200, false},
		{"redis failure", "ACTIVE", `{"isAvailable":false}`, true, true, 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, closeDB := newMockDatabase(t)
			defer closeDB()
			id := uuid.New()
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .* FROM "delivery_partners".*FOR UPDATE`).
				WithArgs(id, 1).WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(tc.status))
			if tc.want == 200 {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			cache := &availabilityRedis{available: tc.initial, fail: tc.fail}
			service := api{db: db, redis: cache, availabilityKey: "custom-available", authOffLocalMode: true}
			method := http.MethodPut
			if tc.body == "" {
				method = http.MethodGet
			}
			w := httptest.NewRecorder()
			newRouter(service).ServeHTTP(w, httptest.NewRequest(method, "/partners/"+id.String()+"/availability", strings.NewReader(tc.body)))
			if w.Code != tc.want || cache.available != tc.final {
				t.Fatalf("status=%d body=%s available=%v", w.Code, w.Body, cache.available)
			}
			if tc.want == 200 && cache.key != "custom-available" {
				t.Fatal("wrong Redis set")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAvailabilityRejectsInvalidRequests(t *testing.T) {
	for _, body := range []string{`{}`, `{"isAvailable":null}`, `{"isAvailable":"true"}`, `{"isAvailable":true,"partnerUserId":"other"}`, `{"isAvailable":true}{}`} {
		w := httptest.NewRecorder()
		newRouter(api{authOffLocalMode: true}).ServeHTTP(w, httptest.NewRequest("PUT", "/partners/"+uuid.NewString()+"/availability", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
	w := httptest.NewRecorder()
	newRouter(api{}).ServeHTTP(w, httptest.NewRequest("GET", "/partners/"+uuid.NewString()+"/availability", nil))
	if w.Code != 401 {
		t.Fatalf("unauthenticated: %d", w.Code)
	}
}

func TestPersistOffersSkipsNewlyUnavailablePartner(t *testing.T) {
	db, mock, closeDB := newMockDatabase(t)
	defer closeDB()
	deliveryID, partnerID := uuid.New(), uuid.New()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"delivery_id", "status"}).AddRow(deliveryID, "REQUESTED"))
	mock.ExpectQuery(`SELECT .* FROM "delivery_partners".*FOR UPDATE`).WithArgs(partnerID, "ACTIVE", 1).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(partnerID))
	mock.ExpectCommit() // No offer or outbox insert is allowed.
	service := matchingService{db: db, redis: &availabilityRedis{available: false}}
	if err := service.persistOffers(context.Background(), deliveryID, []nearbyPartner{{ID: partnerID}}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
