package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"os/signal"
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
	databaseURL        string
	listenAddress      string
	deliveryServiceURL string
	deliveryClientCert string
	deliveryClientKey  string
	deliveryServerCA   string
	appEnvironment     string
	smtpHost           string
	smtpPort           string
	smtpUsername       string
	smtpPassword       string
	smtpFrom           string
	sessionTTL         time.Duration
}

const (
	adminSessionTTL           = 24 * time.Hour
	adminLoginCodeTTL         = 10 * time.Minute
	adminLoginCodeResend      = time.Minute
	adminLoginCodeMaxAttempts = 5
)

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:        os.Getenv("DATABASE_URL"),
		listenAddress:      envOrDefault("LISTEN_ADDR", ":8446"),
		deliveryServiceURL: envOrDefault("DELIVERY_SERVICE_URL", "https://delivery-service:8443"),
		deliveryClientCert: envOrDefault("DELIVERY_CLIENT_CERT_FILE", "/run/secrets/admin-client.crt"),
		deliveryClientKey:  envOrDefault("DELIVERY_CLIENT_KEY_FILE", "/run/secrets/admin-client.key"),
		deliveryServerCA:   envOrDefault("DELIVERY_SERVER_CA_FILE", "/run/secrets/delivery-server-ca.crt"),
		appEnvironment:     envOrDefault("APP_ENV", "development"),
		smtpHost:           strings.TrimSpace(os.Getenv("SMTP_HOST")),
		smtpPort:           envOrDefault("SMTP_PORT", "587"),
		smtpUsername:       os.Getenv("SMTP_USERNAME"),
		smtpPassword:       os.Getenv("SMTP_PASSWORD"),
		smtpFrom:           envOrDefault("SMTP_FROM", "no-reply@routerunner.local"),
		sessionTTL:         adminSessionTTL,
	}
	if strings.TrimSpace(value.databaseURL) == "" {
		return settings{}, errors.New("DATABASE_URL is required")
	}
	return value, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func normalizeDatabaseURL(databaseURL string) string {
	if strings.HasPrefix(databaseURL, "postgresql+asyncpg://") {
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql+asyncpg://")
	}
	if strings.HasPrefix(databaseURL, "postgresql://") {
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql://")
	}
	return databaseURL
}

type adminEmailChallenge struct {
	ID         uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	UserID     uuid.UUID  `gorm:"column:user_id;type:uuid"`
	DeliveryID *uuid.UUID `gorm:"column:delivery_id;type:uuid"`
	CodeHash   string     `gorm:"column:code_hash"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	Attempts   int        `gorm:"column:attempts"`
	UsedAt     *time.Time `gorm:"column:used_at"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
}

func (adminEmailChallenge) TableName() string { return "admin_email_challenges" }

type adminSession struct {
	ID         uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	UserID     uuid.UUID  `gorm:"column:user_id;type:uuid"`
	TokenHash  string     `gorm:"column:token_hash"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	RevokedAt  *time.Time `gorm:"column:revoked_at"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	LastUsedAt time.Time  `gorm:"column:last_used_at"`
}

func (adminSession) TableName() string { return "admin_sessions" }

type adminUser struct {
	UserID uuid.UUID `gorm:"column:user_id;type:uuid"`
	Email  *string   `gorm:"column:email"`
}

type delivery struct {
	DeliveryID  uuid.UUID  `gorm:"column:delivery_id;type:uuid;primaryKey"`
	DriverID    *uuid.UUID `gorm:"column:driver_id;type:uuid"`
	Status      string     `gorm:"column:status"`
	RequestedAt *time.Time `gorm:"column:requested_at"`
	AssignedAt  *time.Time `gorm:"column:assigned_at"`
	PickedUpAt  *time.Time `gorm:"column:picked_up_at"`
	DeliveredAt *time.Time `gorm:"column:delivered_at"`
}

func (delivery) TableName() string { return "deliveries" }

type deliveryListRecord struct {
	DeliveryID     uuid.UUID  `gorm:"column:delivery_id;type:uuid"`
	Status         string     `gorm:"column:status"`
	CustomerName   *string    `gorm:"column:customer_name"`
	PickupLine1    *string    `gorm:"column:pickup_line1"`
	PickupCity     *string    `gorm:"column:pickup_city"`
	PickupState    *string    `gorm:"column:pickup_state"`
	PickupPostal   *string    `gorm:"column:pickup_postal_code"`
	DropoffLine1   *string    `gorm:"column:dropoff_line1"`
	DropoffLine2   *string    `gorm:"column:dropoff_line2"`
	DropoffCity    *string    `gorm:"column:dropoff_city"`
	DropoffState   *string    `gorm:"column:dropoff_state"`
	DropoffPostal  *string    `gorm:"column:dropoff_postal_code"`
	DropoffCountry *string    `gorm:"column:dropoff_country"`
	RequestedAt    *time.Time `gorm:"column:requested_at"`
	AssignedAt     *time.Time `gorm:"column:assigned_at"`
	PickedUpAt     *time.Time `gorm:"column:picked_up_at"`
	DeliveredAt    *time.Time `gorm:"column:delivered_at"`
}

