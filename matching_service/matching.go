package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	deliveryEventsTopic        = "delivery-events"
	matchingRetryStateTopic    = "delivery-matching-retry-state"
	initialSearchRadiusMiles   = 1.0
	secondSearchRadiusMiles    = 2.0
	thirdSearchRadiusMiles     = 3.0
	offersPerDelivery          = 5
	matchingRetryDelay         = 10 * time.Minute
	matchingNoDriverRetryDelay = 3 * time.Minute
	matchingRetryFailureDelay  = 30 * time.Second
	retryStateReadTimeout      = time.Second
)

var matchingSearchRadiiMiles = [...]float64{
	initialSearchRadiusMiles,
	secondSearchRadiusMiles,
	thirdSearchRadiusMiles,
}

type matchingService struct {
	db               *gorm.DB
	redis            redis.UniversalClient
	retryStateWriter kafkaMessageWriter
	config           settings
	retryStateMu     *sync.Mutex
}

type kafkaMessageWriter interface {
	WriteMessages(context.Context, ...kafka.Message) error
}

type deliveryRequestedEvent struct {
	EventType        string             `json:"eventType"`
	EventTypeSnake   string             `json:"event_type"`
	DeliveryID       string             `json:"deliveryId"`
	DeliveryIDSnake  string             `json:"delivery_id"`
	PickupLocation   map[string]float64 `json:"pickup_location"`
	PickupLocationV2 map[string]float64 `json:"pickupLocation"`
	Pickup           struct {
		Address struct {
			Latitude  *float64 `json:"latitude"`
			Longitude *float64 `json:"longitude"`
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

func (event deliveryRequestedEvent) pickupCoordinates() (float64, float64, error) {
	coordinates := event.PickupLocation
	if coordinates == nil {
		coordinates = event.PickupLocationV2
	}
	latitude, hasLatitude := coordinates["latitude"]
	longitude, hasLongitude := coordinates["longitude"]
	if hasLatitude && hasLongitude {
		if latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
			return 0, 0, errors.New("pickup coordinates are out of range")
		}
		return latitude, longitude, nil
	}
	if event.Pickup.Address.Latitude != nil && event.Pickup.Address.Longitude != nil {
		latitude = *event.Pickup.Address.Latitude
		longitude = *event.Pickup.Address.Longitude
		if latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
			return 0, 0, errors.New("pickup coordinates are out of range")
		}
		return latitude, longitude, nil
	}
	return 0, 0, errors.New("delivery event has no pickup coordinates")
}

type delivery struct {
	DeliveryID     uuid.UUID  `gorm:"column:delivery_id;type:uuid;primaryKey"`
	CustomerUserID uuid.UUID  `gorm:"column:customer_user_id;type:uuid"`
	PartnerUserID  *uuid.UUID `gorm:"column:partner_user_id;type:uuid"`
	Status         string     `gorm:"column:status"`
}

func (delivery) TableName() string { return "deliveries" }

type deliveryPartner struct {
	UserID uuid.UUID `gorm:"column:user_id"`
	Rating float64   `gorm:"column:rating"`
}

func (deliveryPartner) TableName() string { return "delivery_partners" }

type deliveryOffer struct {
	OfferID       uuid.UUID  `gorm:"column:offer_id;type:uuid;primaryKey"`
	DeliveryID    uuid.UUID  `gorm:"column:delivery_id;type:uuid"`
	PartnerUserID uuid.UUID  `gorm:"column:partner_user_id;type:uuid"`
	Status        string     `gorm:"column:status"`
	OfferedAt     time.Time  `gorm:"column:offered_at"`
	RespondedAt   *time.Time `gorm:"column:responded_at"`
	ExpiresAt     time.Time  `gorm:"column:expires_at"`
}

func (deliveryOffer) TableName() string { return "delivery_offers" }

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

type nearbyPartner struct {
	ID       uuid.UUID
	Distance float64
}

type matchingRetryState struct {
	DeliveryID string    `json:"deliveryId"`
	EventTopic string    `json:"eventTopic"`
	Partition  int       `json:"partition"`
	Offset     int64     `json:"offset"`
	RetryAt    time.Time `json:"retryAt"`
}

func (service *matchingService) consumeDeliveryEvents(ctx context.Context, reader *kafka.Reader) error {
	return consumeKafka(ctx, reader, func(ctx context.Context, message kafka.Message) error {
		var event deliveryRequestedEvent
		if err := json.Unmarshal(message.Value, &event); err != nil {
			return fmt.Errorf("decode delivery event at offset %d: %w", message.Offset, err)
		}
		switch event.eventType() {
		case "DeliveryRequested":
			radiusMiles, found, err := service.matchDeliveryAtRadii(ctx, event)
			if err != nil {
				return fmt.Errorf("match delivery event at offset %d: %w", message.Offset, err)
			}
			deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
			if err != nil {
				return fmt.Errorf("invalid delivery ID in event at offset %d: %w", message.Offset, err)
			}
			if err := service.writeRetryState(ctx, matchingRetryState{
				DeliveryID: deliveryID.String(),
				EventTopic: message.Topic,
				Partition:  message.Partition,
				Offset:     message.Offset,
				RetryAt:    time.Now().UTC().Add(retryDelayForMatch(found)),
			}); err != nil {
				return fmt.Errorf("schedule matching retry for delivery %s: %w", deliveryID, err)
			}
			if found {
				log.Printf("delivery %s matched at %.1f miles; retrying in %s if no driver accepts",
					deliveryID, radiusMiles, matchingRetryDelay)
			} else {
				log.Printf("no available drivers found within 3 miles for delivery %s; retrying in %s",
					deliveryID, matchingNoDriverRetryDelay)
			}
		case "OfferAcceptedByPartner", "DeliveryAssigned", "DeliveryCancelled", "DeliveryFailed":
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
	keys := make([]string, 0, len(states))
	for key, state := range states {
		if !state.RetryAt.After(now) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	for _, key := range keys {
		state := states[key]
		event, err := service.readRequestedEvent(ctx, state)
		if err != nil {
			return fmt.Errorf("reload Kafka request for delivery %s: %w", state.DeliveryID, err)
		}
		radiusMiles, found, err := service.matchDeliveryAtRadii(ctx, event)
		if err != nil {
			state.RetryAt = now.Add(matchingRetryFailureDelay)
			if writeErr := service.writeRetryState(ctx, state); writeErr != nil {
				return fmt.Errorf("reschedule retry for delivery %s after matching error %v: %w",
					state.DeliveryID, err, writeErr)
			}
			log.Printf("matching retry failed for delivery %s; retrying after %s: %v",
				state.DeliveryID, matchingRetryFailureDelay, err)
			states[key] = state
			continue
		}
		state.RetryAt = now.Add(retryDelayForMatch(found))
		if err := service.writeRetryState(ctx, state); err != nil {
			return fmt.Errorf("schedule next matching retry for delivery %s: %w", state.DeliveryID, err)
		}
		if found {
			log.Printf("reprocessed delivery %s from Kafka; offers sent at %.1f miles, retrying in %s if none are accepted",
				state.DeliveryID, radiusMiles, matchingRetryDelay)
		} else {
			log.Printf("no available drivers found within 3 miles for delivery %s; retrying in %s",
				state.DeliveryID, matchingNoDriverRetryDelay)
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

func (service matchingService) matchDeliveryAtRadii(
	ctx context.Context,
	event deliveryRequestedEvent,
) (float64, bool, error) {
	return matchAtSearchRadii(matchingSearchRadiiMiles[:], func(radiusMiles float64) (bool, error) {
		return service.matchDelivery(ctx, event, radiusMiles)
	})
}

func matchAtSearchRadii(
	radii []float64,
	match func(float64) (bool, error),
) (float64, bool, error) {
	for _, radiusMiles := range radii {
		found, err := match(radiusMiles)
		if err != nil {
			return radiusMiles, false, err
		}
		if found {
			return radiusMiles, true, nil
		}
	}
	if len(radii) == 0 {
		return 0, false, nil
	}
	return radii[len(radii)-1], false, nil
}

func retryDelayForMatch(found bool) time.Duration {
	if found {
		return matchingRetryDelay
	}
	return matchingNoDriverRetryDelay
}

func (service matchingService) matchDelivery(
	ctx context.Context,
	event deliveryRequestedEvent,
	radiusMiles float64,
) (bool, error) {
	deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
	if err != nil {
		return false, fmt.Errorf("invalid delivery ID: %w", err)
	}
	latitude, longitude, err := event.pickupCoordinates()
	if err != nil {
		return false, err
	}
	locations, err := service.redis.GeoSearchLocation(ctx, service.config.locationKey, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{
			Longitude:  longitude,
			Latitude:   latitude,
			Radius:     radiusMiles,
			RadiusUnit: "mi",
			Sort:       "ASC",
		},
		WithDist: true,
	}).Result()
	if err != nil {
		return false, fmt.Errorf("search nearby partner locations: %w", err)
	}

	now := time.Now().UTC()
	nearby := make([]nearbyPartner, 0, len(locations))
	for _, location := range locations {
		partnerID, err := uuid.Parse(location.Name)
		if err != nil {
			log.Printf("ignoring Redis GEO member with invalid partner UUID %q", location.Name)
			continue
		}
		updatedAt, err := service.redis.HGet(ctx, service.config.locationTimestampKey, partnerID.String()).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			return false, fmt.Errorf("read location freshness for partner %s: %w", partnerID, err)
		}
		capturedAt, err := parseLocationTimestamp(updatedAt)
		if err != nil {
			return false, fmt.Errorf("invalid location timestamp for partner %s: %w", partnerID, err)
		}
		if !isLocationFresh(capturedAt, now, service.config.locationMaxAge) {
			continue
		}

		nearby = append(nearby, nearbyPartner{ID: partnerID, Distance: location.Dist})
	}
	if len(nearby) == 0 {
		return false, nil
	}

	partnerIDs := make([]uuid.UUID, 0, len(nearby))
	for _, candidate := range nearby {
		partnerIDs = append(partnerIDs, candidate.ID)
	}
	var eligible []deliveryPartner
	if err := service.db.WithContext(ctx).
		Where("user_id IN ? AND rating >= ? AND status = ?", partnerIDs, 4.0, "ACTIVE").
		Find(&eligible).Error; err != nil {
		return false, fmt.Errorf("load qualified delivery partners: %w", err)
	}
	qualified := make(map[uuid.UUID]struct{}, len(eligible))
	for _, partner := range eligible {
		qualified[partner.UserID] = struct{}{}
	}
	nearby = filterEligible(nearby, qualified)

	available := make([]nearbyPartner, 0, len(nearby))
	for _, candidate := range nearby {
		isAvailable, err := service.redis.SIsMember(ctx, service.config.availabilityKey, candidate.ID.String()).Result()
		if err != nil {
			return false, fmt.Errorf("check availability for partner %s: %w", candidate.ID, err)
		}
		if isAvailable {
			available = append(available, candidate)
		}
	}
	if len(available) == 0 {
		return false, nil
	}
	var existingOffers []deliveryOffer
	if err := service.db.WithContext(ctx).
		Select("partner_user_id").
		Where("delivery_id = ?", deliveryID).
		Find(&existingOffers).Error; err != nil {
		return false, fmt.Errorf("load previously offered partners for delivery %s: %w", deliveryID, err)
	}
	previouslyOffered := make(map[uuid.UUID]struct{}, len(existingOffers))
	for _, offer := range existingOffers {
		previouslyOffered[offer.PartnerUserID] = struct{}{}
	}
	available = excludePreviouslyOffered(available, previouslyOffered)
	if len(available) == 0 {
		return false, nil
	}
	selected := selectTopPartners(available, offersPerDelivery)
	if err := service.persistOffers(ctx, deliveryID, selected); err != nil {
		return false, err
	}
	return len(selected) > 0, nil
}

func selectTopPartners(candidates []nearbyPartner, limit int) []nearbyPartner {
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].Distance < candidates[j].Distance })
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

func filterEligible(candidates []nearbyPartner, qualified map[uuid.UUID]struct{}) []nearbyPartner {
	result := candidates[:0]
	for _, candidate := range candidates {
		if _, ok := qualified[candidate.ID]; ok {
			result = append(result, candidate)
		}
	}
	return result
}

func excludePreviouslyOffered(candidates []nearbyPartner, previouslyOffered map[uuid.UUID]struct{}) []nearbyPartner {
	result := candidates[:0]
	for _, candidate := range candidates {
		if _, ok := previouslyOffered[candidate.ID]; !ok {
			result = append(result, candidate)
		}
	}
	return result
}

func parseLocationTimestamp(value string) (time.Time, error) {
	if timestamp, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return timestamp, nil
	}
	timestamp, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("timestamp must be RFC3339 or Unix milliseconds: %w", err)
	}
	return time.UnixMilli(timestamp), nil
}

func isLocationFresh(capturedAt, now time.Time, maxAge time.Duration) bool {
	return !capturedAt.After(now.Add(30*time.Second)) && now.Sub(capturedAt) <= maxAge
}

func (service matchingService) persistOffers(ctx context.Context, deliveryID uuid.UUID, candidates []nearbyPartner) error {
	now := time.Now().UTC()
	return service.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var requested delivery
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&requested, "delivery_id = ?", deliveryID).Error; err != nil {
			return fmt.Errorf("lock delivery: %w", err)
		}
		if requested.Status != "REQUESTED" && requested.Status != "MATCHING" {
			return nil
		}
		for _, candidate := range candidates {
			offerID := uuid.New()
			expiresAt := now.Add(service.config.offerTTL)
			offer := deliveryOffer{
				OfferID:       offerID,
				DeliveryID:    deliveryID,
				PartnerUserID: candidate.ID,
				Status:        "SENT",
				OfferedAt:     now,
				ExpiresAt:     expiresAt,
			}
			result := transaction.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "delivery_id"}, {Name: "partner_user_id"}},
				DoNothing: true,
			}).Create(&offer)
			if result.Error != nil {
				return fmt.Errorf("create delivery offer for partner %s: %w", candidate.ID, result.Error)
			}
			if result.RowsAffected == 0 {
				continue
			}
			payload, err := json.Marshal(map[string]any{
				"eventType":     "OfferSentToPartner",
				"offerId":       offerID,
				"deliveryId":    deliveryID,
				"partnerUserId": candidate.ID,
				"status":        "SENT",
				"expiresAt":     expiresAt,
			})
			if err != nil {
				return fmt.Errorf("serialize offer event: %w", err)
			}
			event := outboxEvent{
				EventID:       uuid.New(),
				AggregateType: "delivery",
				AggregateID:   deliveryID,
				EventType:     "OfferSentToPartner",
				Payload:       jsonb(payload),
				CreatedAt:     now,
			}
			if err := transaction.Create(&event).Error; err != nil {
				return fmt.Errorf("create offer outbox event for partner %s: %w", candidate.ID, err)
			}
		}
		return nil
	})
}
