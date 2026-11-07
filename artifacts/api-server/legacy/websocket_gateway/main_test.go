package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDeliveryHTTPClientVerifiesServerAndDoesNotPresentClientCertificate(t *testing.T) {
	presentedCertificates := -1
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presentedCertificates = len(r.TLS.PeerCertificates)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := newDeliveryHTTPClient(settings{
		deliveryServiceURL: server.URL,
		authOffLocalMode:   true,
	})
	if err != nil {
		t.Fatalf("create delivery HTTP client: %v", err)
	}
	defer client.client.CloseIdleConnections()
	serverTransport := server.Client().Transport.(*http.Transport)
	clientTransport := client.client.Transport.(*http.Transport)
	clientTransport.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    serverTransport.TLSClientConfig.RootCAs,
	}

	status, _, err := client.CreateDelivery(context.Background(), "user-id", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("call delivery service over TLS: %v", err)
	}
	if status != http.StatusNoContent {
		t.Fatalf("response status = %d, want %d", status, http.StatusNoContent)
	}
	if presentedCertificates != 0 {
		t.Fatalf("client certificates presented = %d, want none", presentedCertificates)
	}
}

func TestNotificationEndpointDoesNotRequireClientCertificate(t *testing.T) {
	gateway := newGateway(&fakeAuthenticator{}, newFakeRegistry(), nil)
	gateway.notificationServiceToken = "test-notification-token"
	request := httptest.NewRequest(http.MethodPost, "/offers", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer test-notification-token")
	response := httptest.NewRecorder()

	gateway.serveNotification(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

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

type fakeDeliveryService struct {
	called     chan deliveryCall
	milestones chan milestoneCall
	status     int
	body       []byte
	err        error
}

type deliveryCall struct {
	userID  string
	payload json.RawMessage
}

type milestoneCall struct {
	partnerID  string
	deliveryID string
	eventType  string
}

func (s *fakeDeliveryService) CreateDelivery(_ context.Context, userID string, payload json.RawMessage) (int, []byte, error) {
	s.called <- deliveryCall{userID: userID, payload: append(json.RawMessage(nil), payload...)}
	return s.status, s.body, s.err
}

func (s *fakeDeliveryService) ReportMilestone(
	_ context.Context,
	partnerID, deliveryID, eventType string,
) (int, []byte, error) {
	s.milestones <- milestoneCall{partnerID: partnerID, deliveryID: deliveryID, eventType: eventType}
	return s.status, s.body, s.err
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

func TestWebSocketDeliveryRequestCallsDeliveryService(t *testing.T) {
	const deliveryPayload = `{"pickup":{"contactName":"Sender"},"dropoff":{"contactName":"Receiver"}}`
	deliveryService := &fakeDeliveryService{
		called: make(chan deliveryCall, 1),
		status: http.StatusCreated,
		body:   []byte(`{"delivery_id":"delivery-id","status":"REQUESTED"}`),
	}
	gateway := newGateway(&fakeAuthenticator{identity: identity{
		UserID: "verified-user", DeviceSessionID: "verified-session",
	}}, newFakeRegistry(), nil)
	gateway.deliveryService = deliveryService
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer secret-token")
	socket, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial websocket (response %#v): %v", response, err)
	}
	defer socket.Close()
	var welcome map[string]any
	if err := socket.ReadJSON(&welcome); err != nil {
		t.Fatalf("read connection welcome: %v", err)
	}
	if err := socket.WriteJSON(map[string]any{
		"type": "delivery.request", "request": json.RawMessage(deliveryPayload),
	}); err != nil {
		t.Fatalf("write delivery request: %v", err)
	}

	select {
	case call := <-deliveryService.called:
		if call.userID != "verified-user" {
			t.Fatalf("delivery user ID = %q, want authenticated identity", call.userID)
		}
		if string(call.payload) != deliveryPayload {
			t.Fatalf("delivery payload = %s, want %s", call.payload, deliveryPayload)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("delivery service was not called")
	}
	var result deliveryCreatedMessage
	if err := socket.ReadJSON(&result); err != nil {
		t.Fatalf("read delivery result: %v", err)
	}
	if result.Type != "delivery.created" || result.DeliveryID != "delivery-id" || result.Status != "REQUESTED" {
		t.Fatalf("delivery result = %+v", result)
	}
}

func TestWebSocketAuthOffModeUsesConfiguredLocalIdentity(t *testing.T) {
	const localUserID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	authenticator := &fakeAuthenticator{}
	registry := newFakeRegistry()
	gateway := newGateway(authenticator, registry, nil)
	gateway.authOffLocalMode = true
	gateway.localTestUserID = localUserID
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	socket, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial unauthenticated websocket (response %#v): %v", response, err)
	}
	defer socket.Close()
	var welcome map[string]any
	if err := socket.ReadJSON(&welcome); err != nil {
		t.Fatalf("read connection welcome: %v", err)
	}

	select {
	case record := <-registry.registered:
		if record.UserID != localUserID || record.DeviceSessionID != "local-test-session" {
			t.Fatalf("registered identity = %+v", record)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("websocket connection was not registered")
	}
	if authenticator.token != "" {
		t.Fatalf("authenticator was called with token %q in auth-off mode", authenticator.token)
	}
}

func TestDeliveryHTTPClientPostsAuthenticatedUserAndRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/delivery" {
			t.Errorf("request = %s %s, want POST /delivery", r.Method, r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("X-User-Id") != "verified-user" || r.Header.Get("X-User-Roles") != "customer" {
			t.Errorf("identity headers = %q/%q", r.Header.Get("X-User-Id"), r.Header.Get("X-User-Roles"))
		}
		if got := r.Header.Get("Authorization"); got != "Bearer delivery-test-token" {
			t.Errorf("Authorization = %q, want gateway service token", got)
		}
		var input map[string]any
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if input["pickup"] == nil || input["dropoff"] == nil {
			t.Errorf("forwarded request body = %v", input)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"delivery_id":"delivery-id","status":"REQUESTED"}`))
	}))
	defer server.Close()
	client := deliveryHTTPClient{
		endpoint: server.URL + "/delivery", client: server.Client(), serviceToken: "delivery-test-token",
	}
	status, body, err := client.CreateDelivery(context.Background(), "verified-user",
		json.RawMessage(` { "pickup": {}, "dropoff": {} } `))
	if err != nil {
		t.Fatalf("CreateDelivery returned error: %v", err)
	}
	if status != http.StatusCreated || !json.Valid(body) {
		t.Fatalf("CreateDelivery response = %d %s", status, body)
	}
}

func TestNotificationServiceBearerTokenAuthorization(t *testing.T) {
	if !hasBearerToken("Bearer notification-test-token", "notification-test-token") {
		t.Fatal("valid notification service token was rejected")
	}
	if hasBearerToken("Bearer wrong-token", "notification-test-token") {
		t.Fatal("incorrect notification service token was accepted")
	}
	if hasBearerToken("Bearer notification-test-token", "") {
		t.Fatal("request was authorized when the expected token was empty")
	}
}

func TestAuthOffLocalModeAcceptsUnauthenticatedNotificationCallback(t *testing.T) {
	gateway := newGateway(nil, newFakeRegistry(), nil)
	gateway.authOffLocalMode = true
	request := httptest.NewRequest(http.MethodPost, "/delivery", strings.NewReader(`{}`))
	response := httptest.NewRecorder()

	gateway.serveNotification(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want request validation status %d", response.Code, http.StatusBadRequest)
	}
}

func TestGatewayProxiesMobileRegistrationToAuthService(t *testing.T) {
	authService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/mobile/auth/start" {
			t.Errorf("auth service request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer client-session" {
			t.Errorf("Authorization = %q, want bearer token forwarded", got)
		}
		if r.Header.Get("X-User-Id") != "" || r.Header.Get("X-User-Roles") != "" {
			t.Errorf("client-supplied identity headers were forwarded")
		}
		if got := r.Header.Get("X-Forwarded-For"); got != "198.51.100.19" {
			t.Errorf("X-Forwarded-For = %q, want gateway-observed client IP", got)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode auth request: %v", err)
		}
		if body["phone"] != "+14155550123" || body["deviceId"] != "installation-secret" {
			t.Errorf("auth request body = %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"next":"otp","debugCode":"123456"}`))
	}))
	defer authService.Close()

	proxy, err := newMobileAuthProxy(authService.URL)
	if err != nil {
		t.Fatalf("create mobile auth proxy: %v", err)
	}
	gateway := newGateway(&fakeAuthenticator{}, newFakeRegistry(), nil)
	gateway.mobileAuthProxy = proxy
	handler := gateway.routes(nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/api/mobile/auth/start",
		strings.NewReader(`{"phone":"+14155550123","deviceId":"installation-secret"}`))
	request.RemoteAddr = "198.51.100.19:4567"
	request.Header.Set("Authorization", "Bearer client-session")
	request.Header.Set("X-User-Id", "attacker-controlled-user")
	request.Header.Set("X-User-Roles", "admin")
	request.Header.Set("X-Forwarded-For", "203.0.113.200")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := response.Body.String(); got != "{\"next\":\"otp\",\"debugCode\":\"123456\"}" {
		t.Errorf("response body = %q", got)
	}
}

func TestMobileAuthProxyRejectsOversizedBody(t *testing.T) {
	proxy, err := newMobileAuthProxy("http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("create mobile auth proxy: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/mobile/auth/verify",
		strings.NewReader(strings.Repeat("x", maxAuthRequestSize+1)))
	response := httptest.NewRecorder()
	proxy.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestGatewayProxiesProfileRegistration(t *testing.T) {
	authService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/profiles/me" {
			t.Errorf("auth service request = %s %s, want PUT /api/profiles/me", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer verified-session" {
			t.Errorf("Authorization = %q, want bearer token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"userId":"user-123","role":"customer","isAvailable":false,"allowRoleSwitching":true}`))
	}))
	defer authService.Close()

	proxy, err := newMobileAuthProxy(authService.URL)
	if err != nil {
		t.Fatalf("create mobile auth proxy: %v", err)
	}
	gateway := newGateway(&fakeAuthenticator{}, newFakeRegistry(), nil)
	gateway.mobileAuthProxy = proxy
	request := httptest.NewRequest(http.MethodPut, "/api/profiles/me",
		strings.NewReader(`{"role":"customer","displayName":"Alex"}`))
	request.Header.Set("Authorization", "Bearer verified-session")
	response := httptest.NewRecorder()
	gateway.routes(nil, nil).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	var profile map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &profile); err != nil {
		t.Fatalf("decode profile response: %v", err)
	}
	if profile["userId"] != "user-123" {
		t.Fatalf("profile response = %v", profile)
	}
}

