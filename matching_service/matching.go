package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/smtp"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	deliveryEventsTopic         = "delivery-events"
	matchingRetryStateTopic     = "delivery-matching-retry-state"
	matchingNoPartnerRetryDelay = 3 * time.Minute
	matchingRetryFailureDelay   = 30 * time.Second
	retryStateReadTimeout       = time.Second
)

type matchingService struct {
	db               *gorm.DB
	retryStateWriter kafkaMessageWriter
	config           settings
	retryStateMu     *sync.Mutex
	notifier         assignmentNotifier
}

type assignmentNotifier interface {
	NotifyAssigned(context.Context, uuid.UUID) error
}

type kafkaMessageWriter interface {
	WriteMessages(context.Context, ...kafka.Message) error
}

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
	DeliveryID string    `json:"deliveryId"`
	EventTopic string    `json:"eventTopic"`
	Partition  int       `json:"partition"`
	Offset     int64     `json:"offset"`
	RetryAt    time.Time `json:"retryAt"`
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

func (service *matchingService) consumeDeliveryEvents(ctx context.Context, reader *kafka.Reader) error {
	return consumeKafka(ctx, reader, func(ctx context.Context, message kafka.Message) error {
		var event deliveryRequestedEvent
		if err := json.Unmarshal(message.Value, &event); err != nil {
			return fmt.Errorf("decode delivery event at offset %d: %w", message.Offset, err)
		}
		switch event.eventType() {
		case "DeliveryRequested":
			assigned, err := service.assignDelivery(ctx, event)
			if err != nil {
				return fmt.Errorf("assign delivery event at offset %d: %w", message.Offset, err)
			}
			deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
			if err != nil {
				return fmt.Errorf("invalid delivery ID in event at offset %d: %w", message.Offset, err)
			}
			if assigned {
				log.Printf("delivery request %s resolved for pickup state %q", deliveryID, event.pickupState())
				if service.notifier != nil {
					if err := service.notifier.NotifyAssigned(ctx, deliveryID); err != nil {
						return fmt.Errorf("send assignment email for delivery %s: %w", deliveryID, err)
					}
				}
				return nil
			}
			if err := service.writeRetryState(ctx, matchingRetryState{
				DeliveryID: deliveryID.String(),
				EventTopic: message.Topic,
				Partition:  message.Partition,
				Offset:     message.Offset,
				RetryAt:    time.Now().UTC().Add(matchingNoPartnerRetryDelay),
			}); err != nil {
				return fmt.Errorf("schedule state assignment retry for delivery %s: %w", deliveryID, err)
			}
			log.Printf("no partner mapped for pickup state %q; retrying delivery %s in %s",
				event.pickupState(), deliveryID, matchingNoPartnerRetryDelay)
		case "DeliveryAssigned", "DeliveryCancelled", "DeliveryFailed":
			deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
			if err != nil {
				return fmt.Errorf("invalid delivery ID in %s event at offset %d: %w", event.eventType(), message.Offset, err)
			}
			service.retryStateMu.Lock()
			if err := service.deleteRetryState(ctx, deliveryID); err != nil {
				service.retryStateMu.Unlock()
				return fmt.Errorf("clear matching retry for delivery %s: %w", deliveryID, err)
			}
			service.retryStateMu.Unlock()
		}
		return nil
	})
}

func consumeKafka(ctx context.Context, reader *kafka.Reader, handle func(context.Context, kafka.Message) error) error {
	for {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fetch Kafka message: %w", err)
		}
		if err := handle(ctx, message); err != nil {
			return err
		}
		if err := reader.CommitMessages(ctx, message); err != nil {
			return fmt.Errorf("commit Kafka offset %d: %w", message.Offset, err)
		}
	}
}

func (service *matchingService) consumeRetryStates(ctx context.Context, reader *kafka.Reader) error {
	states := make(map[string]matchingRetryState)
	for {
		readCtx, cancel := context.WithTimeout(ctx, retryStateReadTimeout)
		message, err := reader.FetchMessage(readCtx)
		cancel()
		if err == nil {
			if err := applyRetryStateRecord(message, states); err != nil {
				return fmt.Errorf("apply matching retry-state record: %w", err)
			}
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, context.DeadlineExceeded) {
			if err := service.processDueRetries(ctx, states); err != nil {
				return err
			}
			continue
		}
		return fmt.Errorf("fetch matching retry-state record: %w", err)
	}
}

func applyRetryStateRecord(message kafka.Message, states map[string]matchingRetryState) error {
	key := string(message.Key)
	if key == "" {
		return errors.New("matching retry-state record has an empty key")
	}
	if len(message.Value) == 0 {
		delete(states, key)
		return nil
	}
	var state matchingRetryState
	if err := json.Unmarshal(message.Value, &state); err != nil {
		return fmt.Errorf("decode matching retry state for key %q: %w", key, err)
	}
	if state.DeliveryID != key || state.EventTopic != deliveryEventsTopic ||
		state.Partition < 0 || state.Offset < 0 || state.RetryAt.IsZero() {
		return fmt.Errorf("invalid matching retry state for key %q", key)
	}
	deliveryID, err := uuid.Parse(key)
	if err != nil || deliveryID.String() != key {
		return fmt.Errorf("invalid delivery UUID in matching retry-state key %q", key)
	}
	states[key] = state
	return nil
}

