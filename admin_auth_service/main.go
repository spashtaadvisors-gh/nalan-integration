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
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type settings struct {
	databaseURL        string
	listenAddress      string
	deliveryServiceURL string
	deliveryClientCert string
	deliveryClientKey  string
	deliveryServerCA   string
	sessionTTL         time.Duration
}

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:        os.Getenv("DATABASE_URL"),
		listenAddress:      envOrDefault("LISTEN_ADDR", ":8446"),
		deliveryServiceURL: envOrDefault("DELIVERY_SERVICE_URL", "https://delivery-service:8443"),
		deliveryClientCert: envOrDefault("DELIVERY_CLIENT_CERT_FILE", "/run/secrets/admin-client.crt"),
		deliveryClientKey:  envOrDefault("DELIVERY_CLIENT_KEY_FILE", "/run/secrets/admin-client.key"),
		deliveryServerCA:   envOrDefault("DELIVERY_SERVER_CA_FILE", "/run/secrets/delivery-server-ca.crt"),
		sessionTTL:         12 * time.Hour,
	}
	if strings.TrimSpace(value.databaseURL) == "" {
		return settings{}, errors.New("DATABASE_URL is required")
	}
	if ttl := strings.TrimSpace(os.Getenv("ADMIN_SESSION_TTL")); ttl != "" {
		duration, err := time.ParseDuration(ttl)
		if err != nil || duration <= 0 {
			return settings{}, errors.New("ADMIN_SESSION_TTL must be a positive duration")
		}
		value.sessionTTL = duration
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
	DeliveryID uuid.UUID  `gorm:"column:delivery_id;type:uuid"`
	CodeHash   string     `gorm:"column:code_hash"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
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
	DeliveryID    uuid.UUID  `gorm:"column:delivery_id;type:uuid"`
	Status        string     `gorm:"column:status"`
	PickupLine1   *string    `gorm:"column:pickup_line1"`
	PickupCity    *string    `gorm:"column:pickup_city"`
	PickupState   *string    `gorm:"column:pickup_state"`
	PickupPostal  *string    `gorm:"column:pickup_postal_code"`
	DropoffLine1  *string    `gorm:"column:dropoff_line1"`
	DropoffCity   *string    `gorm:"column:dropoff_city"`
	DropoffState  *string    `gorm:"column:dropoff_state"`
	DropoffPostal *string    `gorm:"column:dropoff_postal_code"`
	RequestedAt   *time.Time `gorm:"column:requested_at"`
	AssignedAt    *time.Time `gorm:"column:assigned_at"`
	PickedUpAt    *time.Time `gorm:"column:picked_up_at"`
	DeliveredAt   *time.Time `gorm:"column:delivered_at"`
}

type deliverySummary struct {
	DeliveryID     uuid.UUID  `json:"deliveryId"`
	Status         string     `json:"status"`
	PickupAddress  string     `json:"pickupAddress"`
	DropoffAddress string     `json:"dropoffAddress"`
	RequestedAt    *time.Time `json:"requestedAt,omitempty"`
	AssignedAt     *time.Time `json:"assignedAt,omitempty"`
	PickedUpAt     *time.Time `json:"pickedUpAt,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
}

type api struct {
	db          *gorm.DB
	client      *http.Client
	deliveryURL string
	sessionTTL  time.Duration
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
	router.POST("/api/admin/auth/verify", service.verifyCode)
	router.GET("/api/admin/deliveries", service.requireSession, service.listDeliveries)
	router.POST("/api/admin/deliveries/:delivery_id/picked-up", service.requireSession, service.markPickedUp)
	router.POST("/api/admin/deliveries/:delivery_id/delivered", service.requireSession, service.markDelivered)
	return router
}

type verifyCodeRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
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
	err := service.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var challenge adminEmailChallenge
		err := tx.Table("admin_email_challenges").
			Select("admin_email_challenges.*").
			Joins("JOIN delivery_partners ON delivery_partners.user_id = admin_email_challenges.user_id").
			Where("LOWER(delivery_partners.email) = ? AND admin_email_challenges.used_at IS NULL AND admin_email_challenges.expires_at > ?",
				email, now).
			Order("admin_email_challenges.created_at DESC").
			Take(&challenge).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("invalid or expired auth code")
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(challenge.CodeHash), []byte(codeHashString)) != 1 {
			return errors.New("invalid or expired auth code")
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
		status := http.StatusUnauthorized
		if !strings.Contains(err.Error(), "invalid or expired") {
			log.Printf("verify admin auth code: %v", err)
			status = http.StatusInternalServerError
		}
		c.JSON(status, gin.H{"error": err.Error()})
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
	c.Next()
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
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
			outbox_events.payload #>> '{pickup,address,line1}' AS pickup_line1,
			outbox_events.payload #>> '{pickup,address,city}' AS pickup_city,
			outbox_events.payload #>> '{pickup,address,state}' AS pickup_state,
			outbox_events.payload #>> '{pickup,address,postalCode}' AS pickup_postal_code,
			deliveries.dropoff_line1, deliveries.dropoff_city, deliveries.dropoff_state,
			deliveries.dropoff_postal_code, deliveries.requested_at, deliveries.assigned_at,
			deliveries.picked_up_at, deliveries.delivered_at`).
		Joins(`LEFT JOIN outbox_events ON outbox_events.aggregate_id = deliveries.delivery_id
			AND outbox_events.aggregate_type = 'delivery'
			AND outbox_events.event_type = 'DeliveryRequested'`).
		Where("deliveries.driver_id = ?", partnerID).
		Where("deliveries.status IN ?", []string{"ASSIGNED", "PICKED_UP"}).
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
			DeliveryID:     record.DeliveryID,
			Status:         record.Status,
			PickupAddress:  formatAddress(record.PickupLine1, record.PickupCity, record.PickupState, record.PickupPostal),
			DropoffAddress: formatAddress(record.DropoffLine1, record.DropoffCity, record.DropoffState, record.DropoffPostal),
			RequestedAt:    record.RequestedAt,
			AssignedAt:     record.AssignedAt,
			PickedUpAt:     record.PickedUpAt,
			DeliveredAt:    record.DeliveredAt,
		})
	}
	c.JSON(http.StatusOK, deliveries)
}

func formatAddress(line1, city, state, postal *string) string {
	parts := make([]string, 0, 4)
	for _, part := range []*string{line1, city, state, postal} {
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
			db: database, client: client, deliveryURL: value.deliveryServiceURL, sessionTTL: value.sessionTTL,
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
