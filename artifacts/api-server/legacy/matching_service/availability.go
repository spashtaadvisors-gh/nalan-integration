package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Availability is owned by the matching Redis set, not by mobile profile data.
// Lock the partner row to serialize changes with the final offer eligibility check.
func (service api) availability(c *gin.Context) {
	if !service.authorized(c.Request) {
		writeAPIError(c, http.StatusUnauthorized, "gateway authentication is required")
		return
	}
	id, err := uuid.Parse(c.Param("partnerID"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "invalid partner ID")
		return
	}
	var input struct {
		IsAvailable *bool `json:"isAvailable"`
	}
	if c.Request.Method == http.MethodPut {
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || input.IsAvailable == nil {
			writeAPIError(c, http.StatusBadRequest, "isAvailable must be a boolean")
			return
		}
		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			writeAPIError(c, http.StatusBadRequest, "expected one JSON object")
			return
		}
	}
	if service.redis == nil {
		writeAPIError(c, http.StatusServiceUnavailable, "availability unavailable")
		return
	}
	var available, active bool
	err = service.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var partner struct{ Status string }
		err := tx.Table("delivery_partners").Select("status").
			Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", id).Take(&partner).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		active = err == nil && partner.Status == "ACTIVE"
		if input.IsAvailable != nil {
			if *input.IsAvailable && !active {
				return errInactivePartner
			}
			if *input.IsAvailable {
				err = service.redis.SAdd(c.Request.Context(), service.availabilityKey, id.String()).Err()
			} else {
				err = service.redis.SRem(c.Request.Context(), service.availabilityKey, id.String()).Err()
			}
			if err != nil {
				return err
			}
		}
		available, err = service.redis.SIsMember(c.Request.Context(), service.availabilityKey, id.String()).Result()
		return err
	})
	if errors.Is(err, errInactivePartner) {
		writeAPIError(c, http.StatusForbidden, "dispatch must activate your driver account before you can become available")
		return
	}
	if err != nil {
		writeAPIError(c, http.StatusServiceUnavailable, "availability unavailable")
		return
	}
	c.JSON(http.StatusOK, gin.H{"isAvailable": available && active, "isActive": active})
}

var errInactivePartner = errors.New("active partner required")
