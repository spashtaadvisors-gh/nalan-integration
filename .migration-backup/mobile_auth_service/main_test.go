package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizePhone(t *testing.T) {
	tests := []struct {
		input string
		want  string
		valid bool
	}{
		{input: "+1 (415) 555-0123", want: "+14155550123", valid: true},
		{input: "+442071838750", want: "+442071838750", valid: true},
		{input: "4155550123", valid: false},
		{input: "+01234567", valid: false},
		{input: "+123", valid: false},
		{input: "+12345678x", valid: false},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := normalizePhone(test.input)
			if (err == nil) != test.valid {
				t.Fatalf("normalizePhone error = %v, valid = %t", err, test.valid)
			}
			if err == nil && got != test.want {
				t.Fatalf("normalizePhone = %q, want %q", got, test.want)
			}
		})
	}
}

func TestValidateMobileAuth(t *testing.T) {
	input := mobileAuthInput{Phone: "+14155550123", DeviceID: strings.Repeat("a", 32)}
	phone, hash, err := validateMobileAuth(input)
	if err != nil {
		t.Fatalf("validateMobileAuth returned error: %v", err)
	}
	if phone != input.Phone || len(hash) != 64 || hash == input.DeviceID {
		t.Fatalf("unexpected normalized values: phone=%q hash=%q", phone, hash)
	}
	input.DeviceID = "short"
	if _, _, err := validateMobileAuth(input); err == nil {
		t.Fatal("expected short device secret to be rejected")
	}
}

func TestGeneratedOTPsAreSixDigits(t *testing.T) {
	for range 100 {
		code, err := generateOTP()
		if err != nil {
			t.Fatalf("generateOTP returned error: %v", err)
		}
		if len(code) != 6 {
			t.Fatalf("OTP length = %d, want 6", len(code))
		}
		for _, char := range code {
			if char < '0' || char > '9' {
				t.Fatalf("OTP contains a non-digit: %q", code)
			}
		}
	}
}

func TestProfileValidationRejectsAdminAndBadCoordinates(t *testing.T) {
	role := "admin"
	if err := (profileInput{Role: &role}).validate(); err == nil {
		t.Fatal("expected admin role to be rejected")
	}
	role = "customer"
	latitude := 91.0
	if err := (profileInput{Role: &role, CurrentLat: &latitude}).validate(); err == nil {
		t.Fatal("expected out-of-range latitude to be rejected")
	}
}

func TestBearerTokenParsing(t *testing.T) {
	for _, test := range []struct {
		header string
		want   string
		ok     bool
	}{
		{header: "Bearer abc", want: "abc", ok: true},
		{header: "bearer abc", want: "abc", ok: true},
		{header: "Basic abc"},
		{header: "Bearer"},
		{header: "Bearer a b"},
	} {
		got, ok := bearerToken(test.header)
		if got != test.want || ok != test.ok {
			t.Errorf("bearerToken(%q) = (%q, %t), want (%q, %t)", test.header, got, ok, test.want, test.ok)
		}
	}
}

func TestRequestUserIDUsesConfiguredLocalIdentityWithoutToken(t *testing.T) {
	const localUserID = "7d047326-3289-4a6e-88db-c35ed10865b2"
	svc := &service{settings: settings{
		authOffLocalMode: true,
		localTestUserID:  localUserID,
	}}
	userID, err := requestUserID(svc, httptest.NewRequest(http.MethodGet, "/api/profiles/me", nil))
	if err != nil || userID != localUserID {
		t.Fatalf("requestUserID = (%q, %v), want configured local identity", userID, err)
	}
}

func TestLocalAuthOffSettingsRequireDevelopmentAndUUID(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("AUTH_OFF_LOCAL_MODE", "true")
	t.Setenv("APP_ENV", "development")
	t.Setenv("LOCAL_TEST_USER_ID", "7d047326-3289-4a6e-88db-c35ed10865b2")
	if _, err := loadSettings(); err != nil {
		t.Fatalf("valid local auth-off settings rejected: %v", err)
	}

	t.Setenv("APP_ENV", "production")
	if _, err := loadSettings(); err == nil {
		t.Fatal("auth-off mode was accepted outside development")
	}
	t.Setenv("APP_ENV", "development")
	t.Setenv("LOCAL_TEST_USER_ID", "not-a-uuid")
	if _, err := loadSettings(); err == nil {
		t.Fatal("auth-off mode accepted a non-UUID local test user")
	}
}

func TestHealthReturnsUnavailableWithoutDatabase(t *testing.T) {
	handler := newService(nil, settings{}).routes()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestProductionRequiresSMSAndOTPSecrets(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("SMS_PROVIDER_URL", "https://sms.example.test/send")
	t.Setenv("SMS_PROVIDER_BEARER_TOKEN", "provider-token")
	t.Setenv("OTP_PEPPER", strings.Repeat("p", 32))
	if _, err := loadSettings(); err != nil {
		t.Fatalf("loadSettings rejected valid production config: %v", err)
	}

	t.Setenv("OTP_PEPPER", "")
	if _, err := loadSettings(); err == nil {
		t.Fatal("expected production config without OTP_PEPPER to be rejected")
	}
}

func TestDecodeJSONRejectsUnknownFields(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"phone":"+14155550123","extra":true}`))
	response := httptest.NewRecorder()
	var input mobileAuthInput
	if err := decodeJSON(response, request, &input); err == nil {
		t.Fatal("expected unknown JSON field to be rejected")
	}
}

func TestRequestClientIPUsesSingleForwardedAddress(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Forwarded-For", "198.51.100.19")
	ip, err := requestClientIP(request)
	if err != nil || ip != "198.51.100.19" {
		t.Fatalf("requestClientIP = (%q, %v), want forwarded client IP", ip, err)
	}

	request.Header.Set("X-Forwarded-For", "198.51.100.19, 203.0.113.2")
	if _, err := requestClientIP(request); err == nil {
		t.Fatal("expected multiple forwarded addresses to be rejected")
	}
}
