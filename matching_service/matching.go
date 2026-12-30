package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	matchingNoPartnerRetryDelay = 3 * time.Minute
	matchingRetryFailureDelay   = 30 * time.Second
	retryWorkerInterval         = time.Second
	eventGridMaxBodyBytes       = 1 << 20
	eventGridValidationEvent    = "Microsoft.EventGrid.SubscriptionValidationEvent"
)

type matchingService struct {
	db       *gorm.DB
	config   settings
	notifier assignmentNotifier
}

type assignmentNotifier interface {
	NotifyAssigned(context.Context, uuid.UUID) error
}

type assignmentOutcome uint8

const (
	assignmentPending assignmentOutcome = iota
	assignmentComplete
	assignmentTerminal
)

type deliveryRequestedEvent struct {
	EventType       string `json:"eventType"`
	EventTypeSnake  string `json:"event_type"`
	DeliveryID      string `json:"deliveryId"`
	DeliveryIDSnake string `json:"delivery_id"`
	Pickup          struct {
		Address struct {
			State *string `json:"state"`
		} `json:"address"`
	} `json:"pickup"`
}

func (event deliveryRequestedEvent) eventType() string {
	if event.EventType != "" {
		return event.EventType
	}
	return event.EventTypeSnake
}

func (event deliveryRequestedEvent) deliveryID() string {
	if event.DeliveryID != "" {
		return event.DeliveryID
	}
	return event.DeliveryIDSnake
}

func (event deliveryRequestedEvent) pickupState() string {
	if event.Pickup.Address.State == nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(*event.Pickup.Address.State))
}

type delivery struct {
	DeliveryID          uuid.UUID  `gorm:"column:delivery_id;type:uuid;primaryKey"`
	FreshmartCustomerID *uuid.UUID `gorm:"column:freshmart_customer_id;type:uuid"`
	DriverID            *uuid.UUID `gorm:"column:driver_id;type:uuid"`
	Status              string     `gorm:"column:status"`
}

func (delivery) TableName() string { return "deliveries" }

type statePartnerAssignment struct {
	StateCode     string    `gorm:"column:state_code"`
	PartnerUserID uuid.UUID `gorm:"column:partner_user_id;type:uuid"`
}

func (statePartnerAssignment) TableName() string { return "delivery_state_partners" }

type outboxEvent struct {
	EventID       uuid.UUID `gorm:"column:event_id;type:uuid;primaryKey"`
	AggregateType string    `gorm:"column:aggregate_type"`
	AggregateID   uuid.UUID `gorm:"column:aggregate_id;type:uuid"`
	EventType     string    `gorm:"column:event_type"`
	Payload       jsonb     `gorm:"column:payload;type:jsonb"`
	CreatedAt     time.Time `gorm:"column:created_at"`
}

func (outboxEvent) TableName() string { return "outbox_events" }

