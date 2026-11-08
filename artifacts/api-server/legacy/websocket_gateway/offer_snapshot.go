package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const offerSnapshotSQL = `
SELECT COALESCE(jsonb_agg(jsonb_build_object(
 'offerId', offer_id,
 'deliveryId', delivery_id,
 'expiresAt', expires_at
) ORDER BY offered_at DESC), '[]'::jsonb)
FROM delivery_offers
WHERE partner_user_id = $1::uuid
  AND status = 'SENT'
  AND expires_at > NOW()`

func (g *gateway) offerSnapshotHTTP(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		current, status, message := g.authenticateMobileRequest(r)
		if status != 0 {
			http.Error(w, message, status)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		role, err := profileRole(ctx, database, current.UserID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && role != "driver") {
			http.Error(w, "a driver profile is required", http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "could not load account profile", http.StatusServiceUnavailable)
			return
		}

		var offers json.RawMessage
		if err := database.QueryRowContext(ctx, offerSnapshotSQL, current.UserID).Scan(&offers); err != nil {
			http.Error(w, "could not recover offers", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]json.RawMessage{"offers": offers})
	}
}
