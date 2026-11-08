package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeOfferService struct {
	calls          int
	offer, partner string
	status         int
	body           []byte
	err            error
}

func (s *fakeOfferService) AcceptOffer(_ context.Context, offer, partner string) (int, []byte, error) {
	s.calls++
	s.offer, s.partner = offer, partner
	return s.status, s.body, s.err
}

func TestMobileCommands(t *testing.T) {
	const userID = "11111111-1111-1111-1111-111111111111"
	for _, command := range []struct{ path, role, body string }{
		{"/api/deliveries", "customer", `{"pickup":{},"dropoff":{}}`},
		{"/api/partners/me/offers/accept", "driver", `{"offerId":" offer-123 "}`},
	} {
		for _, tc := range []struct {
			name, role, body                string
			authErr                         error
			noToken, dbFail, missingService bool
			upstream                        int
			upstreamErr                     error
			want                            int
			called                          bool
		}{
			{name: "success", upstream: 201, want: 201, called: true},
			{name: "missing bearer", noToken: true, want: 401},
			{name: "expired bearer", authErr: errInvalidToken, want: 401},
			{name: "auth outage", authErr: errors.New("private auth error"), want: 503},
			{name: "wrong role", role: "admin", want: 403},
			{name: "missing profile", role: "missing", want: 403},
			{name: "profile outage", dbFail: true, want: 503},
			{name: "missing service", missingService: true, want: 503},
			{name: "malformed JSON", body: "{", want: 400},
			{name: "oversized body", body: strings.Repeat("x", maxMobileCommandSize+1), want: 413},
			{name: "conflict", upstream: 409, want: 409, called: true},
			{name: "upstream failure", upstream: 500, want: 503, called: true},
			{name: "transport failure", upstreamErr: errors.New("private network error"), want: 503, called: true},
			{name: "invalid upstream status", upstream: 0, want: 502, called: true},
		} {
			t.Run(command.path+"/"+tc.name, func(t *testing.T) {
				role := command.role
				if tc.role != "" {
					role = tc.role
				}
				if role == "missing" {
					role = ""
				}
				store := &snapshotDB{t: t, role: role, fail: tc.dbFail}
				db := sql.OpenDB(store)
				defer db.Close()
				g := newGateway(&fakeAuthenticator{identity: identity{UserID: userID}, err: tc.authErr}, newFakeRegistry(), nil)
				delivery := &fakeDeliveryService{called: make(chan deliveryCall, 1), status: tc.upstream, body: []byte(`{"result":"upstream"}`), err: tc.upstreamErr}
				offer := &fakeOfferService{status: tc.upstream, body: delivery.body, err: tc.upstreamErr}
				if !tc.missingService {
					g.deliveryService, g.matchingOffers = delivery, offer
				}
				body := command.body
				if tc.body != "" {
					body = tc.body
				}
				r := httptest.NewRequest("POST", command.path, strings.NewReader(body))
				if !tc.noToken {
					r.Header.Set("Authorization", "Bearer session")
				}
				r.Header.Set("X-User-Id", "attacker")
				r.Header.Set("X-User-Roles", command.role)
				w := httptest.NewRecorder()
				g.routes(db, nil).ServeHTTP(w, r)
				if w.Code != tc.want {
					t.Fatalf("status = %d, want %d: %s", w.Code, tc.want, w.Body)
				}
				calls := len(delivery.called) + offer.calls
				if (calls == 1) != tc.called {
					t.Fatalf("upstream calls = %d, expected call: %v", calls, tc.called)
				}
				if tc.noToken || tc.authErr != nil {
					if store.queries != 0 {
						t.Fatal("unauthenticated request queried profile")
					}
				}
				if len(delivery.called) > 0 {
					call := <-delivery.called
					if call.userID != userID || string(call.payload) != body {
						t.Fatalf("forwarded call = %+v", call)
					}
				}
				if offer.calls > 0 && (offer.partner != userID || offer.offer != "offer-123") {
					t.Fatalf("forwarded offer = %+v", offer)
				}
				if tc.want >= 500 && strings.Contains(w.Body.String(), "private") {
					t.Fatal("leaked downstream error")
				}
				if tc.called && tc.want < 500 && w.Body.String() != string(delivery.body) {
					t.Fatal("lost downstream response")
				}
			})
		}
	}
}

func TestOfferCommandRejectsAmbiguousInput(t *testing.T) {
	for _, body := range []string{`{}`, `{"offerId":" "}`, `{"offerId":"ok","partnerId":"attacker"}`, `{"offerId":"ok"} {}`, `{"offerId":123}`} {
		db := sql.OpenDB(&snapshotDB{t: t, role: "driver"})
		g := newGateway(&fakeAuthenticator{identity: identity{UserID: "11111111-1111-1111-1111-111111111111"}}, newFakeRegistry(), nil)
		service := &fakeOfferService{}
		g.matchingOffers = service
		r := httptest.NewRequest(http.MethodPost, "/api/partners/me/offers/accept", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer session")
		w := httptest.NewRecorder()
		g.routes(db, nil).ServeHTTP(w, r)
		db.Close()
		if w.Code != 400 || service.calls != 0 {
			t.Fatalf("body %s: status %d, calls %d", body, w.Code, service.calls)
		}
	}
}

func TestMobileProxiesDownstreamErrors(t *testing.T) {
	for _, proxy := range []struct {
		name, path string
		newProxy   func(string) (http.Handler, error)
	}{
		{"auth", "/api/mobile/auth/verify", newMobileAuthProxy},
		{"profile", "/api/profiles/me", newMobileAuthProxy},
		{"location", "/api/partners/me/location", newLocationServiceProxy},
	} {
		for _, status := range []int{401, 403, 429, 503, 0} {
			t.Run(proxy.name+"/"+http.StatusText(status), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"error":"downstream rejection"}`))
				}))
				defer server.Close()
				handler, err := proxy.newProxy(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				if status == 0 {
					server.Close()
				}
				g := newGateway(&fakeAuthenticator{}, newFakeRegistry(), nil)
				g.mobileAuthProxy, g.locationServiceProxy = handler, handler
				method := "POST"
				if proxy.name == "profile" {
					method = "PUT"
				}
				r := httptest.NewRequest(method, proxy.path, strings.NewReader(`{}`))
				r.Header.Set("Authorization", "Bearer session")
				w := httptest.NewRecorder()
				g.routes(nil, nil).ServeHTTP(w, r)
				want := status
				if status == 0 {
					want = 503
				}
				if w.Code != want {
					t.Fatalf("status = %d, want %d", w.Code, want)
				}
				if status != 0 && w.Body.String() != `{"error":"downstream rejection"}` {
					t.Fatalf("response lost: %s", w.Body)
				}
				if status == 0 && strings.Contains(w.Body.String(), server.URL) {
					t.Fatal("leaked internal service address")
				}
			})
		}
	}
}
