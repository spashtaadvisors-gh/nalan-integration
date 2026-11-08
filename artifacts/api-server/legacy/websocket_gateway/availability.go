package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func (g *gateway) availabilityHTTP(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		current, status, message := g.authenticateMobileRequest(r)
		if status != 0 {
			http.Error(w, message, status)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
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
		var input struct {
			IsAvailable *bool `json:"isAvailable"`
		}
		if r.Method == http.MethodPut {
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil || input.IsAvailable == nil {
				http.Error(w, "isAvailable must be a boolean", http.StatusBadRequest)
				return
			}
			if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
				http.Error(w, "expected one JSON object", http.StatusBadRequest)
				return
			}
		}
		if g.matchingAvailability == nil {
			http.Error(w, "matching service unavailable", http.StatusServiceUnavailable)
			return
		}
		status, body, err := g.matchingAvailability.Availability(ctx, current.UserID, input.IsAvailable)
		if err != nil {
			http.Error(w, "matching service unavailable", http.StatusServiceUnavailable)
			return
		}
		writeServiceResponse(w, status, body)
	}
}
