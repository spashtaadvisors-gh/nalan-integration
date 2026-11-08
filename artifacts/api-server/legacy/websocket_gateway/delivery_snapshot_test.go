package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// No external test database is required to verify the HTTP authorization
// boundary and the identity/role bound to the ownership-filtered query.
type snapshotDB struct {
	t       *testing.T
	role    string
	fail    bool
	queries int
}

func (s *snapshotDB) Connect(context.Context) (driver.Conn, error) { return s, nil }
func (s *snapshotDB) Driver() driver.Driver                        { return s }
func (s *snapshotDB) Open(string) (driver.Conn, error)             { return s, nil }
func (s *snapshotDB) Prepare(string) (driver.Stmt, error)          { return nil, errors.New("unsupported") }
func (s *snapshotDB) Close() error                                 { return nil }
func (s *snapshotDB) Begin() (driver.Tx, error)                    { return nil, errors.New("unsupported") }
func (s *snapshotDB) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	s.queries++
	if args[0].Value != "11111111-1111-1111-1111-111111111111" {
		s.t.Fatal("query used an identity other than the authenticated user")
	}
	if s.fail {
		return nil, errors.New("database unavailable")
	}
	if strings.Contains(query, "SELECT role FROM profiles") {
		if s.role == "" {
			return &snapshotRows{}, nil
		}
		return &snapshotRows{value: s.role}, nil
	}
	if query == offerSnapshotSQL {
		if len(args) != 1 || args[0].Value != "11111111-1111-1111-1111-111111111111" {
			s.t.Fatal("offer snapshot must use the authenticated driver identity")
		}
		return &snapshotRows{value: []byte(`[{"offerId":"owned-offer","deliveryId":"owned-delivery","expiresAt":"2099-01-01T00:00:00Z"}]`)}, nil
	}
	if query != deliverySnapshotSQL || len(args) != 2 || args[1].Value != s.role {
		s.t.Fatal("snapshot must use ownership-filtered SQL and the stored profile role")
	}
	return &snapshotRows{value: []byte(`[{"id":"owned","status":"PICKED_UP","arrivedPickup":true,"arrivedDropoff":true}]`)}, nil
}

type snapshotRows struct{ value driver.Value }

func (*snapshotRows) Columns() []string { return []string{"value"} }
func (*snapshotRows) Close() error      { return nil }
func (r *snapshotRows) Next(dest []driver.Value) error {
	if r.value == nil {
		return io.EOF
	}
	dest[0], r.value = r.value, nil
	return nil
}

func TestDeliverySnapshotAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, role, token string
		authErr           error
		dbFail            bool
		want, queries     int
	}{
		{"missing token", "customer", "", nil, false, 401, 0},
		{"revoked session", "customer", "token", errInvalidToken, false, 401, 0},
		{"unknown profile", "", "token", nil, false, 403, 1},
		{"unsupported role", "admin", "token", nil, false, 403, 1},
		{"customer", "customer", "token", nil, false, 200, 2},
		{"driver", "driver", "token", nil, false, 200, 2},
		{"database failure", "customer", "token", nil, true, 503, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &snapshotDB{t: t, role: tc.role, fail: tc.dbFail}
			db := sql.OpenDB(store)
			defer db.Close()
			g := newGateway(&fakeAuthenticator{
				identity: identity{UserID: "11111111-1111-1111-1111-111111111111"},
				err:      tc.authErr,
			}, newFakeRegistry(), nil)
			r := httptest.NewRequest(http.MethodGet, "/api/deliveries?userId=someone-else&role=driver", nil)
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			g.deliverySnapshotHTTP(db)(w, r)
			if w.Code != tc.want || store.queries != tc.queries {
				t.Fatalf("status/queries = %d/%d, want %d/%d", w.Code, store.queries, tc.want, tc.queries)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("private snapshots must not be cached")
			}
			if w.Code == 200 && !strings.Contains(w.Body.String(), `"arrivedDropoff":true`) {
				t.Fatal("missing persisted milestone state")
			}
		})
	}
}

func TestOfferSnapshotAuthorization(t *testing.T) {
	const userID = "11111111-1111-1111-1111-111111111111"
	for _, tc := range []struct {
		name, role, token string
		authErr           error
		dbFail            bool
		want, queries     int
	}{
		{"missing token", "driver", "", nil, false, 401, 0},
		{"revoked session", "driver", "token", errInvalidToken, false, 401, 0},
		{"unknown profile", "", "token", nil, false, 403, 1},
		{"customer profile", "customer", "token", nil, false, 403, 1},
		{"driver profile", "driver", "token", nil, false, 200, 2},
		{"database failure", "driver", "token", nil, true, 503, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &snapshotDB{t: t, role: tc.role, fail: tc.dbFail}
			db := sql.OpenDB(store)
			defer db.Close()
			g := newGateway(&fakeAuthenticator{
				identity: identity{UserID: userID},
				err:      tc.authErr,
			}, newFakeRegistry(), nil)
			r := httptest.NewRequest(http.MethodGet, "/api/partners/me/offers?userId=attacker", nil)
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			g.routes(db, nil).ServeHTTP(w, r)
			if w.Code != tc.want || store.queries != tc.queries {
				t.Fatalf("status/queries = %d/%d, want %d/%d: %s", w.Code, store.queries, tc.want, tc.queries, w.Body)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("private offer snapshots must not be cached")
			}
			if w.Code == http.StatusOK && !strings.Contains(w.Body.String(), `"offerId":"owned-offer"`) {
				t.Fatalf("missing authenticated driver's offers: %s", w.Body)
			}
		})
	}

	for _, predicate := range []string{
		"partner_user_id = $1::uuid",
		"status = 'SENT'",
		"expires_at > NOW()",
	} {
		if !strings.Contains(offerSnapshotSQL, predicate) {
			t.Fatalf("offer snapshot query must enforce %q", predicate)
		}
	}
}
