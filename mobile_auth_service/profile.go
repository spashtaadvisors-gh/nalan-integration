package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type profileInput struct {
	Role               *string  `json:"role"`
	CurrentLat         *float64 `json:"currentLat"`
	CurrentLng         *float64 `json:"currentLng"`
	IsAvailable        *bool    `json:"isAvailable"`
	DisplayName        *string  `json:"displayName"`
	Phone              *string  `json:"phone"`
	DefaultAddress     *string  `json:"defaultAddress"`
	DefaultAddressLat  *float64 `json:"defaultAddressLat"`
	DefaultAddressLng  *float64 `json:"defaultAddressLng"`
	ServiceRadiusKm    *float64 `json:"serviceRadiusKm"`
	MaxWeightKg        *float64 `json:"maxWeightKg"`
	AllowRoleSwitching *bool    `json:"allowRoleSwitching"`
}

type profileResponse struct {
	ID                 int64    `json:"id"`
	UserID             string   `json:"userId"`
	Role               string   `json:"role"`
	CurrentLat         *float64 `json:"currentLat"`
	CurrentLng         *float64 `json:"currentLng"`
	IsAvailable        bool     `json:"isAvailable"`
	DisplayName        *string  `json:"displayName"`
	Phone              *string  `json:"phone"`
	DefaultAddress     *string  `json:"defaultAddress"`
	DefaultAddressLat  *float64 `json:"defaultAddressLat"`
	DefaultAddressLng  *float64 `json:"defaultAddressLng"`
	ServiceRadiusKm    *float64 `json:"serviceRadiusKm"`
	MaxWeightKg        *float64 `json:"maxWeightKg"`
	AllowRoleSwitching bool     `json:"allowRoleSwitching"`
}

func (input profileInput) validate() error {
	if input.Role != nil && *input.Role != "customer" && *input.Role != "driver" {
		return errors.New("role must be customer or driver")
	}
	if input.DisplayName != nil {
		name := strings.TrimSpace(*input.DisplayName)
		if name == "" || len(name) > 200 {
			return errors.New("displayName is required and must be at most 200 characters")
		}
	}
	for _, value := range []*float64{
		input.CurrentLat, input.CurrentLng, input.DefaultAddressLat,
		input.DefaultAddressLng, input.ServiceRadiusKm, input.MaxWeightKg,
	} {
		if value != nil && (*value != *value || *value > 1e9 || *value < -1e9) {
			return errors.New("profile contains an invalid numeric value")
		}
	}
	if input.CurrentLat != nil && (*input.CurrentLat < -90 || *input.CurrentLat > 90) {
		return errors.New("currentLat must be between -90 and 90")
	}
	if input.DefaultAddressLat != nil && (*input.DefaultAddressLat < -90 || *input.DefaultAddressLat > 90) {
		return errors.New("defaultAddressLat must be between -90 and 90")
	}
	if input.CurrentLng != nil && (*input.CurrentLng < -180 || *input.CurrentLng > 180) {
		return errors.New("currentLng must be between -180 and 180")
	}
	if input.DefaultAddressLng != nil && (*input.DefaultAddressLng < -180 || *input.DefaultAddressLng > 180) {
		return errors.New("defaultAddressLng must be between -180 and 180")
	}
	if input.ServiceRadiusKm != nil && *input.ServiceRadiusKm < 0 {
		return errors.New("serviceRadiusKm cannot be negative")
	}
	if input.MaxWeightKg != nil && *input.MaxWeightKg < 0 {
		return errors.New("maxWeightKg cannot be negative")
	}
	if input.Phone != nil && len(*input.Phone) > 30 {
		return errors.New("phone must be at most 30 characters")
	}
	if input.DefaultAddress != nil && len(*input.DefaultAddress) > 500 {
		return errors.New("defaultAddress must be at most 500 characters")
	}
	return nil
}

