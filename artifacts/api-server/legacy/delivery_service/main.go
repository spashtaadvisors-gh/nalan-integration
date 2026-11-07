package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type settings struct {
	databaseURL           string
	listenAddress         string
	serverCertificateFile string
	serverKeyFile         string
	gatewayCAFile         string
	gatewayDNSName        string
	internalMTLSEnabled   bool
	gatewayToken          string
	authOffLocalMode      bool
}

func loadSettings() (settings, error) {
	authOffLocalMode, err := boolEnvOrDefault("AUTH_OFF_LOCAL_MODE", false)
	if err != nil {
		return settings{}, err
	}
	if authOffLocalMode && strings.ToLower(envOrDefault("APP_ENV", "production")) != "development" {
		return settings{}, errors.New("AUTH_OFF_LOCAL_MODE is allowed only when APP_ENV=development")
	}
	internalMTLSEnabled, err := boolEnvOrDefault("INTERNAL_MTLS_ENABLED", !authOffLocalMode)
	if err != nil {
		return settings{}, err
	}
	if authOffLocalMode && internalMTLSEnabled {
		return settings{}, errors.New("INTERNAL_MTLS_ENABLED must be false when AUTH_OFF_LOCAL_MODE is true")
	}
	value := settings{
		databaseURL:           os.Getenv("DATABASE_URL"),
		listenAddress:         envOrDefault("LISTEN_ADDR", ":8443"),
		serverCertificateFile: "/run/secrets/tls-cert",
		serverKeyFile:         "/run/secrets/tls-key",
		gatewayCAFile:         "/run/secrets/gateway-cert",
		gatewayDNSName:        envOrDefault("GATEWAY_CLIENT_DNS_NAME", "websocket-gateway"),
		internalMTLSEnabled:   internalMTLSEnabled,
		gatewayToken:          strings.TrimSpace(os.Getenv("GATEWAY_DELIVERY_TOKEN")),
		authOffLocalMode:      authOffLocalMode,
	}
	for name, configured := range map[string]string{
		"DATABASE_URL": value.databaseURL,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	if !value.internalMTLSEnabled && !value.authOffLocalMode && value.gatewayToken == "" {
		return settings{}, errors.New("GATEWAY_DELIVERY_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
	}
	return value, nil
}

func boolEnvOrDefault(name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return value, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

type user struct {
	UserID uuid.UUID `gorm:"column:user_id;type:uuid;primaryKey"`
}

func (user) TableName() string { return "users" }

type delivery struct {
	DeliveryID          uuid.UUID  `gorm:"column:delivery_id;type:uuid;primaryKey"`
	CustomerUserID      uuid.UUID  `gorm:"column:customer_user_id;type:uuid;not null"`
	PartnerUserID       *uuid.UUID `gorm:"column:partner_user_id;type:uuid"`
	Status              string     `gorm:"column:status;type:delivery_status;not null"`
	PickupContactName   string     `gorm:"column:pickup_contact_name;not null"`
	PickupContactPhone  string     `gorm:"column:pickup_contact_phone;not null"`
	PickupLine1         string     `gorm:"column:pickup_line1;not null"`
	PickupLine2         *string    `gorm:"column:pickup_line2"`
	PickupCity          string     `gorm:"column:pickup_city;not null"`
	PickupState         *string    `gorm:"column:pickup_state"`
	PickupPostalCode    *string    `gorm:"column:pickup_postal_code"`
	PickupCountry       string     `gorm:"column:pickup_country;not null"`
	PickupLatitude      float64    `gorm:"column:pickup_latitude;type:numeric(10,7);not null"`
	PickupLongitude     float64    `gorm:"column:pickup_longitude;type:numeric(10,7);not null"`
	DropoffContactName  string     `gorm:"column:dropoff_contact_name;not null"`
	DropoffContactPhone string     `gorm:"column:dropoff_contact_phone;not null"`
	DropoffLine1        string     `gorm:"column:dropoff_line1;not null"`
	DropoffLine2        *string    `gorm:"column:dropoff_line2"`
	DropoffCity         string     `gorm:"column:dropoff_city;not null"`
	DropoffState        *string    `gorm:"column:dropoff_state"`
	DropoffPostalCode   *string    `gorm:"column:dropoff_postal_code"`
	DropoffCountry      string     `gorm:"column:dropoff_country;not null"`
	DropoffLatitude     float64    `gorm:"column:dropoff_latitude;type:numeric(10,7);not null"`
	DropoffLongitude    float64    `gorm:"column:dropoff_longitude;type:numeric(10,7);not null"`
	RequestedAt         time.Time  `gorm:"column:requested_at;not null"`
}

func (delivery) TableName() string { return "deliveries" }

type outboxEvent struct {
	EventID       uuid.UUID `gorm:"column:event_id;type:uuid;primaryKey"`
	AggregateType string    `gorm:"column:aggregate_type;not null"`
	AggregateID   uuid.UUID `gorm:"column:aggregate_id;type:uuid;not null"`
	EventType     string    `gorm:"column:event_type;not null"`
	Payload       jsonb     `gorm:"column:payload;type:jsonb;not null"`
	Published     bool      `gorm:"column:published;not null;default:false"`
}

func (outboxEvent) TableName() string { return "outbox_events" }

type jsonb []byte

func (value jsonb) Value() (driver.Value, error) {
	if len(value) == 0 {
		return nil, nil
	}
	return string(value), nil
}

func (value *jsonb) Scan(source any) error {
	switch source := source.(type) {
	case nil:
		*value = nil
	case string:
		*value = append((*value)[:0], source...)
	case []byte:
		*value = append((*value)[:0], source...)
	default:
		return fmt.Errorf("cannot scan %T into jsonb", source)
	}
	return nil
}

type address struct {
	Line1      string   `json:"line1"`
	Line2      *string  `json:"line2"`
	City       string   `json:"city"`
	State      *string  `json:"state"`
	PostalCode *string  `json:"postalCode"`
	Country    string   `json:"country"`
	Latitude   *float64 `json:"latitude"`
	Longitude  *float64 `json:"longitude"`
}

type locationDetails struct {
	ContactName  string  `json:"contactName"`
	ContactPhone string  `json:"contactPhone"`
	Address      address `json:"address"`
}

type createDeliveryRequest struct {
	Pickup  locationDetails `json:"pickup"`
	Dropoff locationDetails `json:"dropoff"`
}

func (request createDeliveryRequest) validate() error {
	if err := request.Pickup.validate("pickup"); err != nil {
		return err
	}
	return request.Dropoff.validate("dropoff")
}

func (details locationDetails) validate(label string) error {
	if strings.TrimSpace(details.ContactName) == "" {
		return fmt.Errorf("%s.contactName is required", label)
	}
	if len(details.ContactName) > 200 {
		return fmt.Errorf("%s.contactName must be at most 200 characters", label)
	}
	if strings.TrimSpace(details.ContactPhone) == "" {
		return fmt.Errorf("%s.contactPhone is required", label)
	}
	if len(details.ContactPhone) > 30 {
		return fmt.Errorf("%s.contactPhone must be at most 30 characters", label)
	}
	if strings.TrimSpace(details.Address.Line1) == "" || len(details.Address.Line1) > 255 {
		return fmt.Errorf("%s.address.line1 is required and must be at most 255 characters", label)
	}
	if details.Address.Line2 != nil && len(*details.Address.Line2) > 255 {
		return fmt.Errorf("%s.address.line2 must be at most 255 characters", label)
	}
	if strings.TrimSpace(details.Address.City) == "" || len(details.Address.City) > 100 {
		return fmt.Errorf("%s.address.city is required and must be at most 100 characters", label)
	}
	if details.Address.State != nil && len(*details.Address.State) > 100 {
		return fmt.Errorf("%s.address.state must be at most 100 characters", label)
	}
	if details.Address.PostalCode != nil && len(*details.Address.PostalCode) > 20 {
		return fmt.Errorf("%s.address.postalCode must be at most 20 characters", label)
	}
	if strings.TrimSpace(details.Address.Country) == "" || len(details.Address.Country) > 100 {
		return fmt.Errorf("%s.address.country is required and must be at most 100 characters", label)
	}
	if details.Address.Latitude == nil || *details.Address.Latitude < -90 || *details.Address.Latitude > 90 {
		return fmt.Errorf("%s.address.latitude must be between -90 and 90", label)
	}
	if details.Address.Longitude == nil || *details.Address.Longitude < -180 || *details.Address.Longitude > 180 {
		return fmt.Errorf("%s.address.longitude must be between -180 and 180", label)
	}
	return nil
}

type deliveryEvent struct {
	EventType         string             `json:"eventType"`
	EventID           uuid.UUID          `json:"event_id"`
	DeliveryID        uuid.UUID          `json:"delivery_id"`
	OccurredAt        time.Time          `json:"occurred_at"`
	Version           int                `json:"version"`
	CustomerID        uuid.UUID          `json:"customer_id"`
	DeliveryPartnerID *uuid.UUID         `json:"delivery_partner_id,omitempty"`
	Status            string             `json:"status"`
	Pickup            locationDetails    `json:"pickup"`
	Dropoff           locationDetails    `json:"dropoff"`
	PickupLocation    map[string]float64 `json:"pickup_location"`
	DropoffLocation   map[string]float64 `json:"dropoff_location"`
}

type api struct {
	db                  *gorm.DB
	disableInternalMTLS bool
	gatewayToken        string
	authOffLocalMode    bool
}

func newRouter(service api) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	router.HandleMethodNotAllowed = true
	router.GET("/healthz", service.health)
	router.POST("/delivery", service.createDelivery)
	router.POST("/delivery/:delivery_id/milestones", service.reportMilestone)
	router.NoRoute(func(context *gin.Context) {
		context.String(http.StatusNotFound, "404 page not found\n")
	})
	router.NoMethod(func(context *gin.Context) {
		writeError(context, http.StatusMethodNotAllowed, "method not allowed")
	})
	return router
}

func (service api) health(context *gin.Context) {
	if err := service.db.WithContext(context.Request.Context()).Exec("SELECT 1").Error; err != nil {
		log.Printf("health check database query failed: %v", err)
		writeError(context, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	context.Status(http.StatusNoContent)
}

func (service api) createDelivery(context *gin.Context) {
	request := context.Request
	if !service.authorizeGateway(request) {
		writeError(context, http.StatusUnauthorized, "gateway authentication is required")
		return
	}

	customerID, err := uuid.Parse(strings.TrimSpace(request.Header.Get("X-User-Id")))
	if err != nil {
		writeError(context, http.StatusUnauthorized, "X-User-Id must be a valid UUID")
		return
	}
	if err := validateRoles(request.Header.Get("X-User-Roles")); err != nil {
		writeError(context, http.StatusForbidden, err.Error())
		return
	}

	var input createDeliveryRequest
	request.Body = http.MaxBytesReader(context.Writer, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(context, http.StatusBadRequest, "request body must be a valid delivery JSON object")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(context, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return
	}
	if err := input.validate(); err != nil {
		writeError(context, http.StatusBadRequest, err.Error())
		return
	}

	now := time.Now().UTC()
	deliveryID := uuid.New()
	eventID := uuid.New()
	eventPayload, err := json.Marshal(deliveryEvent{
		EventType:  "DeliveryRequested",
		EventID:    eventID,
		DeliveryID: deliveryID,
		OccurredAt: now,
		Version:    0,
		CustomerID: customerID,
		Status:     "REQUESTED",
		Pickup:     input.Pickup,
		Dropoff:    input.Dropoff,
		PickupLocation: map[string]float64{
			"latitude":  *input.Pickup.Address.Latitude,
			"longitude": *input.Pickup.Address.Longitude,
		},
		DropoffLocation: map[string]float64{
			"latitude":  *input.Dropoff.Address.Latitude,
			"longitude": *input.Dropoff.Address.Longitude,
		},
	})
	if err != nil {
		log.Printf("delivery event serialization failed: %v", err)
		writeError(context, http.StatusInternalServerError, "unable to create delivery")
		return
	}

	record := toDelivery(deliveryID, customerID, now, input)
	event := outboxEvent{
		EventID:       eventID,
		AggregateType: "delivery",
		AggregateID:   deliveryID,
		EventType:     "DeliveryRequested",
		Payload:       jsonb(eventPayload),
	}
	err = service.db.WithContext(request.Context()).Transaction(func(transaction *gorm.DB) error {
		var existing user
		if err := transaction.Select("user_id").First(&existing, "user_id = ?", customerID).Error; err != nil {
			return err
		}
		if err := transaction.Create(&record).Error; err != nil {
			return err
		}
		return transaction.Create(&event).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(context, http.StatusUnauthorized, "requesting user does not exist")
		return
	}
	if err != nil {
		log.Printf("delivery persistence failed: %v", err)
		writeError(context, http.StatusInternalServerError, "unable to create delivery")
		return
	}

	context.JSON(http.StatusCreated, map[string]string{
		"delivery_id": deliveryID.String(),
		"status":      "REQUESTED",
	})
}

type reportMilestoneRequest struct {
	EventType string `json:"eventType"`
}

type deliveryEventAudit struct {
	EventID    uuid.UUID `gorm:"column:event_id;type:uuid;primaryKey"`
	DeliveryID uuid.UUID `gorm:"column:delivery_id;type:uuid;not null"`
	EventType  string    `gorm:"column:event_type;not null"`
	Payload    jsonb     `gorm:"column:payload;type:jsonb;not null"`
	CreatedAt  time.Time `gorm:"column:created_at;not null"`
}

func (deliveryEventAudit) TableName() string { return "delivery_event_audit" }

func (service api) reportMilestone(context *gin.Context) {
	request := context.Request
	if !service.authorizeGateway(request) {
		writeError(context, http.StatusUnauthorized, "gateway authentication is required")
		return
	}
	partnerID, err := uuid.Parse(strings.TrimSpace(request.Header.Get("X-User-Id")))
	if err != nil {
		writeError(context, http.StatusUnauthorized, "X-User-Id must be a valid UUID")
		return
	}
	if err := validateRequiredRole(request.Header.Get("X-User-Roles"), "delivery_partner"); err != nil {
		writeError(context, http.StatusForbidden, err.Error())
		return
	}
	deliveryID, err := uuid.Parse(strings.TrimSpace(context.Param("delivery_id")))
	if err != nil {
		writeError(context, http.StatusBadRequest, "delivery_id must be a valid UUID")
		return
	}

	request.Body = http.MaxBytesReader(context.Writer, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var input reportMilestoneRequest
	if err := decoder.Decode(&input); err != nil {
		writeError(context, http.StatusBadRequest, "request body must be a valid milestone JSON object")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(context, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return
	}
	if !isPartnerMilestone(input.EventType) {
		writeError(context, http.StatusBadRequest, "eventType is not a supported delivery milestone")
		return
	}

	result, err := reportDeliveryMilestone(request.Context(), service.db, deliveryID, partnerID, input.EventType)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(context, http.StatusNotFound, "delivery not found")
		return
	case errors.Is(err, errMilestoneNotAllowed):
		writeError(context, http.StatusConflict, err.Error())
		return
	case err != nil:
		log.Printf("delivery milestone update failed: %v", err)
		writeError(context, http.StatusInternalServerError, "unable to update delivery milestone")
		return
	}
	context.JSON(http.StatusOK, map[string]string{
		"delivery_id": deliveryID.String(),
		"event_type":  input.EventType,
		"status":      result.Status,
	})
}

func (service api) authorizeGateway(request *http.Request) bool {
	if service.authOffLocalMode {
		return true
	}
	if !service.disableInternalMTLS {
		return request.TLS != nil && len(request.TLS.VerifiedChains) > 0
	}
	const prefix = "Bearer "
	header := request.Header.Get("Authorization")
	if service.gatewayToken == "" || !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return len(provided) == len(service.gatewayToken) &&
		subtle.ConstantTimeCompare([]byte(provided), []byte(service.gatewayToken)) == 1
}

type milestoneResult struct {
	Status string
}

var errMilestoneNotAllowed = errors.New("milestone is not allowed for this delivery")

func isPartnerMilestone(eventType string) bool {
	switch eventType {
	case "PartnerArrivedAtPickup", "ItemPickedUp", "PartnerArrivedAtDropoff", "ItemDelivered", "DeliveryFailed":
		return true
	default:
		return false
	}
}

func validateRequiredRole(header, requiredRole string) error {
	roles := strings.Split(header, ",")
	found := false
	for _, role := range roles {
		switch strings.TrimSpace(role) {
		case "customer", "delivery_partner":
			if strings.TrimSpace(role) == requiredRole {
				found = true
			}
		case "":
			return errors.New("X-User-Roles must include the required role")
		default:
			return errors.New("X-User-Roles contains an unsupported role")
		}
	}
	if !found {
		return fmt.Errorf("%s role is required", requiredRole)
	}
	return nil
}

func reportDeliveryMilestone(
	ctx context.Context,
	database *gorm.DB,
	deliveryID, partnerID uuid.UUID,
	eventType string,
) (milestoneResult, error) {
	var result milestoneResult
	err := database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var record delivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("delivery_id", "customer_user_id", "partner_user_id", "status").
			First(&record, "delivery_id = ?", deliveryID).Error; err != nil {
			return err
		}
		if record.PartnerUserID == nil || *record.PartnerUserID != partnerID {
			return errMilestoneNotAllowed
		}

		var previous []deliveryEventAudit
		if err := transaction.Select("event_type").Where("delivery_id = ?", deliveryID).Find(&previous).Error; err != nil {
			return fmt.Errorf("load delivery milestone history: %w", err)
		}
		seen := make(map[string]bool, len(previous))
		for _, event := range previous {
			seen[event.EventType] = true
		}

		nextStatus, allowed := milestoneTransition(record.Status, eventType, seen)
		if !allowed {
			if seen[eventType] {
				result.Status = record.Status
				return nil
			}
			return errMilestoneNotAllowed
		}

		now := time.Now().UTC()
		eventID := uuid.New()
		payload, err := json.Marshal(map[string]any{
			"event_id":            eventID,
			"eventType":           eventType,
			"deliveryId":          deliveryID,
			"customer_id":         record.CustomerUserID,
			"delivery_partner_id": partnerID,
			"partnerUserId":       partnerID,
			"timestamp":           now,
			"status":              nextStatus,
			"version":             1,
		})
		if err != nil {
			return fmt.Errorf("serialize %s event: %w", eventType, err)
		}
		if nextStatus != record.Status {
			updates := map[string]any{"status": nextStatus}
			switch nextStatus {
			case "PICKED_UP":
				updates["picked_up_at"] = now
			case "DELIVERED":
				updates["delivered_at"] = now
			}
			update := transaction.Model(&delivery{}).
				Where("delivery_id = ? AND partner_user_id = ? AND status = ?", deliveryID, partnerID, record.Status).
				Updates(updates)
			if update.Error != nil {
				return fmt.Errorf("update delivery status: %w", update.Error)
			}
			if update.RowsAffected != 1 {
				return errMilestoneNotAllowed
			}
		}
		if err := transaction.Create(&outboxEvent{
			EventID:       eventID,
			AggregateType: "delivery",
			AggregateID:   deliveryID,
			EventType:     eventType,
			Payload:       jsonb(payload),
		}).Error; err != nil {
			return fmt.Errorf("create %s outbox event: %w", eventType, err)
		}
		if err := transaction.Create(&deliveryEventAudit{
			EventID:    eventID,
			DeliveryID: deliveryID,
			EventType:  eventType,
			Payload:    jsonb(payload),
			CreatedAt:  now,
		}).Error; err != nil {
			return fmt.Errorf("audit %s event: %w", eventType, err)
		}
		result.Status = nextStatus
		return nil
	})
	if err != nil {
		return milestoneResult{}, err
	}
	return result, nil
}

func milestoneTransition(status, eventType string, seen map[string]bool) (string, bool) {
	switch eventType {
	case "PartnerArrivedAtPickup":
		return status, status == "ASSIGNED" && !seen["PartnerArrivedAtPickup"]
	case "ItemPickedUp":
		return "PICKED_UP", status == "ASSIGNED" && seen["PartnerArrivedAtPickup"] && !seen["ItemPickedUp"]
	case "PartnerArrivedAtDropoff":
		return status, status == "PICKED_UP" && seen["ItemPickedUp"] && !seen["PartnerArrivedAtDropoff"]
	case "ItemDelivered":
		return "DELIVERED", status == "PICKED_UP" && seen["PartnerArrivedAtDropoff"] && !seen["ItemDelivered"]
	case "DeliveryFailed":
		return "FAILED", (status == "ASSIGNED" || status == "PICKED_UP") && !seen["DeliveryFailed"]
	default:
		return status, false
	}
}

func validateRoles(header string) error {
	return validateRequiredRole(header, "customer")
}

func toDelivery(deliveryID, customerID uuid.UUID, requestedAt time.Time, input createDeliveryRequest) delivery {
	pickup := input.Pickup
	dropoff := input.Dropoff
	return delivery{
		DeliveryID:          deliveryID,
		CustomerUserID:      customerID,
		Status:              "REQUESTED",
		PickupContactName:   pickup.ContactName,
		PickupContactPhone:  pickup.ContactPhone,
		PickupLine1:         pickup.Address.Line1,
		PickupLine2:         pickup.Address.Line2,
		PickupCity:          pickup.Address.City,
		PickupState:         pickup.Address.State,
		PickupPostalCode:    pickup.Address.PostalCode,
		PickupCountry:       pickup.Address.Country,
		PickupLatitude:      *pickup.Address.Latitude,
		PickupLongitude:     *pickup.Address.Longitude,
		DropoffContactName:  dropoff.ContactName,
		DropoffContactPhone: dropoff.ContactPhone,
		DropoffLine1:        dropoff.Address.Line1,
		DropoffLine2:        dropoff.Address.Line2,
		DropoffCity:         dropoff.Address.City,
		DropoffState:        dropoff.Address.State,
		DropoffPostalCode:   dropoff.Address.PostalCode,
		DropoffCountry:      dropoff.Address.Country,
		DropoffLatitude:     *dropoff.Address.Latitude,
		DropoffLongitude:    *dropoff.Address.Longitude,
		RequestedAt:         requestedAt,
	}
}

func writeError(context *gin.Context, status int, message string) {
	context.JSON(status, map[string]string{"error": message})
}

func newServerTLSConfig(value settings) (*tls.Config, error) {
	serverCertificate, err := tls.LoadX509KeyPair(value.serverCertificateFile, value.serverKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load delivery service TLS certificate and key: %w", err)
	}
	config := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{serverCertificate},
	}
	if !value.internalMTLSEnabled {
		return config, nil
	}
	caPEM, err := os.ReadFile(value.gatewayCAFile)
	if err != nil {
		return nil, fmt.Errorf("read gateway client CA file: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("gateway client CA file contains no valid certificates")
	}
	config.ClientCAs = clientCAs
	config.ClientAuth = tls.RequireAndVerifyClientCert
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("gateway client certificate is required")
		}
		if err := state.PeerCertificates[0].VerifyHostname(value.gatewayDNSName); err != nil {
			return fmt.Errorf("gateway client certificate must identify %q: %w", value.gatewayDNSName, err)
		}
		return nil
	}
	return config, nil
}

func openDatabase(databaseURL string) (*gorm.DB, error) {
	database, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return database, nil
}

func run(ctx context.Context) error {
	value, err := loadSettings()
	if err != nil {
		return err
	}
	database, err := openDatabase(value.databaseURL)
	if err != nil {
		return err
	}
	sqlDatabase, err := database.DB()
	if err != nil {
		return fmt.Errorf("get database connection pool: %w", err)
	}
	defer sqlDatabase.Close()

	var tlsConfig *tls.Config
	if value.internalMTLSEnabled {
		tlsConfig, err = newServerTLSConfig(value)
		if err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr: value.listenAddress,
		Handler: newRouter(api{
			db: database, disableInternalMTLS: !value.internalMTLSEnabled,
			gatewayToken: value.gatewayToken, authOffLocalMode: value.authOffLocalMode,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		TLSConfig:         tlsConfig,
	}
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			log.Printf("HTTP server shutdown failed: %v", err)
		}
	}()
	var serveErr error
	if value.internalMTLSEnabled {
		log.Printf("delivery API listening with gateway mTLS on %s", value.listenAddress)
		serveErr = server.ListenAndServeTLS("", "")
	} else {
		log.Printf("delivery API listening over private Docker HTTP on %s", value.listenAddress)
		serveErr = server.ListenAndServe()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return fmt.Errorf("serve delivery API: %w", serveErr)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