type deliverySummary struct {
	DeliveryID     uuid.UUID  `json:"deliveryId"`
	Status         string     `json:"status"`
	CustomerName   string     `json:"customerName"`
	PickupAddress  string     `json:"pickupAddress"`
	DropoffAddress string     `json:"dropoffAddress"`
	OrderDate      *time.Time `json:"orderDate,omitempty"`
	RequestedAt    *time.Time `json:"requestedAt,omitempty"`
	AssignedAt     *time.Time `json:"assignedAt,omitempty"`
	PickedUpAt     *time.Time `json:"pickedUpAt,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
}

type partnerProfile struct {
	Name string `json:"name"`
}

type api struct {
	db             *gorm.DB
	client         *http.Client
	deliveryURL    string
	sessionTTL     time.Duration
	appEnvironment string
	smtpHost       string
	smtpPort       string
	smtpUsername   string
	smtpPassword   string
	smtpFrom       string
}

func newRouter(service api) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/", func(c *gin.Context) { c.Redirect(http.StatusFound, "/admin") })
	router.GET("/admin", serveAdminPage)
	router.GET("/healthz", func(c *gin.Context) {
		if err := service.db.WithContext(c.Request.Context()).Exec("SELECT 1").Error; err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.Status(http.StatusNoContent)
	})
	router.POST("/api/admin/auth/request-code", service.requestCode)
	router.POST("/api/admin/auth/verify", service.verifyCode)
	router.POST("/api/admin/auth/logout", service.requireSession, service.logout)
	router.GET("/api/admin/profile", service.requireSession, service.getProfile)
	router.GET("/api/admin/deliveries", service.requireSession, service.listDeliveries)
	router.POST("/api/admin/deliveries/:delivery_id/picked-up", service.requireSession, service.markPickedUp)
	router.POST("/api/admin/deliveries/:delivery_id/delivered", service.requireSession, service.markDelivered)
	return router
}

type verifyCodeRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

type requestCodeInput struct {
	Email string `json:"email"`
}

func (service api) requestCode(c *gin.Context) {
	var input requestCodeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a valid email address is required"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(parsedEmail.Address, email) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a valid email address is required"})
		return
	}
	if service.smtpHost == "" && !isDevelopmentEnvironment(service.appEnvironment) {
		log.Printf("request admin sign-in code: SMTP_HOST is not configured")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "email delivery is unavailable"})
		return
	}

	var partner adminUser
	err = service.db.WithContext(c.Request.Context()).
		Table("delivery_partners").
		Select("user_id").
		Where("LOWER(email) = ?", email).
		Take(&partner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusAccepted, loginCodeRequestResponse())
		return
	}
	if err != nil {
		log.Printf("look up admin sign-in email: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to request sign-in code"})
		return
	}

	now := time.Now().UTC()
	var recentCount int64
	err = service.db.WithContext(c.Request.Context()).
		Model(&adminEmailChallenge{}).
		Where("user_id = ? AND delivery_id IS NULL AND used_at IS NULL AND created_at > ?",
			partner.UserID, now.Add(-adminLoginCodeResend)).
		Count(&recentCount).Error
	if err != nil {
		log.Printf("check admin sign-in code rate limit: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to request sign-in code"})
		return
	}
	if recentCount > 0 {
		c.JSON(http.StatusAccepted, loginCodeRequestResponse())
		return
	}

	codeValue, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		log.Printf("generate admin sign-in code: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to request sign-in code"})
		return
	}
	code := fmt.Sprintf("%06d", codeValue.Int64())
	codeHash := sha256.Sum256([]byte(code))
	challenge := adminEmailChallenge{
		ID: uuid.New(), UserID: partner.UserID,
		CodeHash:  hex.EncodeToString(codeHash[:]),
		ExpiresAt: now.Add(adminLoginCodeTTL), CreatedAt: now,
	}
	if err := service.db.WithContext(c.Request.Context()).Create(&challenge).Error; err != nil {
		log.Printf("store admin sign-in code: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to request sign-in code"})
		return
	}
	if isDevelopmentEnvironment(service.appEnvironment) {
		log.Printf("development mode; not sending sign-in email; code for partner %s is %s",
			partner.UserID, code)
	} else {
		if err := service.sendLoginCode(email, code); err != nil {
			log.Printf("send admin sign-in code: %v", err)
			if updateErr := service.db.WithContext(c.Request.Context()).
				Model(&adminEmailChallenge{}).
				Where("id = ?", challenge.ID).
				Update("used_at", time.Now().UTC()).Error; updateErr != nil {
				log.Printf("invalidate unsent admin sign-in code: %v", updateErr)
			}
			c.JSON(http.StatusBadGateway, gin.H{"error": "unable to send sign-in code"})
			return
		}
	}
	c.JSON(http.StatusAccepted, loginCodeRequestResponse())
}

func isDevelopmentEnvironment(environment string) bool {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "dev", "development":
		return true
	default:
		return false
	}
}

func loginCodeRequestResponse() gin.H {
	return gin.H{"message": "If this email belongs to a delivery partner, a sign-in code has been sent."}
}

func (service api) sendLoginCode(email, code string) error {
	address := service.smtpHost + ":" + service.smtpPort
	var auth smtp.Auth
	if service.smtpUsername != "" {
		auth = smtp.PlainAuth("", service.smtpUsername, service.smtpPassword, service.smtpHost)
	}
	message := fmt.Sprintf(
		"To: %s\r\n"+
			"From: %s\r\n"+
			"Subject: RouteRunner sign-in code\r\n"+
			"MIME-Version: 1.0\r\n"+
			"Content-Type: text/plain; charset=UTF-8\r\n\r\n"+
			"Your RouteRunner sign-in code is %s.\r\n"+
			"This code expires in 10 minutes. If you did not request it, you can ignore this email.\r\n",
		email, service.smtpFrom, code)
	if err := smtp.SendMail(address, auth, service.smtpFrom, []string{email}, []byte(message)); err != nil {
		return fmt.Errorf("send SMTP message: %w", err)
	}
	return nil
}

func (service api) verifyCode(c *gin.Context) {
	var input verifyCodeRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and code are required"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	code := strings.TrimSpace(input.Code)
	if email == "" || len(code) != 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a valid email and six-digit code are required"})
		return
	}
	for _, char := range code {
		if char < '0' || char > '9' {
			c.JSON(http.StatusBadRequest, gin.H{"error": "a valid email and six-digit code are required"})
			return
		}
	}

	codeHash := sha256.Sum256([]byte(code))
	codeHashString := hex.EncodeToString(codeHash[:])
	now := time.Now().UTC()
	var sessionToken string
	var authErr error
	err := service.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var challenge adminEmailChallenge
		err := tx.Table("admin_email_challenges").
			Select("admin_email_challenges.*").
			Joins("JOIN delivery_partners ON delivery_partners.user_id = admin_email_challenges.user_id").
			Where(`LOWER(delivery_partners.email) = ?
				AND admin_email_challenges.delivery_id IS NULL
				AND admin_email_challenges.used_at IS NULL
				AND admin_email_challenges.expires_at > ?`,
				email, now).
			Order("admin_email_challenges.created_at DESC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Take(&challenge).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			authErr = errors.New("invalid or expired auth code")
			return nil
		}
		if err != nil {
			return err
		}
		if challenge.Attempts >= adminLoginCodeMaxAttempts {
			authErr = errors.New("invalid or expired auth code")
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(challenge.CodeHash), []byte(codeHashString)) != 1 {
			updates := map[string]any{"attempts": challenge.Attempts + 1}
			if challenge.Attempts+1 >= adminLoginCodeMaxAttempts {
				updates["used_at"] = now
			}
			update := tx.Model(&adminEmailChallenge{}).
				Where("id = ? AND used_at IS NULL", challenge.ID).
				Updates(updates)
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				authErr = errors.New("invalid or expired auth code")
				return nil
			}
			authErr = errors.New("invalid or expired auth code")
			return nil
		}
		update := tx.Model(&adminEmailChallenge{}).
			Where("id = ? AND used_at IS NULL", challenge.ID).
			Update("used_at", now)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errors.New("invalid or expired auth code")
		}

		tokenBytes := make([]byte, 32)
		if _, err := rand.Read(tokenBytes); err != nil {
			return fmt.Errorf("generate session token: %w", err)
		}
		sessionToken = hex.EncodeToString(tokenBytes)
		tokenHash := sha256.Sum256(tokenBytes)
		session := adminSession{
			ID: uuid.New(), UserID: challenge.UserID, TokenHash: hex.EncodeToString(tokenHash[:]),
			ExpiresAt: now.Add(service.sessionTTL), CreatedAt: now, LastUsedAt: now,
		}
		if err := tx.Create(&session).Error; err != nil {
			return fmt.Errorf("create admin session: %w", err)
		}
		return nil
	})
	if err != nil {
		log.Printf("verify admin auth code: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to verify sign-in code"})
		return
	}
	if authErr != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": authErr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": sessionToken, "expiresInSeconds": int(service.sessionTTL.Seconds())})
}

func (service api) requireSession(c *gin.Context) {
	token := bearerToken(c.GetHeader("Authorization"))
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		c.Abort()
		return
	}
	tokenBytes, err := hex.DecodeString(token)
	if err != nil || len(tokenBytes) != 32 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		c.Abort()
		return
	}
	tokenHash := sha256.Sum256(tokenBytes)
	var session adminSession
	now := time.Now().UTC()
	err = service.db.WithContext(c.Request.Context()).
		Where("token_hash = ? AND expires_at > ? AND revoked_at IS NULL", hex.EncodeToString(tokenHash[:]), now).
		Take(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired session"})
		c.Abort()
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to validate session"})
		c.Abort()
		return
	}
	_ = service.db.WithContext(c.Request.Context()).Model(&adminSession{}).
		Where("id = ?", session.ID).Update("last_used_at", now)
	c.Set("partnerUserID", session.UserID.String())
	c.Set("adminSessionID", session.ID.String())
	c.Next()
}

func (service api) logout(c *gin.Context) {
	sessionID, err := uuid.Parse(c.GetString("adminSessionID"))
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid partner session"})
		return
	}
	result := service.db.WithContext(c.Request.Context()).
		Model(&adminSession{}).
		Where("id = ? AND revoked_at IS NULL", sessionID).
		Update("revoked_at", time.Now().UTC())
	if result.Error != nil {
		log.Printf("revoke admin session: %v", result.Error)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to end session"})
		return
	}
	c.Status(http.StatusNoContent)
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func (service api) getProfile(c *gin.Context) {
	partnerID, err := uuid.Parse(c.GetString("partnerUserID"))
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid partner session"})
		return
	}
	var profile partnerProfile
	err = service.db.WithContext(c.Request.Context()).
		Table("delivery_partners").
		Select(`COALESCE(
			NULLIF(BTRIM(full_name), ''),
			NULLIF(BTRIM(CONCAT_WS(' ', first_name, last_name)), ''),
			NULLIF(BTRIM(email), ''),
			'Delivery Partner'
		) AS name`).
		Where("user_id = ?", partnerID).
		Take(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "partner profile not found"})
		return
	}
	if err != nil {
		log.Printf("load admin partner profile: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to load partner profile"})
		return
	}
	c.JSON(http.StatusOK, profile)
}

func (service api) listDeliveries(c *gin.Context) {
	partnerID, err := uuid.Parse(c.GetString("partnerUserID"))
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid partner session"})
		return
	}
	var records []deliveryListRecord
	err = service.db.WithContext(c.Request.Context()).
		Table("deliveries").
		Select(`deliveries.delivery_id, deliveries.status,
			outbox_events.payload #>> '{dropoff,contactName}' AS customer_name,
			outbox_events.payload #>> '{pickup,address,line1}' AS pickup_line1,
			outbox_events.payload #>> '{pickup,address,city}' AS pickup_city,
			outbox_events.payload #>> '{pickup,address,state}' AS pickup_state,
			outbox_events.payload #>> '{pickup,address,postalCode}' AS pickup_postal_code,
			deliveries.dropoff_line1, deliveries.dropoff_line2, deliveries.dropoff_city,
			deliveries.dropoff_state, deliveries.dropoff_postal_code, deliveries.dropoff_country,
			deliveries.requested_at, deliveries.assigned_at,
			deliveries.picked_up_at, deliveries.delivered_at`).
		Joins(`LEFT JOIN outbox_events ON outbox_events.aggregate_id = deliveries.delivery_id
			AND outbox_events.aggregate_type = 'delivery'
			AND outbox_events.event_type = 'DeliveryRequested'`).
		Where("deliveries.driver_id = ?", partnerID).
		Where("deliveries.status IN ?", []string{"ASSIGNED", "PICKED_UP", "DELIVERED"}).
		Order("CASE WHEN deliveries.status = 'DELIVERED' THEN deliveries.delivered_at END DESC").
		Order("deliveries.assigned_at DESC").
		Order("deliveries.requested_at DESC").
		Find(&records).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to load deliveries"})
		return
	}
	deliveries := make([]deliverySummary, 0, len(records))
	for _, record := range records {
		deliveries = append(deliveries, deliverySummary{
			DeliveryID:    record.DeliveryID,
			Status:        record.Status,
			CustomerName:  stringValue(record.CustomerName),
			PickupAddress: formatAddress(record.PickupLine1, record.PickupCity, record.PickupState, record.PickupPostal),
			DropoffAddress: formatAddress(record.DropoffLine1, record.DropoffLine2, record.DropoffCity,
				record.DropoffState, record.DropoffPostal, record.DropoffCountry),
			OrderDate:   record.RequestedAt,
			RequestedAt: record.RequestedAt,
			AssignedAt:  record.AssignedAt,
			PickedUpAt:  record.PickedUpAt,
			DeliveredAt: record.DeliveredAt,
		})
	}
	c.JSON(http.StatusOK, deliveries)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func formatAddress(addressParts ...*string) string {
	parts := make([]string, 0, len(addressParts))
	for _, part := range addressParts {
		if part != nil && strings.TrimSpace(*part) != "" {
			parts = append(parts, strings.TrimSpace(*part))
		}
	}
	return strings.Join(parts, ", ")
}

func (service api) markPickedUp(c *gin.Context) {
	service.updateMilestone(c, "ItemPickedUp")
}

func (service api) markDelivered(c *gin.Context) {
	service.updateMilestone(c, "ItemDelivered")
}

func (service api) updateMilestone(c *gin.Context, eventType string) {
	deliveryID, err := uuid.Parse(strings.TrimSpace(c.Param("delivery_id")))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "delivery_id must be a UUID"})
		return
	}
	partnerID, err := uuid.Parse(c.GetString("partnerUserID"))
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid partner session"})
		return
	}
	var record delivery
	err = service.db.WithContext(c.Request.Context()).
		Where("delivery_id = ? AND driver_id = ?", deliveryID, partnerID).
		Take(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "delivery not assigned to this driver"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to validate delivery"})
		return
	}
	if eventType == "ItemPickedUp" && record.Status != "ASSIGNED" {
		c.JSON(http.StatusConflict, gin.H{"error": "delivery is not in ASSIGNED state"})
		return
	}
	if eventType == "ItemDelivered" && record.Status != "PICKED_UP" {
		c.JSON(http.StatusConflict, gin.H{"error": "delivery must be picked up before delivery"})
		return
	}

	payload, _ := json.Marshal(map[string]string{"eventType": eventType})
	request, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost,
		strings.TrimRight(service.deliveryURL, "/")+"/delivery/"+deliveryID.String()+"/milestones",
		strings.NewReader(string(payload)))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to create milestone request"})
		return
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-User-Id", partnerID.String())
	request.Header.Set("X-User-Roles", "delivery_partner")
	response, err := service.client.Do(request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "delivery service unavailable"})
		return
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		c.JSON(http.StatusBadGateway, gin.H{"error": "delivery milestone update failed", "details": string(body)})
		return
	}
	c.Status(http.StatusNoContent)
}

func loadDeliveryHTTPClient(value settings) (*http.Client, error) {
	certificate, err := tls.LoadX509KeyPair(value.deliveryClientCert, value.deliveryClientKey)
	if err != nil {
		return nil, fmt.Errorf("load delivery mTLS client certificate: %w", err)
	}
	caPEM, err := os.ReadFile(value.deliveryServerCA)
	if err != nil {
		return nil, fmt.Errorf("read delivery server CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("delivery server CA contains no valid certificates")
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{certificate},
			RootCAs:      roots,
		},
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Second}, nil
}

func run(ctx context.Context) error {
	value, err := loadSettings()
	if err != nil {
		return err
	}
	database, err := gorm.Open(postgres.Open(normalizeDatabaseURL(value.databaseURL)), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	sqlDatabase, err := database.DB()
	if err != nil {
		return err
	}
	defer sqlDatabase.Close()
	client, err := loadDeliveryHTTPClient(value)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: value.listenAddress, Handler: newRouter(api{
			db: database, client: client, deliveryURL: value.deliveryServiceURL,
			sessionTTL: value.sessionTTL, appEnvironment: value.appEnvironment,
			smtpHost: value.smtpHost, smtpPort: value.smtpPort,
			smtpUsername: value.smtpUsername, smtpPassword: value.smtpPassword, smtpFrom: value.smtpFrom,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("admin auth service listening on %s", value.listenAddress)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("admin auth service stopped: %v", err)
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
