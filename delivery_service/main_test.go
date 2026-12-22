package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const validRequestBody = `{
  "customerId": "11111111-1111-4111-8111-111111111111",
  "freshmartOrderId": 12345,
  "freshmartOrderNumber": "FM-12345",
  "pickupWarehouseId": 17,
  "pickup": {
    "contactName": "John Doe",
    "contactPhone": "+1-555-111-2222",
    "address": {
      "line1": "123 Main St",
      "line2": "Apartment 4B",
      "city": "San Jose",
      "state": "CA",
      "postalCode": "95112",
      "country": "US",
      "latitude": 37.338208,
      "longitude": -121.886329
    }
  },
  "dropoff": {
    "contactName": "Jane Smith",
    "contactPhone": "+1-555-333-4444",
    "address": {
      "line1": "500 Market St",
      "line2": null,
      "city": "San Francisco",
      "state": "CA",
      "postalCode": "94105",
      "country": "US",
      "latitude": 37.793600,
      "longitude": -122.395800
    }
  }
}`

func TestLoadSettingsUsesMountedTLSSecrets(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("TLS_CERT_FILE", "/unexpected/cert")
	t.Setenv("TLS_KEY_FILE", "/unexpected/key")

	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.serverCertificateFile != "/run/secrets/tls-cert" {
		t.Errorf("server certificate file = %q, want /run/secrets/tls-cert", value.serverCertificateFile)
	}
	if value.serverKeyFile != "/run/secrets/tls-key" {
		t.Errorf("server key file = %q, want /run/secrets/tls-key", value.serverKeyFile)
	}
	if value.clientCAFile != "/run/secrets/client-ca" {
		t.Errorf("client CA file = %q, want /run/secrets/client-ca", value.clientCAFile)
	}
}

func TestValidateRoles(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		wantErr bool
	}{
		{name: "customer", header: "customer"},
		{name: "customer and delivery partner", header: "customer, delivery_partner"},
		{name: "delivery partner cannot create", header: "delivery_partner", wantErr: true},
		{name: "missing role", header: "", wantErr: true},
		{name: "unknown role", header: "customer,admin", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRoles(test.header)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateRoles(%q) error = %v, wantErr %v", test.header, err, test.wantErr)
			}
		})
	}
}

func TestMilestoneTransitionRequiresOrderedProgress(t *testing.T) {
	tests := []struct {
		name      string
		status    string
		eventType string
		seen      map[string]bool
		want      string
		allowed   bool
	}{
		{"arrive at pickup", "ASSIGNED", "PartnerArrivedAtPickup", nil, "ASSIGNED", true},
		{"pickup directly from assigned", "ASSIGNED", "ItemPickedUp", nil, "PICKED_UP", true},
		{"pickup after arrival", "ASSIGNED", "ItemPickedUp", map[string]bool{"PartnerArrivedAtPickup": true}, "PICKED_UP", true},
		{"arrive at dropoff", "PICKED_UP", "PartnerArrivedAtDropoff", map[string]bool{"ItemPickedUp": true}, "PICKED_UP", true},
		{"deliver directly after pickup", "PICKED_UP", "ItemDelivered", map[string]bool{"ItemPickedUp": true}, "DELIVERED", true},
		{"deliver after dropoff", "PICKED_UP", "ItemDelivered", map[string]bool{"ItemPickedUp": true, "PartnerArrivedAtDropoff": true}, "DELIVERED", true},
		{"cannot fail after delivery", "DELIVERED", "DeliveryFailed", nil, "FAILED", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status, allowed := milestoneTransition(test.status, test.eventType, test.seen)
			if status != test.want || allowed != test.allowed {
				t.Fatalf("milestoneTransition = (%q, %t), want (%q, %t)", status, allowed, test.want, test.allowed)
			}
		})
	}
}

func TestCreateDeliveryRequiresCoordinates(t *testing.T) {
	body := strings.Replace(validRequestBody, `"latitude": 37.338208,`, `"longitude": -121.886329,`, 1)
	var input createDeliveryRequest
	if err := json.Unmarshal([]byte(body), &input); err != nil {
		t.Fatalf("decode test request: %v", err)
	}
	if err := input.validate(); err == nil {
		t.Fatal("expected missing latitude to be rejected")
	}
}