type deliveryEventAudit struct {
	EventID    uuid.UUID `gorm:"column:event_id;type:uuid;primaryKey"`
	DeliveryID uuid.UUID `gorm:"column:delivery_id;type:uuid"`
	EventType  string    `gorm:"column:event_type"`
	Payload    jsonb     `gorm:"column:payload;type:jsonb"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (deliveryEventAudit) TableName() string { return "delivery_event_audit" }

type jsonb []byte

func (value jsonb) Value() (driver.Value, error) {
	if len(value) == 0 {
		return nil, nil
	}
	return string(value), nil
}

type matchingRetryState struct {
	DeliveryID uuid.UUID `gorm:"column:delivery_id;type:uuid;primaryKey"`
	EventID    string    `gorm:"column:event_id"`
	Payload    []byte    `gorm:"column:payload;type:jsonb"`
	RetryAt    time.Time `gorm:"column:retry_at"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (matchingRetryState) TableName() string { return "matching_event_retries" }

type eventGridDelivery struct {
	ID        string          `json:"id"`
	EventType string          `json:"eventType"`
	Data      json.RawMessage `json:"data"`
}

type eventGridValidationData struct {
	ValidationCode string `json:"validationCode"`
}

func (service matchingService) handleEventGrid(writer http.ResponseWriter, request *http.Request) {
	expectedToken := []byte(service.config.eventGridWebhookToken)
	providedToken := []byte(request.URL.Query().Get("webhook-token"))
	if len(expectedToken) == 0 || len(providedToken) != len(expectedToken) ||
		subtle.ConstantTimeCompare(providedToken, expectedToken) != 1 {
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
		return
	}

	request.Body = http.MaxBytesReader(writer, request.Body, eventGridMaxBodyBytes)
	var events []eventGridDelivery
	decoder := json.NewDecoder(request.Body)
	if err := decoder.Decode(&events); err != nil {
		http.Error(writer, "invalid Event Grid event batch", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(writer, "invalid Event Grid event batch", http.StatusBadRequest)
		return
	}
	if len(events) == 0 {
		http.Error(writer, "Event Grid event batch must not be empty", http.StatusBadRequest)
		return
	}
	for _, event := range events {
		if event.EventType == eventGridValidationEvent {
			if len(events) != 1 {
				http.Error(writer, "subscription validation must be sent alone", http.StatusBadRequest)
				return
			}
			var data eventGridValidationData
			if err := json.Unmarshal(event.Data, &data); err != nil || data.ValidationCode == "" {
				http.Error(writer, "invalid Event Grid validation event", http.StatusBadRequest)
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(writer).Encode(map[string]string{"validationResponse": data.ValidationCode})
			return
		}
		if event.ID == "" || event.EventType == "" || len(event.Data) == 0 {
			http.Error(writer, "invalid Event Grid event", http.StatusBadRequest)
			return
		}
		if err := service.processEvent(request.Context(), event); err != nil {
			log.Printf("process Event Grid event %s (%s): %v", event.ID, event.EventType, err)
			http.Error(writer, "event processing failed", http.StatusInternalServerError)
			return
		}
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (service matchingService) processEvent(ctx context.Context, event eventGridDelivery) error {
	switch event.EventType {
	case "DeliveryRequested":
		var data deliveryRequestedEvent
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return fmt.Errorf("decode DeliveryRequested data: %w", err)
		}
		deliveryID, err := uuid.Parse(strings.TrimSpace(data.deliveryID()))
		if err != nil {
			return fmt.Errorf("invalid delivery ID: %w", err)
		}
		outcome, err := service.assignDelivery(ctx, data)
		if err != nil {
			return err
		}
		if outcome == assignmentComplete {
			log.Printf("delivery request %s resolved for pickup state %q", deliveryID, data.pickupState())
			if service.notifier != nil {
				if err := service.notifier.NotifyAssigned(ctx, deliveryID); err != nil {
					return fmt.Errorf("send assignment email for delivery %s: %w", deliveryID, err)
				}
			}
			return service.deleteRetryState(ctx, deliveryID)
		}
		if outcome == assignmentTerminal {
			return service.deleteRetryState(ctx, deliveryID)
		}
		if err := service.writeRetryState(ctx, matchingRetryState{
			DeliveryID: deliveryID,
			EventID:    event.ID,
			Payload:    event.Data,
			RetryAt:    time.Now().UTC().Add(matchingNoPartnerRetryDelay),
			CreatedAt:  time.Now().UTC(),
		}); err != nil {
			return fmt.Errorf("schedule state assignment retry for delivery %s: %w", deliveryID, err)
		}
		log.Printf("no partner mapped for pickup state %q; retrying delivery %s in %s",
			data.pickupState(), deliveryID, matchingNoPartnerRetryDelay)
	case "DeliveryAssigned", "DeliveryCancelled", "DeliveryFailed":
		var data deliveryRequestedEvent
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return fmt.Errorf("decode %s data: %w", event.EventType, err)
		}
		deliveryID, err := uuid.Parse(strings.TrimSpace(data.deliveryID()))
		if err != nil {
			return fmt.Errorf("invalid delivery ID in %s event: %w", event.EventType, err)
		}
		if err := service.deleteRetryState(ctx, deliveryID); err != nil {
			return fmt.Errorf("clear matching retry for delivery %s: %w", deliveryID, err)
		}
	}
	return nil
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

type assignmentContact struct {
	UserID uuid.UUID `gorm:"column:user_id"`
	Email  *string   `gorm:"column:email"`
}

type smtpAssignmentNotifier struct {
	db     *gorm.DB
	config settings
}

func newAssignmentNotifier(db *gorm.DB, config settings) assignmentNotifier {
	return smtpAssignmentNotifier{db: db, config: config}
}

func isDevelopmentEnvironment(environment string) bool {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "dev", "development":
		return true
	default:
		return false
	}
}

func (notifier smtpAssignmentNotifier) NotifyAssigned(ctx context.Context, deliveryID uuid.UUID) error {
	if notifier.db == nil {
		return nil
	}
	var contact assignmentContact
	err := notifier.db.WithContext(ctx).
		Table("deliveries").
		Select("deliveries.driver_id AS user_id, delivery_partners.email").
		Joins("JOIN delivery_partners ON delivery_partners.user_id = deliveries.driver_id").
		Where("deliveries.delivery_id = ? AND deliveries.status = ?", deliveryID, "ASSIGNED").
		Take(&contact).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("assigned partner email not found")
	}
	if err != nil {
		return fmt.Errorf("load assigned partner email: %w", err)
	}
	if contact.Email == nil || strings.TrimSpace(*contact.Email) == "" {
		return errors.New("assigned partner has no email address")
	}

	codeBytes := make([]byte, 4)
	if _, err := rand.Read(codeBytes); err != nil {
		return fmt.Errorf("generate assignment auth code: %w", err)
	}
	codeNumber := int(codeBytes[0])<<24 | int(codeBytes[1])<<16 | int(codeBytes[2])<<8 | int(codeBytes[3])
	code := fmt.Sprintf("%06d", codeNumber%1000000)
	codeHash := sha256.Sum256([]byte(code))
	now := time.Now().UTC()
	challenge := adminEmailChallenge{
		ID: uuid.New(), UserID: contact.UserID, DeliveryID: deliveryID,
		CodeHash: hex.EncodeToString(codeHash[:]), ExpiresAt: now.Add(15 * time.Minute),
		CreatedAt: now,
	}
	if err := notifier.db.WithContext(ctx).Create(&challenge).Error; err != nil {
		return fmt.Errorf("store assignment auth challenge: %w", err)
	}

	if isDevelopmentEnvironment(notifier.config.appEnvironment) {
		log.Printf("development mode; not sending assignment email; code for delivery %s is %s",
			deliveryID, code)
		return nil
	}

	link := strings.TrimRight(notifier.config.adminURL, "/") + "?email=" +
		url.QueryEscape(*contact.Email)
	body := fmt.Sprintf(
		"Subject: RouteRunner delivery assigned\r\n"+
			"MIME-Version: 1.0\r\n"+
			"Content-Type: text/plain; charset=UTF-8\r\n\r\n"+
			"A delivery has been assigned to you.\r\n\r\n"+
			"Auth code: %s\r\n"+
			"Admin link: %s\r\n\r\n"+
			"This code expires in 15 minutes.\r\n",
		code, link)

	if strings.TrimSpace(notifier.config.smtpHost) == "" {
		if strings.EqualFold(notifier.config.appEnvironment, "production") {
			return errors.New("SMTP_HOST is required when APP_ENV=production")
		}
		log.Printf("SMTP not configured; assignment code for %s is %s (email=%s)", deliveryID, code, *contact.Email)
		return nil
	}
	address := notifier.config.smtpHost + ":" + notifier.config.smtpPort
	var auth smtp.Auth
	if notifier.config.smtpUsername != "" {
		auth = smtp.PlainAuth("", notifier.config.smtpUsername, notifier.config.smtpPassword, notifier.config.smtpHost)
	}
	if err := smtp.SendMail(address, auth, notifier.config.smtpFrom, []string{*contact.Email}, []byte(body)); err != nil {
		return fmt.Errorf("send assignment email: %w", err)
	}
	log.Printf("sent assignment email to partner %s for delivery %s", contact.UserID, deliveryID)
	return nil
}

func (service matchingService) runRetryWorker(ctx context.Context) error {
	ticker := time.NewTicker(retryWorkerInterval)
	defer ticker.Stop()
	for {
		if err := service.processDueRetries(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("process matching retries: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (service matchingService) processDueRetries(ctx context.Context) error {
	var assignedStates []matchingRetryState
	err := service.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var states []matchingRetryState
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("retry_at <= ?", time.Now().UTC()).
			Order("retry_at ASC").
			Limit(100).
			Find(&states).Error; err != nil {
			return fmt.Errorf("load due matching retries: %w", err)
		}
		for _, state := range states {
			var event deliveryRequestedEvent
			if err := json.Unmarshal(state.Payload, &event); err != nil {
				return fmt.Errorf("decode retry event for delivery %s: %w", state.DeliveryID, err)
			}
			outcome, assignErr := service.assignDeliveryOn(ctx, transaction, event)
			if assignErr != nil {
				if err := transaction.Model(&matchingRetryState{}).
					Where("delivery_id = ?", state.DeliveryID).
					Update("retry_at", time.Now().UTC().Add(matchingRetryFailureDelay)).Error; err != nil {
					return fmt.Errorf("reschedule retry for delivery %s after matching error %v: %w",
						state.DeliveryID, assignErr, err)
				}
				log.Printf("state assignment retry failed for delivery %s; retrying after %s: %v",
					state.DeliveryID, matchingRetryFailureDelay, assignErr)
				continue
			}
			if outcome == assignmentComplete {
				if err := transaction.Delete(&matchingRetryState{}, "delivery_id = ?", state.DeliveryID).Error; err != nil {
					return fmt.Errorf("delete retry for delivery %s: %w", state.DeliveryID, err)
				}
				assignedStates = append(assignedStates, state)
				continue
			}
			if outcome == assignmentTerminal {
				if err := transaction.Delete(&matchingRetryState{}, "delivery_id = ?", state.DeliveryID).Error; err != nil {
					return fmt.Errorf("delete terminal retry for delivery %s: %w", state.DeliveryID, err)
				}
				continue
			}
			if err := transaction.Model(&matchingRetryState{}).
				Where("delivery_id = ?", state.DeliveryID).
				Update("retry_at", time.Now().UTC().Add(matchingNoPartnerRetryDelay)).Error; err != nil {
				return fmt.Errorf("schedule next retry for delivery %s: %w", state.DeliveryID, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, state := range assignedStates {
		if service.notifier != nil {
			if err := service.notifier.NotifyAssigned(ctx, state.DeliveryID); err != nil {
				state.RetryAt = time.Now().UTC().Add(matchingRetryFailureDelay)
				if scheduleErr := service.writeRetryState(ctx, state); scheduleErr != nil {
					return fmt.Errorf("notify assignment for delivery %s: %v (schedule notification retry: %w)",
						state.DeliveryID, err, scheduleErr)
				}
				log.Printf("assignment notification failed for delivery %s; retrying after %s: %v",
					state.DeliveryID, matchingRetryFailureDelay, err)
			}
		}
	}
	return nil
}

func (service matchingService) writeRetryState(ctx context.Context, state matchingRetryState) error {
	return service.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "delivery_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"event_id", "payload", "retry_at",
		}),
	}).Create(&state).Error
}

func (service matchingService) deleteRetryState(ctx context.Context, deliveryID uuid.UUID) error {
	return service.db.WithContext(ctx).Delete(&matchingRetryState{}, "delivery_id = ?", deliveryID).Error
}

func (service matchingService) assignDelivery(
	ctx context.Context,
	event deliveryRequestedEvent,
) (assignmentOutcome, error) {
	return service.assignDeliveryOn(ctx, service.db, event)
}

func (service matchingService) assignDeliveryOn(
	ctx context.Context,
	database *gorm.DB,
	event deliveryRequestedEvent,
) (assignmentOutcome, error) {
	deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
	if err != nil {
		return assignmentPending, fmt.Errorf("invalid delivery ID: %w", err)
	}
	state := event.pickupState()
	if state == "" {
		return assignmentPending, nil
	}

	outcome := assignmentPending
	err = database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var requested delivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("delivery_id", "freshmart_customer_id", "driver_id", "status").
			First(&requested, "delivery_id = ?", deliveryID).Error; err != nil {
			return fmt.Errorf("lock delivery: %w", err)
		}
		if requested.DriverID != nil || requested.Status == "ASSIGNED" {
			outcome = assignmentComplete
			return nil
		}
		if requested.Status != "REQUESTED" && requested.Status != "MATCHING" {
			outcome = assignmentTerminal
			return nil
		}

		var mapping statePartnerAssignment
		err := transaction.Table("delivery_state_partners").
			Select("delivery_state_partners.state_code", "delivery_state_partners.partner_user_id").
			Where("UPPER(BTRIM(delivery_state_partners.state_code)) = ?", state).
			First(&mapping).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find partner for state %q: %w", state, err)
		}

		now := time.Now().UTC()
		update := transaction.Model(&delivery{}).
			Where("delivery_id = ? AND driver_id IS NULL AND status IN ?",
				deliveryID, []string{"REQUESTED", "MATCHING"}).
			Updates(map[string]any{
				"driver_id":   mapping.PartnerUserID,
				"status":      "ASSIGNED",
				"assigned_at": now,
			})
		if update.Error != nil {
			return fmt.Errorf("assign delivery to partner %s: %w", mapping.PartnerUserID, update.Error)
		}
		if update.RowsAffected != 1 {
			return nil
		}
		if err := createAssignmentEvent(transaction, deliveryID, requested.FreshmartCustomerID, mapping.PartnerUserID, state, now); err != nil {
			return err
		}
		outcome = assignmentComplete
		return nil
	})
	if err != nil {
		return assignmentPending, err
	}
	return outcome, nil
}

func createAssignmentEvent(
	transaction *gorm.DB,
	deliveryID uuid.UUID, customerID *uuid.UUID, partnerID uuid.UUID,
	state string,
	occurredAt time.Time,
) error {
	eventID := uuid.New()
	payload, err := json.Marshal(map[string]any{
		"event_id":            eventID,
		"eventType":           "DeliveryAssigned",
		"deliveryId":          deliveryID,
		"customer_id":         customerID,
		"delivery_partner_id": partnerID,
		"partnerUserId":       partnerID,
		"pickup_state":        state,
		"timestamp":           occurredAt,
		"status":              "ASSIGNED",
		"version":             1,
	})
	if err != nil {
		return fmt.Errorf("serialize delivery assignment event: %w", err)
	}
	if err := transaction.Create(&outboxEvent{
		EventID:       eventID,
		AggregateType: "delivery",
		AggregateID:   deliveryID,
		EventType:     "DeliveryAssigned",
		Payload:       jsonb(payload),
		CreatedAt:     occurredAt,
	}).Error; err != nil {
		return fmt.Errorf("write delivery assignment outbox event: %w", err)
	}
	if err := transaction.Create(&deliveryEventAudit{
		EventID:    eventID,
		DeliveryID: deliveryID,
		EventType:  "DeliveryAssigned",
		Payload:    jsonb(payload),
		CreatedAt:  occurredAt,
	}).Error; err != nil {
		return fmt.Errorf("audit delivery assignment event: %w", err)
	}
	return nil
}
