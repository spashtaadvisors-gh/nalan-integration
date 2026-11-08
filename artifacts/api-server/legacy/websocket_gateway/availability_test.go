package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fakeAvailability struct {
	id        string
	available *bool
	fail      bool
}

func TestMatchingOutageDoesNotDelaySubsequentDeliveryProgress(t *testing.T) {
	connected := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connected <- conn
	}))
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	conn := <-connected
	defer conn.Close()
	record := connectionRecord{ConnectionID: "22222222-2222-2222-2222-222222222222", UserID: "11111111-1111-1111-1111-111111111111"}
	registry := &availabilityNotificationRegistry{fakeRegistry: newFakeRegistry(), record: record}
	g := newGateway(nil, registry, nil)
	g.authOffLocalMode = true
	registry.record.GatewayURL = g.instanceURL
	g.connections[record.ConnectionID] = conn
	upstream := &notificationAvailability{fail: true}
	g.matchingAvailability = upstream
	for _, event := range []string{"OfferSentToPartner", "DeliveryAssigned", "ItemDelivered"} {
		body, _ := json.Marshal(map[string]any{"connectionId": record.ConnectionID, "userId": record.UserID, "message": map[string]string{"eventType": event}})
		w := httptest.NewRecorder()
		g.serveNotification(w, httptest.NewRequest("POST", "/delivery", strings.NewReader(string(body))))
		if w.Code != http.StatusAccepted {
			t.Fatalf("%s would block the consumer: %d", event, w.Code)
		}
	}
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	for _, want := range []string{"DeliveryAssigned", "ItemDelivered"} {
		_, data, err := client.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Fatalf("received %s, want %s", data, want)
		}
	}
	if upstream.calls != 1 {
		t.Fatalf("delivery progress queried availability: %d calls", upstream.calls)
	}
}

func (f *fakeAvailability) Availability(_ context.Context, id string, available *bool) (int, []byte, error) {
	f.id, f.available = id, available
	if f.fail {
		return 0, nil, errors.New("offline")
	}
	return 200, []byte(`{"isAvailable":true,"isActive":true}`), nil
}

type availabilityNotificationRegistry struct {
	*fakeRegistry
	record connectionRecord
}

func (r *availabilityNotificationRegistry) FindByUser(context.Context, string) ([]connectionRecord, error) {
	return []connectionRecord{r.record}, nil
}

type notificationAvailability struct {
	enabled, fail bool
	calls         int
}

func (f *notificationAvailability) Availability(context.Context, string, *bool) (int, []byte, error) {
	f.calls++
	if f.fail {
		return 503, nil, errors.New("offline")
	}
	body, _ := json.Marshal(map[string]bool{"isAvailable": f.enabled})
	return 200, body, nil
}

func TestQueuedOffersRespectAvailabilityWithoutBlockingDeliveryEvents(t *testing.T) {
	for _, tc := range []struct {
		event           string
		available, fail bool
		status, calls   int
	}{
		{"OfferSentToPartner", false, false, 202, 1},
		{"OfferSentToPartner", true, false, 410, 1}, // passes the availability gate, then finds no socket
		{"OfferSentToPartner", false, true, 202, 1},
		{"DeliveryAssigned", false, false, 410, 0},
		{"ItemDelivered", false, true, 410, 0},
	} {
		record := connectionRecord{ConnectionID: "22222222-2222-2222-2222-222222222222", UserID: "11111111-1111-1111-1111-111111111111"}
		registry := &availabilityNotificationRegistry{fakeRegistry: newFakeRegistry(), record: record}
		g := newGateway(nil, registry, nil)
		g.authOffLocalMode = true
		registry.record.GatewayURL = g.instanceURL
		upstream := &notificationAvailability{enabled: tc.available, fail: tc.fail}
		g.matchingAvailability = upstream
		body, _ := json.Marshal(map[string]any{"connectionId": record.ConnectionID, "userId": record.UserID, "message": map[string]string{"eventType": tc.event}})
		w := httptest.NewRecorder()
		g.serveNotification(w, httptest.NewRequest("POST", "/delivery", strings.NewReader(string(body))))
		if w.Code != tc.status || upstream.calls != tc.calls {
			t.Fatalf("%s: status=%d calls=%d", tc.event, w.Code, upstream.calls)
		}
	}
}

func TestMatchingAvailabilityClientUsesServiceAuthentication(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/partners/driver/availability" || r.Header.Get("Authorization") != "Bearer service-test-token" {
			t.Error("wrong matching endpoint or service authentication")
		}
		if r.Method == "PUT" {
			var input struct {
				IsAvailable bool `json:"isAvailable"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !input.IsAvailable {
				t.Error("invalid update")
			}
		}
		_, _ = w.Write([]byte(`{"isAvailable":true,"isActive":true}`))
	}))
	defer server.Close()
	client := matchingOfferHTTPClient{endpoint: server.URL + "/offers", serviceToken: "service-test-token", client: server.Client()}
	enabled := true
	for _, value := range []*bool{nil, &enabled} {
		status, _, err := client.Availability(context.Background(), "driver", value)
		if err != nil || status != 200 {
			t.Fatalf("status=%d err=%v", status, err)
		}
	}
}

func TestDriverAvailabilityAuthorizationAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name, role, token, body string
		want                    int
		called                  bool
	}{
		{"anonymous", "driver", "", "", 401, false},
		{"customer", "customer", "session", "", 403, false},
		{"missing profile", "", "session", "", 403, false},
		{"get", "driver", "session", "", 200, true},
		{"enable", "driver", "session", `{"isAvailable":true}`, 200, true},
		{"disable", "driver", "session", `{"isAvailable":false}`, 200, true},
		{"spoof", "driver", "session", `{"isAvailable":true,"userId":"other"}`, 400, false},
		{"missing bool", "driver", "session", `{}`, 400, false},
		{"null", "driver", "session", `{"isAvailable":null}`, 400, false},
		{"string", "driver", "session", `{"isAvailable":"false"}`, 400, false},
		{"trailing", "driver", "session", `{"isAvailable":true}{}`, 400, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := sql.OpenDB(&snapshotDB{t: t, role: tc.role})
			defer db.Close()
			g := newGateway(&fakeAuthenticator{identity: identity{UserID: "11111111-1111-1111-1111-111111111111"}}, newFakeRegistry(), nil)
			upstream := &fakeAvailability{}
			g.matchingAvailability = upstream
			method := "GET"
			if tc.body != "" {
				method = "PUT"
			}
			r := httptest.NewRequest(method, "/api/partners/me/availability?userId=other", strings.NewReader(tc.body))
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			g.availabilityHTTP(db)(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if (upstream.id != "") != tc.called {
				t.Fatal("unexpected upstream invocation")
			}
			if tc.called && upstream.id != "11111111-1111-1111-1111-111111111111" {
				t.Fatal("identity was not session-derived")
			}
			if tc.called && tc.body != "" && (upstream.available == nil || *upstream.available != strings.Contains(tc.body, "true")) {
				t.Fatal("wrong availability")
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("availability must not be cached")
			}
		})
	}
}
