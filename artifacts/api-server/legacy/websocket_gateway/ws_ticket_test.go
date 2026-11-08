package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

func ticketGateway(t *testing.T) (*gateway, *miniredis.Miniredis) {
	t.Helper()
	store := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: store.Addr(), MaxRetries: -1})
	t.Cleanup(func() { client.Close() })
	g := newGateway(&fakeAuthenticator{identity: identity{UserID: "verified-user", DeviceSessionID: "verified-session"}}, newFakeRegistry(), nil)
	g.ticketStore = client
	return g, store
}

func issueTicket(t *testing.T, g *gateway) string {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/mobile/ws-ticket", nil)
	r.Header.Set("Authorization", "Bearer session")
	w := httptest.NewRecorder()
	g.routes(nil, g.ticketStore).ServeHTTP(w, r)
	var result struct {
		Ticket           string
		ExpiresInSeconds int
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Ticket) != 43 || result.ExpiresInSeconds != 30 {
		t.Fatalf("ticket response = %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("ticket response may be cached")
	}
	return result.Ticket
}

func TestTicketStorageExpiryAndSingleUse(t *testing.T) {
	g, store := ticketGateway(t)
	ticket := issueTicket(t, g)
	hash := sha256.Sum256([]byte(ticket))
	key := webSocketTicketPrefix + hex.EncodeToString(hash[:])
	if !store.Exists(key) || store.TTL(key) != 30*time.Second {
		t.Fatal("ticket must be hashed and expire in 30 seconds")
	}
	got, err := g.consumeWebSocketTicket(context.Background(), ticket)
	if err != nil || got.UserID != "verified-user" || got.DeviceSessionID != "verified-session" {
		t.Fatalf("identity = %+v, error = %v", got, err)
	}
	if _, err := g.consumeWebSocketTicket(context.Background(), ticket); !errors.Is(err, errInvalidWebSocketTicket) {
		t.Fatalf("reuse: %v", err)
	}
	ticket = issueTicket(t, g)
	store.FastForward(30 * time.Second)
	if _, err := g.consumeWebSocketTicket(context.Background(), ticket); !errors.Is(err, errInvalidWebSocketTicket) {
		t.Fatalf("expiry: %v", err)
	}
}

func TestTicketConcurrentConsumption(t *testing.T) {
	g, _ := ticketGateway(t)
	ticket := issueTicket(t, g)
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.consumeWebSocketTicket(context.Background(), ticket)
			if err == nil {
				successes.Add(1)
			} else if !errors.Is(err, errInvalidWebSocketTicket) {
				t.Errorf("consume: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("successful consumers = %d", successes.Load())
	}
}

func TestTicketWebSocketHandshakeAndReplay(t *testing.T) {
	g, _ := ticketGateway(t)
	ticket := issueTicket(t, g)
	server := httptest.NewServer(g.routes(nil, g.ticketStore))
	defer server.Close()
	dialer := websocket.Dialer{Subprotocols: []string{"rr-ticket." + ticket}, HandshakeTimeout: time.Second}
	socket, response, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatalf("handshake: %v (%v)", err, response)
	}
	defer socket.Close()
	socket.SetReadDeadline(time.Now().Add(time.Second))
	var welcome map[string]any
	if err := socket.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if welcome["type"] != "connection.established" {
		t.Fatalf("welcome = %v", welcome)
	}
	record := <-g.registry.(*fakeRegistry).registered
	if record.UserID != "verified-user" || record.DeviceSessionID != "verified-session" {
		t.Fatalf("identity = %+v", record)
	}
	if socket.Subprotocol() != "" {
		t.Fatal("ticket was echoed back as subprotocol")
	}
	_, response, err = dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err == nil || response.StatusCode != 401 {
		t.Fatalf("replay: %v, %v", response, err)
	}
	response.Body.Close()
}

func TestTicketFailuresAreClosed(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		authErr                       error
		noToken, noStore, brokenStore bool
		want                          int
	}{
		{name: "missing token", noToken: true, want: 401},
		{name: "invalid token", authErr: errInvalidToken, want: 401},
		{name: "auth unavailable", authErr: errors.New("private auth error"), want: 503},
		{name: "store missing", noStore: true, want: 503},
		{name: "store unavailable", brokenStore: true, want: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, store := ticketGateway(t)
			g.authenticator.(*fakeAuthenticator).err = tc.authErr
			if tc.noStore {
				g.ticketStore = nil
			}
			if tc.brokenStore {
				store.SetError("private Redis error")
			}
			r := httptest.NewRequest("POST", "/api/mobile/ws-ticket", nil)
			if !tc.noToken {
				r.Header.Set("Authorization", "Bearer session")
			}
			w := httptest.NewRecorder()
			g.routes(nil, g.ticketStore).ServeHTTP(w, r)
			if w.Code != tc.want || strings.Contains(w.Body.String(), "private") || len(store.Keys()) != 0 {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
			if tc.noStore || tc.brokenStore {
				r = httptest.NewRequest("GET", "/ws", nil)
				r.Header.Set("Sec-WebSocket-Protocol", "rr-ticket."+strings.Repeat("a", 43))
				w = httptest.NewRecorder()
				g.serveWebSocket(w, r)
				if w.Code != http.StatusServiceUnavailable {
					t.Fatalf("upgrade status = %d", w.Code)
				}
			}
		})
	}
}

func TestInvalidTicketPayloads(t *testing.T) {
	g, store := ticketGateway(t)
	for _, payload := range []string{`{`, `{}`, `{"userId":" "}`} {
		ticket := strings.Repeat("a", 43)
		hash := sha256.Sum256([]byte(ticket))
		key := webSocketTicketPrefix + hex.EncodeToString(hash[:])
		store.Set(key, payload)
		if _, err := g.consumeWebSocketTicket(context.Background(), ticket); !errors.Is(err, errInvalidWebSocketTicket) {
			t.Fatalf("payload %s: %v", payload, err)
		}
		if store.Exists(key) {
			t.Fatal("invalid payload not consumed")
		}
	}
	for _, ticket := range []string{"", "short", strings.Repeat("a", 129), strings.Repeat("b", 43)} {
		if _, err := g.consumeWebSocketTicket(context.Background(), ticket); !errors.Is(err, errInvalidWebSocketTicket) {
			t.Fatalf("ticket %q: %v", ticket, err)
		}
	}
}
