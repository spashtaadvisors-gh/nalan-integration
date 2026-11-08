package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// A full replacement snapshot deliberately needs no client event cursor. Status
// and audited arrival steps are read in one statement from committed state.
const deliverySnapshotSQL = `
SELECT COALESCE(jsonb_agg(record ORDER BY created_at DESC), '[]'::jsonb)
FROM (
 SELECT d.created_at, jsonb_build_object(
  'id', d.delivery_id, 'status', upper(d.status), 'createdAt', d.created_at,
  'arrivedPickup', EXISTS (SELECT 1 FROM delivery_event_audit a WHERE a.delivery_id = d.delivery_id AND a.event_type = 'PartnerArrivedAtPickup'),
  'arrivedDropoff', EXISTS (SELECT 1 FROM delivery_event_audit a WHERE a.delivery_id = d.delivery_id AND a.event_type = 'PartnerArrivedAtDropoff'),
  'pickup', jsonb_build_object('contactName', d.pickup_contact_name, 'contactPhone', d.pickup_contact_phone,
    'address', jsonb_build_object('line1', d.pickup_line1, 'city', d.pickup_city, 'postalCode', COALESCE(d.pickup_postal_code, ''), 'country', d.pickup_country, 'latitude', d.pickup_latitude, 'longitude', d.pickup_longitude)),
  'dropoff', jsonb_build_object('contactName', d.dropoff_contact_name, 'contactPhone', d.dropoff_contact_phone,
    'address', jsonb_build_object('line1', d.dropoff_line1, 'city', d.dropoff_city, 'postalCode', COALESCE(d.dropoff_postal_code, ''), 'country', d.dropoff_country, 'latitude', d.dropoff_latitude, 'longitude', d.dropoff_longitude))
 ) AS record
 FROM deliveries d
  WHERE (($2 = 'customer' AND d.customer_user_id = $1::uuid)
      OR ($2 = 'driver' AND d.partner_user_id = $1::uuid))
    AND lower(d.status) NOT IN ('delivered', 'cancelled', 'failed')
) owned`

func (g *gateway) deliverySnapshotHTTP(database *sql.DB) http.HandlerFunc {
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
		if errors.Is(err, sql.ErrNoRows) || (err == nil && role != "customer" && role != "driver") {
			http.Error(w, "a customer or driver profile is required", http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "could not load account profile", http.StatusServiceUnavailable)
			return
		}
		var deliveries json.RawMessage
		if err := database.QueryRowContext(ctx, deliverySnapshotSQL, current.UserID, role).Scan(&deliveries); err != nil {
			http.Error(w, "could not recover deliveries", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]json.RawMessage{"deliveries": deliveries})
	}
}
