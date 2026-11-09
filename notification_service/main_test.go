package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

func TestLoadSettingsUsesConfiguredKafkaCAFile(t *testing.T) {
	t.Setenv("KAFKA_NOTIFICATION_SERVICE_USERNAME", "notification-service")
	t.Setenv("KAFKA_NOTIFICATION_SERVICE_PASSWORD", "test-password")
	t.Setenv("KAFKA_SSL_CA_FILE", "/tmp/kafka-ca.pem")
	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.kafkaEndpoint != "kafka:9092" {
		t.Errorf("Kafka endpoint = %q, want kafka:9092", value.kafkaEndpoint)
	}
	if value.kafkaCAFile != "/tmp/kafka-ca.pem" {
		t.Errorf("Kafka CA file = %q, want /tmp/kafka-ca.pem", value.kafkaCAFile)
	}
}

func TestNewKafkaTLSConfigTrustsConfiguredCA(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test Kafka CA"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create CA certificate: %v", err)
	}
	caFile := filepath.Join(t.TempDir(), "kafka-ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatalf("write CA certificate: %v", err)
	}

	tlsConfig, err := newKafkaTLSConfig(caFile)
	if err != nil {
		t.Fatalf("newKafkaTLSConfig returned error: %v", err)
	}
	certificate, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse test CA certificate: %v", err)
	}
	if _, err := certificate.Verify(x509.VerifyOptions{
		Roots:       tlsConfig.RootCAs,
		CurrentTime: time.Now(),
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		t.Fatalf("configured CA pool does not trust Kafka CA: %v", err)
	}
}

func TestGatewayHTTPClientDoesNotVerifyServerCertificateOrPresentClientCertificate(t *testing.T) {
	presentedCertificates := -1
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presentedCertificates = len(r.TLS.PeerCertificates)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := newGatewayHTTPClient()
	defer client.CloseIdleConnections()

	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("call gateway over TLS: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("response status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}
	if presentedCertificates != 0 {
		t.Fatalf("client certificates presented = %d, want none", presentedCertificates)
	}
}

type fakeConnectionFinder struct {
	connections []gatewayConnection
	err         error
	userID      string
	calls       int
	emptyFirst  bool
}

func (finder *fakeConnectionFinder) FindByUser(_ context.Context, userID string) ([]gatewayConnection, error) {
	finder.userID = userID
	finder.calls++
	if finder.emptyFirst && finder.calls == 1 {
		return nil, nil
	}
	matched := make([]gatewayConnection, 0, len(finder.connections))
	for _, connection := range finder.connections {
		if connection.UserID == userID {
			matched = append(matched, connection)
		}
	}
	return matched, finder.err
}

type fakeGatewayNotifier struct {
	connections []gatewayConnection
	paths       []string
	messages    []json.RawMessage
	err         error
}

type fakeMessageReader struct {
	message  kafka.Message
	fetched  bool
	commits  int
	onCommit func()
}

