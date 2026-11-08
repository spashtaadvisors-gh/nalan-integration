package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

const (
	defaultDeliveryHistoryLimit = 25
	maxDeliveryHistoryLimit     = 100
)

// History is keyset-paginated so adding new orders does not shift records
// between pages. The recovery snapshot remains separate and always complete
// for active work.
const deliveryHistoryQueryPrefix = `
SELECT COALESCE(jsonb_agg(record ORDER BY created_at DESC, delivery_id DESC), '[]'::jsonb)
FROM (
 SELECT d.created_at, d.delivery_id, jsonb_build_object(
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
     OR ($2 = 'driver' AND d.partner_user_id = $1::uuid))`

const deliveryHistorySQL = deliveryHistoryQueryPrefix + `
 ORDER BY d.created_at DESC, d.delivery_id DESC
  LIMIT $3
) page`

const deliveryHistoryAfterCursorSQL = deliveryHistoryQueryPrefix + `
   AND (d.created_at, d.delivery_id) < ($3::timestamptz, $4::uuid)
  ORDER BY d.created_at DESC, d.delivery_id DESC
  LIMIT $5
) page`

type deliveryHistoryCursor struct {
	CreatedAt string `json:"createdAt"`
	ID        string `json:"id"`
}

type deliveryHistoryRecordKey struct {
	CreatedAt string `json:"createdAt"`
	ID        string `json:"id"`
}

func decodeDeliveryHistoryCursor(value string) (deliveryHistoryCursor, error) {
	var cursor deliveryHistoryCursor
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(raw, &cursor) != nil {
		return cursor, errors.New("invalid cursor")
	}
	if _, err := time.Parse(time.RFC3339Nano, cursor.CreatedAt); err != nil {
		return cursor, errors.New("invalid cursor")
	}
	if _, err := uuid.Parse(cursor.ID); err != nil {
		return cursor, errors.New("invalid cursor")
	}
	return cursor, nil
}

func encodeDeliveryHistoryCursor(cursor deliveryHistoryCursor) string {
	raw, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (g *gateway) deliveryHistoryHTTP(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		current, status, message := g.authenticateMobileRequest(r)
		if status != 0 {
			http.Error(w, message, status)
			return
		}

		limit := defaultDeliveryHistoryLimit
		if value := r.URL.Query().Get("limit"); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > maxDeliveryHistoryLimit {
				http.Error(w, "limit must be between 1 and 100", http.StatusBadRequest)
				return
			}
			limit = parsed
		}

		var cursor deliveryHistoryCursor
		cursorValue := r.URL.Query().Get("cursor")
		if cursorValue != "" {
			var err error
			cursor, err = decodeDeliveryHistoryCursor(cursorValue)
			if err != nil {
				http.Error(w, "invalid history cursor", http.StatusBadRequest)
				return
			}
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

		var cursorCreatedAt any
		query := deliveryHistorySQL
		args := []any{current.UserID, role, limit + 1}
		if cursorValue != "" {
			createdAt, err := time.Parse(time.RFC3339Nano, cursor.CreatedAt)
			if err != nil {
				http.Error(w, "invalid history cursor", http.StatusBadRequest)
				return
			}
			cursorCreatedAt = createdAt
			query = deliveryHistoryAfterCursorSQL
			args = []any{current.UserID, role, cursorCreatedAt, cursor.ID, limit + 1}
		}

		var rawDeliveries json.RawMessage
		if err := database.QueryRowContext(ctx, query, args...).Scan(&rawDeliveries); err != nil {
			http.Error(w, "could not load delivery history", http.StatusServiceUnavailable)
			return
		}

		var deliveries []json.RawMessage
		if err := json.Unmarshal(rawDeliveries, &deliveries); err != nil {
			http.Error(w, "could not decode delivery history", http.StatusServiceUnavailable)
			return
		}
		var nextCursor *string
		if len(deliveries) > limit {
			var last deliveryHistoryRecordKey
			if err := json.Unmarshal(deliveries[limit-1], &last); err != nil || last.ID == "" || last.CreatedAt == "" {
				http.Error(w, "could not decode delivery history cursor", http.StatusServiceUnavailable)
				return
			}
			value := encodeDeliveryHistoryCursor(deliveryHistoryCursor{CreatedAt: last.CreatedAt, ID: last.ID})
			nextCursor = &value
			deliveries = deliveries[:limit]
		}
		page, err := json.Marshal(deliveries)
		if err != nil {
			http.Error(w, "could not encode delivery history", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Deliveries json.RawMessage `json:"deliveries"`
			NextCursor *string         `json:"nextCursor"`
		}{Deliveries: page, NextCursor: nextCursor})
	}
}
