package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type api struct {
redis               redis.UniversalClient
availabilityKey     string
	db                  *gorm.DB
	disableInternalMTLS bool
	serviceToken        string
	authOffLocalMode    bool
}

type acceptOfferRequest struct {
	EventType     string `json:"eventType"`
	OfferID       string `json:"offerId"`
	PartnerUserID string `json:"partnerUserId"`
}

type acceptedOffer struct {
	DeliveryID uuid.UUID
}

var errOfferNotAcceptable = errors.New("offer is no longer available for this partner")

func newRouter(service api) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	router.HandleMethodNotAllowed = true
	router.GET("/healthz", service.health)
	router.POST("/offers", service.acceptOffer)
router.GET("/partners/:partnerID/availability", service.availability)
router.PUT("/partners/:partnerID/availability", service.availability)
	router.NoRoute(func(context *gin.Context) {
		context.String(http.StatusNotFound, "404 page not found\n")
	})
	router.NoMethod(func(context *gin.Context) {
		writeAPIError(context, http.StatusMethodNotAllowed, "method not allowed")
	})
	return router
}

func (service api) health(context *gin.Context) {
	if err := service.db.WithContext(context.Request.Context()).Exec("SELECT 1").Error; err != nil {
		log.Printf("health check database query failed: %v", err)
		writeAPIError(context, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	context.Status(http.StatusNoContent)
}

func (service api) acceptOffer(context *gin.Context) {
	request := context.Request
	if !service.authorized(request) {
		writeAPIError(context, http.StatusUnauthorized, "gateway authentication is required")
		return
	}
	request.Body = http.MaxBytesReader(context.Writer, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var input acceptOfferRequest
	if err := decoder.Decode(&input); err != nil {
		writeAPIError(context, http.StatusBadRequest, "request body must be a valid offer acceptance JSON object")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeAPIError(context, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return
	}
	if input.EventType != "OfferAcceptedByPartner" {
		writeAPIError(context, http.StatusBadRequest, "eventType must be OfferAcceptedByPartner")
		return
	}
	offerID, err := uuid.Parse(strings.TrimSpace(input.OfferID))
	if err != nil {
		writeAPIError(context, http.StatusBadRequest, "offerId must be a valid UUID")
		return
	}
	partnerID, err := uuid.Parse(strings.TrimSpace(input.PartnerUserID))
	if err != nil {
		writeAPIError(context, http.StatusBadRequest, "partnerUserId must be a valid UUID")
		return
	}
	result, err := acceptOffer(request.Context(), service.db, offerID, partnerID)
	if errors.Is(err, errOfferNotAcceptable) {
		writeAPIError(context, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		log.Printf("offer acceptance failed: %v", err)
		writeAPIError(context, http.StatusInternalServerError, "unable to accept offer")
		return
	}
	context.JSON(http.StatusOK, map[string]string{
		"delivery_id": result.DeliveryID.String(),
		"status":      "ASSIGNED",
	})
}

func (service api) authorized(request *http.Request) bool {
	if service.authOffLocalMode {
		return true
	}
	if !service.disableInternalMTLS {
		return request.TLS != nil && len(request.TLS.VerifiedChains) > 0
	}
	const prefix = "Bearer "
	header := request.Header.Get("Authorization")
	if service.serviceToken == "" || !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return len(provided) == len(service.serviceToken) &&
		subtle.ConstantTimeCompare([]byte(provided), []byte(service.serviceToken)) == 1
}

func acceptOffer(ctx context.Context, database *gorm.DB, offerID, partnerID uuid.UUID) (acceptedOffer, error) {
	var accepted acceptedOffer
	err := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var offer deliveryOffer
		if err := transaction.
			Select("delivery_id").
			Where("offer_id = ? AND partner_user_id = ?", offerID, partnerID).
			First(&offer).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errOfferNotAcceptable
			}
			return fmt.Errorf("find offer delivery: %w", err)
		}

		var requested delivery
		if err := transaction.
			Select("delivery_id", "customer_user_id", "partner_user_id", "status").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&requested, "delivery_id = ?", offer.DeliveryID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errOfferNotAcceptable
			}
			return fmt.Errorf("load assignable delivery: %w", err)
		}
		if requested.PartnerUserID != nil || (requested.Status != "REQUESTED" && requested.Status != "MATCHING") {
			return errOfferNotAcceptable
		}

		if err := transaction.
			Where("offer_id = ? AND partner_user_id = ? AND status = ? AND expires_at > ?",
				offerID, partnerID, "SENT", time.Now().UTC()).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&offer).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errOfferNotAcceptable
			}
			return fmt.Errorf("load active offer: %w", err)
		}

		now := time.Now().UTC()
		result := transaction.Model(&delivery{}).
			Where("delivery_id = ? AND partner_user_id IS NULL AND status IN ?", offer.DeliveryID, []string{"REQUESTED", "MATCHING"}).
			Updates(map[string]any{"partner_user_id": partnerID, "status": "ASSIGNED", "assigned_at": now})
		if result.Error != nil {
			return fmt.Errorf("assign delivery: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return errOfferNotAcceptable
		}
		result = transaction.Model(&deliveryOffer{}).
			Where("offer_id = ? AND status = ?", offerID, "SENT").
			Updates(map[string]any{"status": "ACCEPTED", "responded_at": now})
		if result.Error != nil {
			return fmt.Errorf("accept delivery offer: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return errOfferNotAcceptable
		}
		result = transaction.Model(&deliveryOffer{}).
			Where("delivery_id = ? AND offer_id <> ? AND status = ?", offer.DeliveryID, offerID, "SENT").
			Updates(map[string]any{"status": "CANCELLED", "responded_at": now})
		if result.Error != nil {
			return fmt.Errorf("cancel remaining delivery offers: %w", result.Error)
		}
		if err := createAssignmentOutboxEvents(
			transaction, offerID, offer.DeliveryID, requested.CustomerUserID, partnerID, now,
		); err != nil {
			return err
		}
		accepted.DeliveryID = offer.DeliveryID
		return nil
	})
	if err != nil {
		return acceptedOffer{}, err
	}
	return accepted, nil
}

