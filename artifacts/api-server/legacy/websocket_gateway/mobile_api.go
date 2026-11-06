package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxMobileCommandSize = 1 << 20

func (g *gateway) authenticateMobileRequest(r *http.Request) (identity, int, string) {
	if g.authOffLocalMode {
		return identity{UserID: g.localTestUserID, DeviceSessionID: "local-test-session"}, 0, ""
	}

	token, ok := bearerToken(r.Header.Get("Authorization"))
	if !ok {
		return identity{}, http.StatusUnauthorized, "bearer token required"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	current, err := g.authenticator.Authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, errInvalidToken) {
			return identity{}, http.StatusUnauthorized, "invalid or expired access token"
		}
		return identity{}, http.StatusServiceUnavailable, "authentication service unavailable"
	}
	return current, 0, ""
}

func profileRole(ctx context.Context, database *sql.DB, userID string) (string, error) {
	var role string
	err := database.QueryRowContext(ctx, `SELECT role FROM profiles WHERE user_id = $1`, userID).Scan(&role)
	return role, err
}

func (g *gateway) createDeliveryHTTP(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		current, status, message := g.authenticateMobileRequest(r)
		if status != 0 {
			http.Error(w, message, status)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		role, err := profileRole(ctx, database, current.UserID)
		cancel()
		if errors.Is(err, sql.ErrNoRows) || (err == nil && role != "customer") {
			http.Error(w, "a customer profile is required", http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "could not load account profile", http.StatusServiceUnavailable)
			return
		}
		if g.deliveryService == nil {
			http.Error(w, "delivery service unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.ContentLength > maxMobileCommandSize {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxMobileCommandSize+1))
		if err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if len(body) > maxMobileCommandSize {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		if !json.Valid(body) {
			http.Error(w, "request body must be valid JSON", http.StatusBadRequest)
			return
		}

		callCtx, callCancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer callCancel()
		responseStatus, responseBody, err := g.deliveryService.CreateDelivery(callCtx, current.UserID, body)
		if err != nil {
			http.Error(w, "delivery service unavailable", http.StatusServiceUnavailable)
			return
		}
		writeServiceResponse(w, responseStatus, responseBody)
	}
}

func (g *gateway) acceptOfferHTTP(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		current, status, message := g.authenticateMobileRequest(r)
		if status != 0 {
			http.Error(w, message, status)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		role, err := profileRole(ctx, database, current.UserID)
		cancel()
		if errors.Is(err, sql.ErrNoRows) || (err == nil && role != "driver") {
			http.Error(w, "a driver profile is required", http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "could not load account profile", http.StatusServiceUnavailable)
			return
		}
		if g.matchingOffers == nil {
			http.Error(w, "matching service unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.ContentLength > maxAuthRequestSize {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		var input struct {
			OfferID string `json:"offerId"`
		}
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxAuthRequestSize+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.OfferID) == "" {
			http.Error(w, "offerId is required", http.StatusBadRequest)
			return
		}
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			http.Error(w, "request body must contain exactly one JSON object", http.StatusBadRequest)
			return
		}

		callCtx, callCancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer callCancel()
		responseStatus, responseBody, err := g.matchingOffers.AcceptOffer(
			callCtx, strings.TrimSpace(input.OfferID), current.UserID,
		)
		if err != nil {
			http.Error(w, "matching service unavailable", http.StatusServiceUnavailable)
			return
		}
		writeServiceResponse(w, responseStatus, responseBody)
	}
}

func writeServiceResponse(w http.ResponseWriter, status int, body []byte) {
	if status < 100 || status > 599 {
		http.Error(w, "upstream service returned an invalid response", http.StatusBadGateway)
		return
	}
	if status >= http.StatusInternalServerError {
		http.Error(w, "upstream service unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