func TestDeliveryRequestedPayloadIncludesEventType(t *testing.T) {
	payload, err := json.Marshal(deliveryEvent{
		EventType:         "DeliveryRequested",
		PickupWarehouseID: 17,
	})
	if err != nil {
		t.Fatalf("marshal delivery event: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatalf("decode delivery event: %v", err)
	}
	if result["eventType"] != "DeliveryRequested" {
		t.Fatalf("eventType = %v, want DeliveryRequested", result["eventType"])
	}
	if result["pickup_warehouse_id"] != float64(17) {
		t.Fatalf("pickup_warehouse_id = %v, want 17", result["pickup_warehouse_id"])
	}
}

func TestServerTLSRequiresClientCertificateFromConfiguredCA(t *testing.T) {
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "delivery test CA"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caCertificate := issueTestCertificate(t, caTemplate, caTemplate, &caKey.PublicKey, caKey)

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(time.Hour),
		DNSNames:     []string{"delivery-service"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverCertificate := issueTestCertificate(t, serverTemplate, caCertificate, &serverKey.PublicKey, caKey)

	directory := t.TempDir()
	certificatePath := filepath.Join(directory, "delivery.crt")
	keyPath := filepath.Join(directory, "delivery.key")
	caPath := filepath.Join(directory, "client-ca.crt")
	writeTestCertificate(t, certificatePath, serverCertificate)
	writeTestKey(t, keyPath, serverKey)
	writeTestCertificate(t, caPath, caCertificate)

	config, err := newServerTLSConfig(settings{
		serverCertificateFile: certificatePath,
		serverKeyFile:         keyPath,
		clientCAFile:          caPath,
	})
	if err != nil {
		t.Fatalf("create server TLS config: %v", err)
	}
	if config.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("client auth = %v, want RequireAndVerifyClientCert", config.ClientAuth)
	}
	if config.ClientCAs == nil || len(config.ClientCAs.Subjects()) != 1 {
		t.Fatalf("client CA pool = %v, want one configured CA", config.ClientCAs)
	}
}

func issueTestCertificate(
	t *testing.T,
	template, parent *x509.Certificate,
	publicKey any,
	signer *ecdsa.PrivateKey,
) *x509.Certificate {
	t.Helper()
	certificateDER, err := x509.CreateCertificate(rand.Reader, template, parent, publicKey, signer)
	if err != nil {
		t.Fatalf("create test certificate: %v", err)
	}
	certificate, err := x509.ParseCertificate(certificateDER)
	if err != nil {
		t.Fatalf("parse test certificate: %v", err)
	}
	return certificate
}

func writeTestCertificate(t *testing.T, path string, certificate *x509.Certificate) {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}), 0o600); err != nil {
		t.Fatalf("write test certificate: %v", err)
	}
}

func writeTestKey(t *testing.T, path string, key *ecdsa.PrivateKey) {
	t.Helper()
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal test key: %v", err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write test key: %v", err)
	}
}

func TestCreateDeliveryRequiresCustomerReferenceInBody(t *testing.T) {
	body := strings.Replace(validRequestBody, `"customerId": "11111111-1111-4111-8111-111111111111",`, "", 1)
	var input createDeliveryRequest
	if err := json.Unmarshal([]byte(body), &input); err != nil {
		t.Fatalf("decode test request: %v", err)
	}
	if err := input.validate(); err == nil {
		t.Fatal("expected missing customerId to be rejected")
	}
}

func TestCreateDeliveryRequiresOrderAndWarehouseReferences(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "missing order ID",
			body: strings.Replace(validRequestBody, `"freshmartOrderId": 12345,`, "", 1),
		},
		{
			name: "missing order number",
			body: strings.Replace(validRequestBody, `"freshmartOrderNumber": "FM-12345",`, "", 1),
		},
		{
			name: "missing pickup warehouse ID",
			body: strings.Replace(validRequestBody, `"pickupWarehouseId": 17,`, "", 1),
		},
		{
			name: "zero pickup warehouse ID",
			body: strings.Replace(validRequestBody, `"pickupWarehouseId": 17,`, `"pickupWarehouseId": 0,`, 1),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var input createDeliveryRequest
			if err := json.Unmarshal([]byte(test.body), &input); err != nil {
				t.Fatalf("decode test request: %v", err)
			}
			if err := input.validate(); err == nil {
				t.Fatal("expected missing Freshmart order reference to be rejected")
			}
		})
	}
}