func (s *service) getProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := requestUserID(s, r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	profile, err := loadProfile(ctx, s.db, userID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load profile")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *service) updateProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := requestUserID(s, r)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	var input profileInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := input.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not save profile")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, userID); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not save profile")
		return
	}
	var existingID int64
	var existingRole string
	err = tx.QueryRowContext(ctx, `SELECT id, role FROM profiles WHERE user_id = $1 LIMIT 1`, userID).Scan(&existingID, &existingRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusServiceUnavailable, "could not load profile")
		return
	}
	if errors.Is(err, sql.ErrNoRows) && (input.Role == nil || input.DisplayName == nil) {
		writeError(w, http.StatusBadRequest, "role and displayName are required to register")
		return
	}
	role := "customer"
	if input.Role != nil {
		role = *input.Role
	} else if existingRole != "" {
		role = existingRole
	}
	displayName := input.DisplayName
	if displayName != nil {
		trimmedName := strings.TrimSpace(*displayName)
		displayName = &trimmedName
	}
	phone := input.Phone
	var verifiedPhone string
	if err := tx.QueryRowContext(ctx, `SELECT phone FROM users WHERE user_id = $1`, userID).Scan(&verifiedPhone); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load account")
		return
	}
	if phone == nil {
		phone = &verifiedPhone
	}
	isAvailable := boolOr(input.IsAvailable, false)
	allowRoleSwitching := boolOr(input.AllowRoleSwitching, true)
	if existingID == 0 {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO profiles (
				user_id, role, current_lat, current_lng, is_available, display_name, phone,
				default_address, default_address_lat, default_address_lng, service_radius_km,
				max_weight_kg, allow_role_switching
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		`, userID, role, input.CurrentLat, input.CurrentLng, isAvailable, displayName, phone,
			input.DefaultAddress, input.DefaultAddressLat, input.DefaultAddressLng,
			input.ServiceRadiusKm, input.MaxWeightKg, allowRoleSwitching)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE profiles
			SET role=$2, current_lat=$3, current_lng=$4, is_available=$5, display_name=$6, phone=$7,
			    default_address=$8, default_address_lat=$9, default_address_lng=$10,
			    service_radius_km=$11, max_weight_kg=$12, allow_role_switching=$13
			WHERE id=$1
		`, existingID, role, input.CurrentLat, input.CurrentLng, isAvailable, displayName, phone,
			input.DefaultAddress, input.DefaultAddressLat, input.DefaultAddressLng,
			input.ServiceRadiusKm, input.MaxWeightKg, allowRoleSwitching)
	}

	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not save profile")
		return
	}
	if role == "driver" {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO delivery_partners (user_id, vehicle_type, status)
			VALUES ($1, 'CAR', 'ACTIVE')
			ON CONFLICT (user_id) DO NOTHING
		`, userID); err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not save delivery partner")
			return
		}
	}
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load saved profile")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not save profile")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func writeAuthError(w http.ResponseWriter, err error) {
	if errors.Is(err, errInvalidBearerToken) {
		writeError(w, http.StatusUnauthorized, "invalid or expired access token")
		return
	}
	writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
}

func boolOr(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

type rowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func loadProfile(ctx context.Context, queryer rowQueryer, userID string) (profileResponse, error) {
	var profile profileResponse
	var currentLat, currentLng, addressLat, addressLng, serviceRadius, maxWeight sql.NullFloat64
	var displayName, phone, defaultAddress sql.NullString
	err := queryer.QueryRowContext(ctx, `
		SELECT id, user_id, role, current_lat, current_lng, is_available, display_name, phone,
		       default_address, default_address_lat, default_address_lng, service_radius_km,
		       max_weight_kg, allow_role_switching
		FROM profiles
		WHERE user_id = $1
		ORDER BY id
		LIMIT 1
	`, userID).Scan(
		&profile.ID, &profile.UserID, &profile.Role, &currentLat, &currentLng,
		&profile.IsAvailable, &displayName, &phone, &defaultAddress, &addressLat,
		&addressLng, &serviceRadius, &maxWeight, &profile.AllowRoleSwitching,
	)
	if err != nil {
		return profileResponse{}, err
	}
	profile.CurrentLat = nullFloat(currentLat)
	profile.CurrentLng = nullFloat(currentLng)
	profile.DisplayName = nullableString(displayName)
	profile.Phone = nullableString(phone)
	profile.DefaultAddress = nullableString(defaultAddress)
	profile.DefaultAddressLat = nullFloat(addressLat)
	profile.DefaultAddressLng = nullFloat(addressLng)
	profile.ServiceRadiusKm = nullFloat(serviceRadius)
	profile.MaxWeightKg = nullFloat(maxWeight)
	return profile, nil
}

func nullFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	return &value.Float64
}