func TestGatewayProxiesPartnerLocationWithoutTrustingIdentityHeaders(t *testing.T) {
	const accessToken = "mobile-access-token"
	locationService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/location" {
			t.Errorf("location service request = %s %s, want POST /location", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+accessToken {
			t.Errorf("Authorization = %q, want forwarded bearer token", got)
		}
		for _, name := range []string{"X-User-Id", "X-User-Roles", "X-Forwarded-For", "Forwarded"} {
			if got := r.Header.Get(name); got != "" {
				t.Errorf("%s = %q, should not be forwarded", name, got)
			}
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode location request: %v", err)
		}
		if body["latitude"] != 37.3 || body["longitude"] != -121.8 || body["partnerId"] != nil {
			t.Errorf("location request body = %v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer locationService.Close()

	proxy, err := newLocationServiceProxy(locationService.URL)
	if err != nil {
		t.Fatalf("create location service proxy: %v", err)
	}
	gateway := newGateway(&fakeAuthenticator{}, newFakeRegistry(), nil)
	gateway.locationServiceProxy = proxy
	request := httptest.NewRequest(http.MethodPost, "/api/partners/me/location",
		strings.NewReader(`{"latitude":37.3,"longitude":-121.8}`))
	request.RemoteAddr = "198.51.100.19:4567"
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("X-User-Id", "attacker-controlled-user")
	request.Header.Set("X-User-Roles", "admin")
	request.Header.Set("X-Forwarded-For", "203.0.113.200")
	response := httptest.NewRecorder()

	gateway.routes(nil, nil).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body)
	}
	if response.Body.Len() != 0 {
		t.Fatalf("response body = %q, want empty", response.Body.String())
	}
}

func TestWebSocketDeliveryMilestonesCallDeliveryService(t *testing.T) {
	const deliveryID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	deliveryService := &fakeDeliveryService{
		milestones: make(chan milestoneCall, 2),
		status:     http.StatusOK,
	}
	gateway := newGateway(&fakeAuthenticator{identity: identity{
		UserID: "verified-partner", DeviceSessionID: "verified-session",
	}}, newFakeRegistry(), nil)
	gateway.deliveryService = deliveryService
	server := httptest.NewServer(http.HandlerFunc(gateway.serveWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer partner-token")
	socket, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial websocket (response %#v): %v", response, err)
	}
	defer socket.Close()
	var welcome map[string]any
	if err := socket.ReadJSON(&welcome); err != nil {
		t.Fatalf("read connection welcome: %v", err)
	}

	for _, test := range []struct {
		messageType string
		eventType   string
		status      string
	}{
		{"delivery.arrived_pickup", "PartnerArrivedAtPickup", "ASSIGNED"},
		{"delivery.pickedup", "ItemPickedUp", "PICKED_UP"},
		{"delivery.arrived_dropoff", "PartnerArrivedAtDropoff", "PICKED_UP"},
		{"delivery.delivered", "ItemDelivered", "DELIVERED"},
	} {
		deliveryService.body = []byte(`{"delivery_id":"` + deliveryID +
			`","event_type":"` + test.eventType + `","status":"` + test.status + `"}`)
		if err := socket.WriteJSON(map[string]string{
			"type": test.messageType, "delivery_id": deliveryID,
		}); err != nil {
			t.Fatalf("write %s message: %v", test.messageType, err)
		}
		select {
		case call := <-deliveryService.milestones:
			if call.partnerID != "verified-partner" || call.deliveryID != deliveryID || call.eventType != test.eventType {
				t.Fatalf("milestone call = %+v, want authenticated partner, %s, %s", call, deliveryID, test.eventType)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("delivery service was not called for %s", test.messageType)
		}
		var result deliveryMilestoneReportedMessage
		if err := socket.ReadJSON(&result); err != nil {
			t.Fatalf("read %s result: %v", test.messageType, err)
		}
		if result.Type != "delivery.milestone.updated" ||
			result.DeliveryID != deliveryID || result.EventType != test.eventType || result.Status != test.status {
			t.Fatalf("milestone result = %+v", result)
		}
	}
}

func TestDeliveryHTTPClientReportsPartnerMilestone(t *testing.T) {
	const deliveryID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/delivery/"+deliveryID+"/milestones" {
			t.Errorf("request = %s %s, want POST /delivery/%s/milestones", r.Method, r.URL.Path, deliveryID)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("X-User-Id") != "verified-partner" ||
			r.Header.Get("X-User-Roles") != "delivery_partner" {
			t.Errorf("identity headers = %q/%q", r.Header.Get("X-User-Id"), r.Header.Get("X-User-Roles"))
		}
		var input map[string]string
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("decode milestone request: %v", err)
		}
		if input["eventType"] != "ItemPickedUp" {
			t.Errorf("eventType = %q, want ItemPickedUp", input["eventType"])
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"delivery_id":"` + deliveryID +
			`","event_type":"ItemPickedUp","status":"PICKED_UP"}`))
	}))
	defer server.Close()
	client := deliveryHTTPClient{endpoint: server.URL + "/delivery", client: server.Client()}
	status, body, err := client.ReportMilestone(
		context.Background(), "verified-partner", deliveryID, "ItemPickedUp",
	)
	if err != nil {
		t.Fatalf("ReportMilestone returned error: %v", err)
	}
	if status != http.StatusOK || !json.Valid(body) {
		t.Fatalf("ReportMilestone response = %d %s", status, body)
	}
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
