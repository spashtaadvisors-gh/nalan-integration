package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBearerToken(t *testing.T) {
	tests := []struct {
		header string
		want   string
	}{
		{"Bearer abc123", "abc123"},
		{"bearer abc123", "abc123"},
		{"Basic abc123", ""},
		{"", ""},
	}
	for _, test := range tests {
		if got := bearerToken(test.header); got != test.want {
			t.Fatalf("bearerToken(%q) = %q, want %q", test.header, got, test.want)
		}
	}
}

func TestLoadSettingsUses24HourAdminSession(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/routerunner")
	t.Setenv("ADMIN_SESSION_TTL", "1h")
	t.Setenv("APP_ENV", "")

	value, err := loadSettings()
	if err != nil {
		t.Fatalf("loadSettings returned error: %v", err)
	}
	if value.sessionTTL != 24*time.Hour {
		t.Fatalf("sessionTTL = %s, want 24h", value.sessionTTL)
	}
	if value.appEnvironment != "development" {
		t.Fatalf("appEnvironment = %q, want development", value.appEnvironment)
	}
}

func TestIsDevelopmentEnvironment(t *testing.T) {
	for _, environment := range []string{"dev", "DEV", "development", " Development "} {
		if !isDevelopmentEnvironment(environment) {
			t.Errorf("isDevelopmentEnvironment(%q) = false, want true", environment)
		}
	}
	for _, environment := range []string{"", "test", "production"} {
		if isDevelopmentEnvironment(environment) {
			t.Errorf("isDevelopmentEnvironment(%q) = true, want false", environment)
		}
	}
}

func TestAdminLogoutRequiresSession(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/admin/auth/logout", strings.NewReader("{}"))
	response := httptest.NewRecorder()

	newRouter(api{}).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestRequestAdminCodeRejectsInvalidEmail(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/admin/auth/request-code",
		strings.NewReader(`{"email":"not-an-email"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	newRouter(api{}).ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}
