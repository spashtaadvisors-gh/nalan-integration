package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// No external test database is required to verify the HTTP authorization
// boundary and the identity/role bound to the ownership-filtered query.
type snapshotDB struct {
	t           *testing.T
	role        string
	fail        bool
	queries     int
	historyPage []byte
	historyLimit int64
	historyCursor *deliveryHistoryCursor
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
	if query == deliveryHistorySQL || query == deliveryHistoryAfterCursorSQL {
		limitIndex := 2
		if query == deliveryHistoryAfterCursorSQL {
			limitIndex = 4
			if len(args) != 5 || s.historyCursor == nil {
				s.t.Fatal("cursor history query must include its stable key")
			}
			createdAt, ok := args[2].Value.(time.Time)
			if !ok || createdAt.Format(time.RFC3339Nano) != s.historyCursor.CreatedAt ||
				args[3].Value != s.historyCursor.ID {
				s.t.Fatal("cursor history query did not use the expected creation time and delivery ID")
			}
		}
		if args[1].Value != s.role || args[limitIndex].Value != s.historyLimit {
			s.t.Fatal("history query must use the stored role and a bounded page size")
		}
		return &snapshotRows{value: s.historyPage}, nil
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
	if strings.Contains(deliverySnapshotSQL, "LIMIT") {
		t.Fatal("active recovery must not truncate the complete active assignment set")
	}
	for _, predicate := range []string{
		"lower(d.status) NOT IN ('delivered', 'cancelled', 'failed')",
		"d.customer_user_id = $1::uuid",
		"d.partner_user_id = $1::uuid",
	} {
		if !strings.Contains(deliverySnapshotSQL, predicate) {
			t.Fatalf("active recovery must enforce %q", predicate)
		}
	}
}

func TestDeliveryHistoryIsBoundedAndPaginated(t *testing.T) {
	const userID = "11111111-1111-1111-1111-111111111111"
	store := &snapshotDB{
		t:            t,
		role:         "customer",
		historyLimit: 3,
		historyPage: []byte(`[
			{"id":"33333333-3333-3333-3333-333333333333","createdAt":"2026-11-03T12:00:00Z"},
			{"id":"22222222-2222-2222-2222-222222222222","createdAt":"2026-11-02T12:00:00Z"},
			{"id":"11111111-1111-1111-1111-111111111111","createdAt":"2026-11-01T12:00:00Z"}
		]`),
	}
	db := sql.OpenDB(store)
	defer db.Close()
	g := newGateway(&fakeAuthenticator{identity: identity{UserID: userID}}, newFakeRegistry(), nil)
	r := httptest.NewRequest(http.MethodGet, "/api/deliveries/history?limit=2", nil)
	r.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	g.deliveryHistoryHTTP(db)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("history status = %d: %s", w.Code, w.Body)
	}
	var response struct {
		Deliveries []deliveryHistoryRecordKey `json:"deliveries"`
		NextCursor *string                    `json:"nextCursor"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Deliveries) != 2 || response.NextCursor == nil {
		t.Fatalf("history page = %d records, cursor %v; want 2 records and a cursor", len(response.Deliveries), response.NextCursor)
	}
	if response.Deliveries[0].ID != "33333333-3333-3333-3333-333333333333" ||
		response.Deliveries[1].ID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("unexpected history page: %+v", response.Deliveries)
	}
	cursor, err := decodeDeliveryHistoryCursor(*response.NextCursor)
	if err != nil || cursor.ID != response.Deliveries[1].ID {
		t.Fatalf("next cursor = %+v, err %v; want last returned record", cursor, err)
	}
	if !strings.Contains(deliveryHistorySQL, "LIMIT $3") ||
		!strings.Contains(deliveryHistoryAfterCursorSQL, "LIMIT $5") ||
		!strings.Contains(deliveryHistoryAfterCursorSQL, "(d.created_at, d.delivery_id) < ($3::timestamptz, $4::uuid)") ||
		strings.Contains(deliveryHistoryAfterCursorSQL, "$3::timestamptz IS NULL") {
		t.Fatal("history query must be bounded and use a stable keyset cursor")
	}

	next, _ := decodeDeliveryHistoryCursor(*response.NextCursor)
	cursorStore := &snapshotDB{
		t:            t,
		role:         "customer",
		historyLimit: 3,
		historyCursor: &next,
		historyPage: []byte(`[
			{"id":"11111111-1111-1111-1111-111111111111","createdAt":"2026-11-01T12:00:00Z"}
		]`),
	}
	cursorDB := sql.OpenDB(cursorStore)
	defer cursorDB.Close()
	cursorGateway := newGateway(&fakeAuthenticator{identity: identity{UserID: userID}}, newFakeRegistry(), nil)
	cursorRequest := httptest.NewRequest(http.MethodGet,
		"/api/deliveries/history?limit=2&cursor="+url.QueryEscape(*response.NextCursor), nil)
	cursorRequest.Header.Set("Authorization", "Bearer token")
	cursorResponse := httptest.NewRecorder()
	cursorGateway.deliveryHistoryHTTP(cursorDB)(cursorResponse, cursorRequest)
	if cursorResponse.Code != http.StatusOK || !strings.Contains(cursorResponse.Body.String(), "11111111-1111-1111-1111-111111111111") {
		t.Fatalf("cursor page status/body = %d/%s", cursorResponse.Code, cursorResponse.Body)
	}
}

func TestDeliveryHistoryRejectsInvalidLimitsAndCursors(t *testing.T) {
	for _, path := range []string{
		"/api/deliveries/history?limit=0",
		"/api/deliveries/history?limit=101",
		"/api/deliveries/history?cursor=not-a-cursor",
	} {
		t.Run(path, func(t *testing.T) {
			store := &snapshotDB{t: t, role: "customer"}
			db := sql.OpenDB(store)
			defer db.Close()
			g := newGateway(&fakeAuthenticator{
				identity: identity{UserID: "11111111-1111-1111-1111-111111111111"},
			}, newFakeRegistry(), nil)
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set("Authorization", "Bearer token")
			w := httptest.NewRecorder()
			g.deliveryHistoryHTTP(db)(w, r)
			if w.Code != http.StatusBadRequest || store.queries != 0 {
				t.Fatalf("status/queries = %d/%d, want 400/0", w.Code, store.queries)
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
