package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	webSocketTicketPrefix = "routerunner:ws-ticket:"
	webSocketTicketTTL    = 30 * time.Second
)

var errInvalidWebSocketTicket = errors.New("invalid or expired websocket ticket")

func (g *gateway) createWebSocketTicket(w http.ResponseWriter, r *http.Request) {
	current, status, message := g.authenticateMobileRequest(r)
	if status != 0 {
		http.Error(w, message, status)
		return
	}
	if g.ticketStore == nil {
		http.Error(w, "websocket authentication unavailable", http.StatusServiceUnavailable)
		return
	}
	var randomTicket [32]byte
	if _, err := rand.Read(randomTicket[:]); err != nil {
		http.Error(w, "could not create websocket ticket", http.StatusInternalServerError)
		return
	}
	ticket := base64.RawURLEncoding.EncodeToString(randomTicket[:])
	ticketHash := sha256.Sum256([]byte(ticket))
	payload, err := json.Marshal(struct {
		UserID          string `json:"userId"`
		DeviceSessionID string `json:"deviceSessionId"`
	}{UserID: current.UserID, DeviceSessionID: current.DeviceSessionID})
	if err != nil {
		http.Error(w, "could not create websocket ticket", http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	key := webSocketTicketPrefix + hex.EncodeToString(ticketHash[:])
	if err := g.ticketStore.Set(ctx, key, payload, webSocketTicketTTL).Err(); err != nil {
		http.Error(w, "websocket authentication unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		Ticket     string `json:"ticket"`
		ExpiresInS int    `json:"expiresInSeconds"`
	}{Ticket: ticket, ExpiresInS: int(webSocketTicketTTL.Seconds())})
}

func (g *gateway) consumeWebSocketTicket(ctx context.Context, ticket string) (identity, error) {
	if g.ticketStore == nil {
		return identity{}, errors.New("websocket ticket store is unavailable")
	}
	if len(ticket) < 32 || len(ticket) > 128 {
		return identity{}, errInvalidWebSocketTicket
	}
	ticketHash := sha256.Sum256([]byte(ticket))
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	payload, err := g.ticketStore.GetDel(ctx, webSocketTicketPrefix+hex.EncodeToString(ticketHash[:])).Bytes()
	if errors.Is(err, redis.Nil) {
		return identity{}, errInvalidWebSocketTicket
	}
	if err != nil {
		return identity{}, fmt.Errorf("read one-time websocket ticket: %w", err)
	}
	var value struct {
		UserID          string `json:"userId"`
		DeviceSessionID string `json:"deviceSessionId"`
	}
	if err := json.Unmarshal(payload, &value); err != nil || strings.TrimSpace(value.UserID) == "" {
		return identity{}, errInvalidWebSocketTicket
	}
	return identity{UserID: value.UserID, DeviceSessionID: value.DeviceSessionID}, nil
}

func webSocketTicketFromProtocols(header string) string {
	for _, protocol := range strings.Split(header, ",") {
		protocol = strings.TrimSpace(protocol)
		if strings.HasPrefix(protocol, "rr-ticket.") {
			return strings.TrimPrefix(protocol, "rr-ticket.")
		}
	}
	return ""
}
