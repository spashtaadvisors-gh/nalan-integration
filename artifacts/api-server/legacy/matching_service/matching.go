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
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	deliveryEventsTopic = "delivery-events"
	offersPerDelivery   = 5
)

type matchingService struct {
	db     *gorm.DB
	redis  redis.UniversalClient
	config settings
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

func (service matchingService) consumeDeliveryEvents(ctx context.Context, reader *kafka.Reader) error {
	return consumeKafka(ctx, reader, func(ctx context.Context, message kafka.Message) error {
		var event deliveryRequestedEvent
		if err := json.Unmarshal(message.Value, &event); err != nil {
			return fmt.Errorf("decode delivery event at offset %d: %w", message.Offset, err)
		}
		if event.eventType() != "DeliveryRequested" {
			return nil
		}
		if err := service.matchDelivery(ctx, event); err != nil {
			return fmt.Errorf("match delivery event at offset %d: %w", message.Offset, err)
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

func (service matchingService) matchDelivery(ctx context.Context, event deliveryRequestedEvent) error {
	deliveryID, err := uuid.Parse(strings.TrimSpace(event.deliveryID()))
	if err != nil {
		return fmt.Errorf("invalid delivery ID: %w", err)
	}
	latitude, longitude, err := event.pickupCoordinates()
	if err != nil {
		return err
	}
	locations, err := service.redis.GeoSearchLocation(ctx, service.config.locationKey, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{
			Longitude:  longitude,
			Latitude:   latitude,
			Radius:     1,
			RadiusUnit: "mi",
			Sort:       "ASC",
		},
		WithDist: true,
	}).Result()
	if err != nil {
		return fmt.Errorf("search nearby partner locations: %w", err)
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
			return fmt.Errorf("read location freshness for partner %s: %w", partnerID, err)
		}
		capturedAt, err := parseLocationTimestamp(updatedAt)
		if err != nil {
			return fmt.Errorf("invalid location timestamp for partner %s: %w", partnerID, err)
		}
		if capturedAt.After(now.Add(30*time.Second)) || now.Sub(capturedAt) > service.config.locationMaxAge {
			continue
		}

		nearby = append(nearby, nearbyPartner{ID: partnerID, Distance: location.Dist})
	}
	if len(nearby) == 0 {
		return service.persistOffers(ctx, deliveryID, nil)
	}

	partnerIDs := make([]uuid.UUID, 0, len(nearby))
	for _, candidate := range nearby {
		partnerIDs = append(partnerIDs, candidate.ID)
	}
	var eligible []deliveryPartner
	if err := service.db.WithContext(ctx).
		Where("user_id IN ? AND rating >= ? AND status = ?", partnerIDs, 4.0, "ACTIVE").
		Find(&eligible).Error; err != nil {
		return fmt.Errorf("load qualified delivery partners: %w", err)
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
			return fmt.Errorf("check availability for partner %s: %w", candidate.ID, err)
		}
		if isAvailable {
			available = append(available, candidate)
		}
	}
	return service.persistOffers(ctx, deliveryID, selectTopPartners(available, offersPerDelivery))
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

func (service matchingService) persistOffers(ctx context.Context, deliveryID uuid.UUID, candidates []nearbyPartner) error {
// Consistent lock ordering avoids deadlocks between concurrent deliveries.
candidates = append([]nearbyPartner(nil), candidates...)
sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID.String() < candidates[j].ID.String() })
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
// Serialize with availability writes and recheck after candidate selection.
var partner deliveryPartner
if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
Where("user_id = ? AND status = ?", candidate.ID, "ACTIVE").Take(&partner).Error; err != nil {
if errors.Is(err, gorm.ErrRecordNotFound) { continue }
return err
}
available, err := service.redis.SIsMember(ctx, service.config.availabilityKey, candidate.ID.String()).Result()
if err != nil { return err }
if !available { continue }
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