func (service *matchingService) processDueRetries(
	ctx context.Context,
	states map[string]matchingRetryState,
) error {
	service.retryStateMu.Lock()
	defer service.retryStateMu.Unlock()

	now := time.Now().UTC()
	for key, state := range states {
		if state.RetryAt.After(now) {
			continue
		}
		event, err := service.readRequestedEvent(ctx, state)
		if err != nil {
			return fmt.Errorf("reload Kafka request for delivery %s: %w", state.DeliveryID, err)
		}
		assigned, err := service.assignDelivery(ctx, event)
		if err != nil {
			state.RetryAt = now.Add(matchingRetryFailureDelay)
			if writeErr := service.writeRetryState(ctx, state); writeErr != nil {
				return fmt.Errorf("reschedule retry for delivery %s after matching error %v: %w",
					state.DeliveryID, err, writeErr)
			}
			log.Printf("state assignment retry failed for delivery %s; retrying after %s: %v",
				state.DeliveryID, matchingRetryFailureDelay, err)
			states[key] = state
			continue
		}
		if assigned {
			deliveryID, _ := uuid.Parse(state.DeliveryID)
			if err := service.deleteRetryState(ctx, deliveryID); err != nil {
				return fmt.Errorf("clear assigned delivery retry %s: %w", deliveryID, err)
			}
			delete(states, key)
			continue
		}
		state.RetryAt = now.Add(matchingNoPartnerRetryDelay)
		if err := service.writeRetryState(ctx, state); err != nil {
			return fmt.Errorf("schedule next state assignment retry for delivery %s: %w", state.DeliveryID, err)
		}
		states[key] = state
	}
	return nil
}

func (service matchingService) readRequestedEvent(
	ctx context.Context,
	state matchingRetryState,
) (deliveryRequestedEvent, error) {
	reader, err := newKafkaPartitionReader(service.config, state.EventTopic, state.Partition, state.Offset)
	if err != nil {
		return deliveryRequestedEvent{}, err
	}
	defer func() {
		if err := reader.Close(); err != nil {
			log.Printf("close Kafka replay reader for delivery %s: %v", state.DeliveryID, err)
		}
	}()
	message, err := reader.FetchMessage(ctx)
	if err != nil {
		return deliveryRequestedEvent{}, fmt.Errorf("fetch Kafka offset %d: %w", state.Offset, err)
	}
	if message.Offset != state.Offset {
		return deliveryRequestedEvent{}, fmt.Errorf("read Kafka offset %d, want %d", message.Offset, state.Offset)
	}
	var event deliveryRequestedEvent
	if err := json.Unmarshal(message.Value, &event); err != nil {
		return deliveryRequestedEvent{}, fmt.Errorf("decode Kafka request at offset %d: %w", state.Offset, err)
	}
	deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
	if err != nil {
		return deliveryRequestedEvent{}, fmt.Errorf("invalid delivery ID in Kafka request at offset %d: %w", state.Offset, err)
	}
	if event.eventType() != "DeliveryRequested" || deliveryID.String() != state.DeliveryID {
		return deliveryRequestedEvent{}, fmt.Errorf("Kafka offset %d is not the expected delivery request", state.Offset)
	}
	return event, nil
}

func (service matchingService) writeRetryState(ctx context.Context, state matchingRetryState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("serialize matching retry state: %w", err)
	}
	if err := service.retryStateWriter.WriteMessages(ctx, kafka.Message{
		Topic: matchingRetryStateTopic,
		Key:   []byte(state.DeliveryID),
		Value: payload,
		Time:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("write matching retry state to Kafka: %w", err)
	}
	return nil
}

func (service matchingService) deleteRetryState(ctx context.Context, deliveryID uuid.UUID) error {
	if err := service.retryStateWriter.WriteMessages(ctx, kafka.Message{
		Topic: matchingRetryStateTopic,
		Key:   []byte(deliveryID.String()),
		Value: nil,
		Time:  time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("delete matching retry state from Kafka: %w", err)
	}
	return nil
}

func (service matchingService) assignDelivery(
	ctx context.Context,
	event deliveryRequestedEvent,
) (bool, error) {
	deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
	if err != nil {
		return false, fmt.Errorf("invalid delivery ID: %w", err)
	}
	state := event.pickupState()
	if state == "" {
		return false, nil
	}

	assigned := false
	err = service.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var requested delivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("delivery_id", "freshmart_customer_id", "driver_id", "status").
			First(&requested, "delivery_id = ?", deliveryID).Error; err != nil {
			return fmt.Errorf("lock delivery: %w", err)
		}
		if requested.DriverID != nil || (requested.Status != "REQUESTED" && requested.Status != "MATCHING") {
			assigned = true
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
		assigned = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return assigned, nil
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
