package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fakeAuthenticator struct {
	identity   identity
	identities map[string]identity
	err        error
	token      string
}

func (a *fakeAuthenticator) Authenticate(_ context.Context, token string) (identity, error) {
	a.token = token
	if result, ok := a.identities[token]; ok {
		return result, nil
	}
	return a.identity, a.err
}

func (a *fakeAuthenticator) ValidateSession(context.Context, identity) error {
	return nil
}

type fakeRegistry struct {
	registered chan connectionRecord
	removed    chan connectionRecord
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{
		registered: make(chan connectionRecord, 4),
		removed:    make(chan connectionRecord, 4),
	}
}

func (r *fakeRegistry) Register(_ context.Context, record connectionRecord, ttl time.Duration) error {
	if ttl != connectionTTL {
		return errors.New("unexpected connection TTL")
	}
	r.registered <- record
	return nil
}

func (r *fakeRegistry) Refresh(context.Context, connectionRecord, time.Duration) error {
	return nil
}

func (r *fakeRegistry) Remove(_ context.Context, record connectionRecord) error {
	r.removed <- record
	return nil
}

func (r *fakeRegistry) FindByUser(context.Context, string) ([]connectionRecord, error) {
	return nil, nil
}

func (r *fakeRegistry) FindBySession(context.Context, string) ([]connectionRecord, error) {
	return nil, nil
}

func TestWebSocketConnectionUsesVerifiedIdentityAndCleansUp(t *testing.T) {
	auth := &fakeAuthenticator{identity: identity{
		UserID: "verified-user", DeviceSessionID: "verified-session",
	}}
	registry := newFakeRegistry()
	gateway := newGateway(auth, registry, nil)
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer secret-token")
	socket, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial websocket (response %#v): %v", response, err)
	}
	defer socket.Close()

	var welcome struct {
		Type         string `json:"type"`
		ConnectionID string `json:"connection_id"`
	}
	if err := socket.ReadJSON(&welcome); err != nil {
		t.Fatalf("read connection welcome: %v", err)
	}
	if welcome.Type != "connection.established" || welcome.ConnectionID == "" {
		t.Fatalf("unexpected welcome message: %+v", welcome)
	}
	record := <-registry.registered
	if record.ConnectionID != welcome.ConnectionID {
		t.Fatalf("registered connection ID = %q, welcome ID = %q", record.ConnectionID, welcome.ConnectionID)
	}
	if record.UserID != "verified-user" || record.DeviceSessionID != "verified-session" {
		t.Fatalf("registry identity = %+v, want verified identity", record)
	}
	if auth.token != "secret-token" {
		t.Fatalf("authenticated token = %q, want bearer token", auth.token)
	}
	if !record.ConnectedAt.Equal(record.LastSeenAt) {
		t.Fatalf("initial timestamps differ: connected=%s last_seen=%s", record.ConnectedAt, record.LastSeenAt)
	}

	if err := socket.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")); err != nil {
		t.Fatalf("close websocket: %v", err)
	}
	select {
	case removed := <-registry.removed:
		if removed.ConnectionID != record.ConnectionID {
			t.Fatalf("removed connection = %+v, want %q", removed, record.ConnectionID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("connection was not removed after disconnect")
	}
}

func TestGatewayManagesMultipleDeviceConnectionsForOneUser(t *testing.T) {
	auth := &fakeAuthenticator{identities: map[string]identity{
		"device-token-one": {UserID: "same-user", DeviceSessionID: "session-one"},
		"device-token-two": {UserID: "same-user", DeviceSessionID: "session-two"},
	}}
	registry := newFakeRegistry()
	gateway := newGateway(auth, registry, nil)
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	sockets := make([]*websocket.Conn, 0, 2)
	records := make([]connectionRecord, 0, 2)
	for _, token := range []string{"device-token-one", "device-token-two"} {
		header := http.Header{}
		header.Set("Authorization", "Bearer "+token)
		socket, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatalf("dial websocket (response %#v): %v", response, err)
		}
		sockets = append(sockets, socket)
		var welcome struct {
			ConnectionID string `json:"connection_id"`
		}
		if err := socket.ReadJSON(&welcome); err != nil {
			t.Fatalf("read connection welcome: %v", err)
		}
		record := <-registry.registered
		if record.ConnectionID != welcome.ConnectionID {
			t.Fatalf("registered ID %q does not match welcome ID %q", record.ConnectionID, welcome.ConnectionID)
		}
		records = append(records, record)
	}
	defer func() {
		for _, socket := range sockets {
			_ = socket.Close()
		}
	}()

	if records[0].ConnectionID == records[1].ConnectionID {
		t.Fatal("connections received the same connection_id")
	}
	if records[0].UserID != "same-user" || records[1].UserID != "same-user" {
		t.Fatalf("connection users = %q and %q, want same-user", records[0].UserID, records[1].UserID)
	}
	if records[0].DeviceSessionID == records[1].DeviceSessionID {
		t.Fatal("different device sessions were not kept distinct")
	}

	for _, socket := range sockets {
		_ = socket.Close()
	}
	for range records {
		select {
		case <-registry.removed:
		case <-time.After(3 * time.Second):
			t.Fatal("gateway did not clean up every disconnected connection")
		}
	}
}

func TestWebSocketRequiresBearerToken(t *testing.T) {
	registry := newFakeRegistry()
	gateway := newGateway(&fakeAuthenticator{}, registry, nil)
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Basic not-a-bearer-token")
	_, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err == nil {
		t.Fatal("expected websocket handshake to be rejected")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("response = %#v, want 401", response)
	}
	select {
	case <-registry.registered:
		t.Fatal("unauthenticated connection was registered")
	default:
	}
}

func TestInvalidAccessTokenIsUnauthorized(t *testing.T) {
	registry := newFakeRegistry()
	gateway := newGateway(&fakeAuthenticator{err: errInvalidToken}, registry, nil)
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer expired-token")
	_, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err == nil {
		t.Fatal("expected websocket handshake to be rejected")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("response = %#v, want 401", response)
	}
}

func TestBearerTokenParsing(t *testing.T) {
	tests := []struct {
		header string
		want   string
		ok     bool
	}{
		{header: "Bearer abc", want: "abc", ok: true},
		{header: "bearer abc", want: "abc", ok: true},
		{header: "Basic abc"},
		{header: "Bearer"},
		{header: "Bearer a b"},
		{header: ""},
	}
	for _, test := range tests {
		got, ok := bearerToken(test.header)
		if got != test.want || ok != test.ok {
			t.Errorf("bearerToken(%q) = (%q, %t), want (%q, %t)", test.header, got, ok, test.want, test.ok)
		}
	}
}