func TestCreateDeliveryTreatsCustomerIDAsExternalReference(t *testing.T) {
	database, mock := newMockDatabase(t)
	service := api{db: database}
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatalf("get mocked database connection: %v", err)
	}
	defer func() {
		if err := sqlDatabase.Close(); err != nil {
			t.Errorf("close mocked database: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("database expectations: %v", err)
		}
	}()
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO "deliveries".*freshmart_order_id.*freshmart_customer_id.*pickup_warehouse_id`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()
	request := httptest.NewRequest(http.MethodPost, "/delivery", strings.NewReader(validRequestBody))
	response := httptest.NewRecorder()

	newRouter(service).ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
}

func TestRouterReturnsMethodNotAllowedForKnownRoutes(t *testing.T) {
	tests := []struct {
		path        string
		method      string
		allowHeader string
	}{
		{path: "/delivery", method: http.MethodGet, allowHeader: http.MethodPost},
		{path: "/healthz", method: http.MethodPost, allowHeader: http.MethodGet},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, nil)
			response := httptest.NewRecorder()

			newRouter(api{}).ServeHTTP(response, request)

			if response.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
			}
			if got := response.Header().Get("Allow"); got != test.allowHeader {
				t.Errorf("Allow = %q, want %q", got, test.allowHeader)
			}
			var result map[string]string
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode method error response: %v", err)
			}
			if result["error"] != "method not allowed" {
				t.Errorf("error = %q, want %q", result["error"], "method not allowed")
			}
		})
	}
}

func TestCreateDeliveryWritesDeliveryAndOutboxInOneTransaction(t *testing.T) {
	database, mock := newMockDatabase(t)
	service := api{db: database}
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatalf("get mocked database connection: %v", err)
	}
	defer func() {
		if err := sqlDatabase.Close(); err != nil {
			t.Errorf("close mocked database: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("database expectations: %v", err)
		}
	}()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO "deliveries".*freshmart_order_id.*freshmart_customer_id.*pickup_warehouse_id`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	request := httptest.NewRequest(http.MethodPost, "/delivery", strings.NewReader(validRequestBody))
	response := httptest.NewRecorder()

	newRouter(service).ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	var result struct {
		DeliveryID string `json:"delivery_id"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode success response: %v", err)
	}
	if result.DeliveryID == "" || result.Status != "REQUESTED" {
		t.Fatalf("unexpected response: %+v", result)
	}
}

func TestPartnerMilestoneUpdatesDeliveryAndWritesOutboxAtomically(t *testing.T) {
	database, mock := newMockDatabase(t)
	sqlDatabase, err := database.DB()
	if err != nil {
		t.Fatalf("get mocked database connection: %v", err)
	}
	defer func() {
		if err := sqlDatabase.Close(); err != nil {
			t.Errorf("close mocked database: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("database expectations: %v", err)
		}
	}()

	deliveryID := uuid.New()
	customerID := uuid.New()
	partnerID := uuid.New()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "deliveries".*FOR UPDATE`).
		WithArgs(deliveryID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"delivery_id", "freshmart_customer_id", "driver_id", "status",
		}).AddRow(deliveryID, customerID, partnerID, "PICKED_UP"))
	mock.ExpectQuery(`SELECT "event_type" FROM "delivery_event_audit"`).
		WithArgs(deliveryID).
		WillReturnRows(sqlmock.NewRows([]string{"event_type"}).
			AddRow("ItemPickedUp").AddRow("PartnerArrivedAtDropoff"))
	mock.ExpectExec(`UPDATE "deliveries".*driver_id`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "outbox_events"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "delivery_event_audit"`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectClose()

	request := httptest.NewRequest(http.MethodPost,
		"/delivery/"+deliveryID.String()+"/milestones",
		strings.NewReader(`{"eventType":"ItemDelivered"}`))
	request.Header.Set("X-User-Id", partnerID.String())
	request.Header.Set("X-User-Roles", "delivery_partner")
	response := httptest.NewRecorder()
	newRouter(api{db: database}).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	var result map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode milestone response: %v", err)
	}
	if result["status"] != "DELIVERED" || result["event_type"] != "ItemDelivered" {
		t.Fatalf("milestone response = %+v", result)
	}
}

func TestPartnerMilestoneRequiresPartnerRole(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost,
		"/delivery/"+uuid.NewString()+"/milestones",
		strings.NewReader(`{"eventType":"ItemPickedUp"}`))
	request.Header.Set("X-User-Id", uuid.NewString())
	request.Header.Set("X-User-Roles", "customer")
	response := httptest.NewRecorder()
	newRouter(api{}).ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
}

func newMockDatabase(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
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
	return database, mock
}
