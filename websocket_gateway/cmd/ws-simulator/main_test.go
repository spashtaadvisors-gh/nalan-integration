package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestConnectAndRunLogsReceivedMessagesAndSendsConsoleInput(t *testing.T) {
	const token = "test-mobile-token"
	receivedFromClient := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("Authorization header = %q", got)
		}
		socket, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		defer socket.Close()
		if err := socket.WriteMessage(websocket.TextMessage, []byte(`{"type":"connection.established"}`)); err != nil {
			t.Errorf("send welcome message: %v", err)
			return
		}
		if err := socket.WriteMessage(websocket.TextMessage, []byte(`{"type":"offer.received"}`)); err != nil {
			t.Errorf("send notification: %v", err)
			return
		}
		_, message, err := socket.ReadMessage()
		if err != nil {
			t.Errorf("read client message: %v", err)
			return
		}
		receivedFromClient <- string(message)
		if err := socket.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "test complete")); err != nil {
			t.Errorf("send close message: %v", err)
		}
	}))
	defer server.Close()

	var output strings.Builder
	err := connectAndRun(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http"),
		token, nil, strings.NewReader(`{"type":"delivery.pickedup"}`+"\n"), &output)
	if err != nil {
		t.Fatalf("connectAndRun returned error: %v", err)
	}
	select {
	case message := <-receivedFromClient:
		if message != `{"type":"delivery.pickedup"}` {
			t.Fatalf("message sent to server = %q", message)
		}
	default:
		t.Fatal("server did not receive console input")
	}
	for _, expected := range []string{
		`RECEIVED: {"type":"connection.established"}`,
		`RECEIVED: {"type":"offer.received"}`,
		`SENT: {"type":"delivery.pickedup"}`,
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("console output %q does not contain %q", output.String(), expected)
		}
	}
}

func TestParseOptionsRequiresTokenFlag(t *testing.T) {
	_, err := parseOptions(nil, func(string) string { return "env-token" }, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "-token") {
		t.Fatalf("parseOptions error = %v, want missing-token error", err)
	}
}

func TestParseOptionsAcceptsTokenFlag(t *testing.T) {
	options, err := parseOptions([]string{"-token", "  user-token  "},
		func(string) string { return "different-env-token" }, &strings.Builder{})
	if err != nil {
		t.Fatalf("parseOptions returned error: %v", err)
	}
	if options.token != "user-token" {
		t.Errorf("token = %q, want trimmed flag value", options.token)
	}
}