func (reader *fakeMessageReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	if !reader.fetched {
		reader.fetched = true
		return reader.message, nil
	}
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (reader *fakeMessageReader) CommitMessages(_ context.Context, messages ...kafka.Message) error {
	reader.commits += len(messages)
	if reader.onCommit != nil {
		reader.onCommit()
	}
	return nil
}

func (notifier *fakeGatewayNotifier) Notify(_ context.Context, connection gatewayConnection, path string, message json.RawMessage) error {
	notifier.connections = append(notifier.connections, connection)
	notifier.paths = append(notifier.paths, path)
	notifier.messages = append(notifier.messages, message)
	return notifier.err
}

func TestNotificationRoutesOfferToPartnerConnections(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	const connectionID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	message := []byte(`{"eventType":"OfferSentToPartner","deliveryId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","delivery_partner_id":"7d047326-3289-4a6e-88db-c35ed10865b2"}`)
	finder := &fakeConnectionFinder{connections: []gatewayConnection{{
		ConnectionID: connectionID, UserID: partnerID, GatewayURL: "https://gateway-one:8443",
	}}}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{connections: finder, notifier: notifier}

	handled, err := service.NotifyEvent(context.Background(), kafka.Message{Value: message})
	if err != nil {
		t.Fatalf("NotifyEvent returned error: %v", err)
	}
	if !handled || finder.userID != partnerID {
		t.Fatalf("handled=%t recipient=%q, want partner %q", handled, finder.userID, partnerID)
	}
	if len(notifier.connections) != 1 || notifier.paths[0] != "/offers" {
		t.Fatalf("gateway calls = %+v paths=%v, want one /offers call", notifier.connections, notifier.paths)
	}
	if string(notifier.messages[0]) != string(message) {
		t.Fatalf("forwarded message = %s, want original event %s", notifier.messages[0], message)
	}
}

func TestNotificationRoutesDeliveryStatusToCustomer(t *testing.T) {
	const customerID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	message := []byte(`{"eventType":"ItemPickedUp","deliveryId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","customer_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc","delivery_partner_id":"7d047326-3289-4a6e-88db-c35ed10865b2"}`)
	finder := &fakeConnectionFinder{connections: []gatewayConnection{{
		ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:       customerID,
		GatewayURL:   "https://gateway-two:8443",
	}}}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{connections: finder, notifier: notifier}

	handled, err := service.NotifyEvent(context.Background(), kafka.Message{Value: message})
	if err != nil {
		t.Fatalf("NotifyEvent returned error: %v", err)
	}
	if !handled || finder.userID != customerID {
		t.Fatalf("handled=%t recipient=%q want customer %q", handled, finder.userID, customerID)
	}
	if len(notifier.paths) != 1 || notifier.paths[0] != "/delivery" {
		t.Fatalf("gateway paths = %v, want /delivery", notifier.paths)
	}
}

func TestNotificationRoutesPickupArrivalToCustomer(t *testing.T) {
	const customerID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	message := []byte(`{"eventType":"PartnerArrivedAtPickup","deliveryId":"bbbbbbbb-bbbb-4bbb-8bbb-cccccccccccc","customer_id":"` + customerID + `"}`)
	finder := &fakeConnectionFinder{connections: []gatewayConnection{{
		ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:       customerID,
		GatewayURL:   "https://gateway-one:8443",
	}}}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{connections: finder, notifier: notifier}

	handled, err := service.NotifyEvent(context.Background(), kafka.Message{Value: message})
	if err != nil {
		t.Fatalf("NotifyEvent returned error: %v", err)
	}
	if !handled || finder.userID != customerID {
		t.Fatalf("handled=%t recipient=%q, want customer %q", handled, finder.userID, customerID)
	}
	if len(notifier.paths) != 1 || notifier.paths[0] != "/delivery" {
		t.Fatalf("gateway paths = %v, want /delivery", notifier.paths)
	}
}

func TestNotificationRoutesAssignmentToPartnerAndCustomer(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	const customerID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	message := []byte(`{"eventType":"DeliveryAssigned","delivery_partner_id":"` + partnerID + `","customer_id":"` + customerID + `"}`)
	finder := &fakeConnectionFinder{connections: []gatewayConnection{
		{ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", UserID: partnerID, GatewayURL: "https://gateway-one:8443"},
		{ConnectionID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", UserID: customerID, GatewayURL: "https://gateway-two:8443"},
	}}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{connections: finder, notifier: notifier}
	handled, err := service.NotifyEvent(context.Background(), kafka.Message{Value: message})
	if err != nil {
		t.Fatalf("NotifyEvent returned error: %v", err)
	}
	if !handled || finder.calls != 2 || len(notifier.connections) != 2 {
		t.Fatalf("handled=%t lookups=%d notifications=%d, want both recipients", handled, finder.calls, len(notifier.connections))
	}
	if notifier.connections[0].UserID != partnerID || notifier.connections[1].UserID != customerID {
		t.Fatalf("notified user IDs = %s, %s", notifier.connections[0].UserID, notifier.connections[1].UserID)
	}
}

func TestNotificationKeepsLegacyAssignmentPartnerRouting(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	finder := &fakeConnectionFinder{connections: []gatewayConnection{{
		ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:       partnerID,
		GatewayURL:   "https://gateway-one:8443",
	}}}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{connections: finder, notifier: notifier}
	handled, err := service.NotifyEvent(context.Background(), kafka.Message{
		Value: []byte(`{"eventType":"DeliveryAssigned","partnerUserId":"` + partnerID + `"}`),
	})
	if err != nil {
		t.Fatalf("NotifyEvent returned error: %v", err)
	}
	if !handled || finder.userID != partnerID || len(notifier.connections) != 1 {
		t.Fatalf("handled=%t recipient=%q notifications=%d", handled, finder.userID, len(notifier.connections))
	}
}

func TestNotificationWaitsWhenRecipientHasNoActiveConnection(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	service := notificationService{
		connections: &fakeConnectionFinder{},
		notifier:    &fakeGatewayNotifier{},
	}
	handled, err := service.NotifyEvent(context.Background(), kafka.Message{
		Value: []byte(`{"eventType":"DeliveryAssigned","delivery_partner_id":"7d047326-3289-4a6e-88db-c35ed10865b2","customer_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}`),
	})
	if !handled || err == nil || !strings.Contains(err.Error(), partnerID) {
		t.Fatalf("handled=%t err=%v, want active-connection error for %s", handled, err, partnerID)
	}
}

func TestConsumerDoesNotCommitUntilRecipientReconnects(t *testing.T) {
	const partnerID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &fakeMessageReader{message: kafka.Message{
		Value: []byte(`{"eventType":"DeliveryAssigned","delivery_partner_id":"7d047326-3289-4a6e-88db-c35ed10865b2","customer_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}`),
	}}
	reader.onCommit = cancel
	finder := &fakeConnectionFinder{
		emptyFirst: true,
		connections: []gatewayConnection{
			{
				ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
				UserID:       partnerID,
				GatewayURL:   "https://gateway-one:8443",
			},
			{
				ConnectionID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
				UserID:       "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
				GatewayURL:   "https://gateway-two:8443",
			},
		},
	}
	notifier := &fakeGatewayNotifier{}
	service := notificationService{
		connections: finder,
		notifier:    notifier,
	}

	if err := consumeDeliveryEvents(ctx, reader, service); err != nil {
		t.Fatalf("consumeDeliveryEvents returned error: %v", err)
	}
	if finder.calls != 3 {
		t.Fatalf("connection lookups = %d, want 3", finder.calls)
	}
	if reader.commits != 1 {
		t.Fatalf("commits = %d, want 1 after reconnection", reader.commits)
	}
	if len(notifier.connections) != 2 {
		t.Fatalf("notifications = %d, want partner and customer", len(notifier.connections))
	}
}

func TestNotificationIgnoresUnsupportedEvents(t *testing.T) {
	service := notificationService{
		connections: &fakeConnectionFinder{},
		notifier:    &fakeGatewayNotifier{},
	}
	handled, err := service.NotifyEvent(context.Background(), kafka.Message{
		Value: []byte(`{"eventType":"OfferExpired"}`),
	})
	if handled || err != nil {
		t.Fatalf("handled=%t err=%v, want unsupported event to be ignored", handled, err)
	}
}

func TestHTTPGatewayNotifierPostsConnectionAndUser(t *testing.T) {
	var received notificationRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/delivery" {
			t.Errorf("request = %s %s, want POST /delivery", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode notification: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	notifier := httpGatewayNotifier{client: server.Client()}
	message := json.RawMessage(`{"eventType":"ItemDelivered"}`)
	err := notifier.Notify(context.Background(), gatewayConnection{
		ConnectionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		UserID:       "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		GatewayURL:   server.URL,
	}, "/delivery", message)
	if err != nil {
		t.Fatalf("Notify returned error: %v", err)
	}
	if received.ConnectionID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" ||
		received.UserID != "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" ||
		string(received.Message) != string(message) {
		t.Fatalf("request body = %+v", received)
	}
}

func TestNotificationRetriesOperationalFailures(t *testing.T) {
	wantErr := errors.New("Redis unavailable")
	finder := &fakeConnectionFinder{err: wantErr}
	service := notificationService{
		connections: finder,
		notifier:    &fakeGatewayNotifier{},
	}
	_, err := service.NotifyEvent(context.Background(), kafka.Message{
		Value: []byte(`{"eventType":"DeliveryAssigned","delivery_partner_id":"7d047326-3289-4a6e-88db-c35ed10865b2","customer_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}`),
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("NotifyEvent error = %v, want %v", err, wantErr)
	}
}