func createAssignmentOutboxEvents(
	transaction *gorm.DB,
	offerID, deliveryID, customerID, partnerID uuid.UUID,
	occurredAt time.Time,
) error {
	events := []struct {
		eventType string
		offerID   *uuid.UUID
	}{
		{
			eventType: "OfferAcceptedByPartner",
			offerID:   &offerID,
		},
		{
			eventType: "DeliveryAssigned",
		},
	}
	for _, event := range events {
		eventID := uuid.New()
		payloadFields := map[string]any{
			"event_id":            eventID,
			"eventType":           event.eventType,
			"deliveryId":          deliveryID,
			"customer_id":         customerID,
			"delivery_partner_id": partnerID,
			"partnerUserId":       partnerID,
			"timestamp":           occurredAt,
			"version":             1,
		}
		if event.offerID != nil {
			payloadFields["offerId"] = *event.offerID
		}
		payload, err := json.Marshal(payloadFields)
		if err != nil {
			return fmt.Errorf("serialize %s event: %w", event.eventType, err)
		}
		if err := transaction.Create(&outboxEvent{
			EventID:       eventID,
			AggregateType: "delivery",
			AggregateID:   deliveryID,
			EventType:     event.eventType,
			Payload:       jsonb(payload),
			CreatedAt:     occurredAt,
		}).Error; err != nil {
			return fmt.Errorf("create %s outbox event: %w", event.eventType, err)
		}
		if err := transaction.Create(&deliveryEventAudit{
			EventID:    eventID,
			DeliveryID: deliveryID,
			EventType:  event.eventType,
			Payload:    jsonb(payload),
			CreatedAt:  occurredAt,
		}).Error; err != nil {
			return fmt.Errorf("audit %s event: %w", event.eventType, err)
		}
	}
	return nil
}

func writeAPIError(context *gin.Context, status int, message string) {
	context.JSON(status, map[string]string{"error": message})
}
