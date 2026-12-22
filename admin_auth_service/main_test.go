package main

import "testing"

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
