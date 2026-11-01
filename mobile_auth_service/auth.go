package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	otpLifetime       = 5 * time.Minute
	otpMaxAttempts    = 5
	phoneRequestLimit = 5
	ipRequestLimit    = 20
	requestWindow     = 10 * time.Minute
)

var e164Digits = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)

type mobileAuthInput struct {
	Phone    string `json:"phone"`
	DeviceID string `json:"deviceId"`
}

type verifyInput struct {
	Phone    string `json:"phone"`
	DeviceID string `json:"deviceId"`
	Code     string `json:"code"`
}

type authStartResult struct {
	Next              string `json:"next"`
	Token             string `json:"token,omitempty"`
	NeedsRegistration *bool  `json:"needsRegistration,omitempty"`
	DebugCode         string `json:"debugCode,omitempty"`
}

type userResponse struct {
	ID              string     `json:"id"`
	Phone           *string    `json:"phone"`
	Email           *string    `json:"email"`
	FirstName       *string    `json:"firstName"`
	LastName        *string    `json:"lastName"`
	ProfileImageURL *string    `json:"profileImageUrl"`
	CreatedAt       *time.Time `json:"createdAt"`
	UpdatedAt       *time.Time `json:"updatedAt"`
}

type verifyResult struct {
	Token             string       `json:"token"`
	NeedsRegistration bool         `json:"needsRegistration"`
	User              userResponse `json:"user"`
}

func normalizePhone(phone string) (string, error) {
	phone = strings.TrimSpace(phone)
	if phone == "" || phone[0] != '+' {
		return "", errors.New("phone must include an international country code")
	}
	var digits strings.Builder
	for _, char := range phone[1:] {
		switch {
		case char >= '0' && char <= '9':
			digits.WriteRune(char)
		case char == ' ' || char == '-' || char == '(' || char == ')' || char == '.':
		default:
			return "", errors.New("phone number contains invalid characters")
		}
	}
	if !e164Digits.MatchString(digits.String()) {
		return "", errors.New("phone must be a valid international number")
	}
	return "+" + digits.String(), nil
}

func validateMobileAuth(input mobileAuthInput) (string, string, error) {
	phone, err := normalizePhone(input.Phone)
	if err != nil {
		return "", "", err
	}
	if len(input.DeviceID) < 32 || len(input.DeviceID) > 256 || strings.TrimSpace(input.DeviceID) != input.DeviceID {
		return "", "", errors.New("deviceId must be a 32 to 256 character installation secret")
	}
	return phone, hashSecret(input.DeviceID), nil
}

func hashSecret(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (s *service) hashOTP(value string) string {
	mac := hmac.New(sha256.New, []byte(s.settings.otpPepper))
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func generateOTP() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate OTP: %w", err)
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func generateToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func (s *service) startAuth(w http.ResponseWriter, r *http.Request) {
	var input mobileAuthInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	phone, deviceHash, err := validateMobileAuth(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	clientIP, err := requestClientIP(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid client address")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var deviceID, userID string
	var needsRegistration bool
	err = s.db.QueryRowContext(ctx, `
		SELECT device.id, device.user_id, NOT EXISTS (
			SELECT 1 FROM profiles WHERE profiles.user_id = device.user_id
		)
		FROM trusted_mobile_devices AS device
		INNER JOIN users ON users.id = device.user_id
		WHERE device.secret_hash = $1
		  AND users.phone = $2
		  AND device.revoked_at IS NULL
		LIMIT 1
	`, deviceHash, phone).Scan(&deviceID, &userID, &needsRegistration)
	if err == nil {
		token, err := s.createSession(ctx, deviceID, userID)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not create session")
			return
		}
		writeJSON(w, http.StatusOK, authStartResult{
			Next: "authenticated", Token: token, NeedsRegistration: &needsRegistration,
		})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "mobile-auth-phone:"+phone); err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "mobile-auth-ip:"+clientIP); err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	var phoneRequests, ipRequests int
	err = tx.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE phone = $1),
			COUNT(*) FILTER (WHERE request_ip::text = $2)
		FROM mobile_auth_challenges
		WHERE created_at > NOW() - ($3::double precision * INTERVAL '1 second')
	`, phone, clientIP, requestWindow.Seconds()).Scan(&phoneRequests, &ipRequests)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if phoneRequests >= phoneRequestLimit || ipRequests >= ipRequestLimit {
		writeError(w, http.StatusTooManyRequests, "too many verification requests")
		return
	}

	code, err := generateOTP()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate verification code")
		return
	}
	challengeID := uuid.NewString()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO mobile_auth_challenges
			(id, phone, device_hash, code_hash, request_ip, expires_at)
		VALUES ($1, $2, $3, $4, $5, NOW() + ($6::double precision * INTERVAL '1 second'))
	`, challengeID, phone, deviceHash, s.hashOTP(code), clientIP, otpLifetime.Seconds())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if s.settings.environment == "development" {
		writeJSON(w, http.StatusOK, authStartResult{Next: "otp", DebugCode: code})
		return
	}
	if err := s.sendOTP(ctx, phone, code); err != nil {
		if _, cleanupErr := s.db.ExecContext(ctx, `
			UPDATE mobile_auth_challenges
			SET used_at = NOW()
			WHERE id = $1
		`, challengeID); cleanupErr != nil {
			log.Printf("invalidate undelivered mobile auth challenge: %v", cleanupErr)
		}
		writeError(w, http.StatusServiceUnavailable, "could not deliver verification code")
		return
	}
	writeJSON(w, http.StatusOK, authStartResult{Next: "otp"})
}

func (s *service) sendOTP(ctx context.Context, phone, code string) error {
	body, err := json.Marshal(struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}{Phone: phone, Code: code})
	if err != nil {
		return fmt.Errorf("encode SMS request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.settings.smsProviderURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create SMS request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+s.settings.smsBearerToken)
	response, err := s.client.Do(request)
	if err != nil {
		return fmt.Errorf("call SMS provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("SMS provider returned status %d", response.StatusCode)
	}
	return nil
}

func (s *service) verifyAuth(w http.ResponseWriter, r *http.Request) {
	var input verifyInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	phone, deviceHash, err := validateMobileAuth(mobileAuthInput{
		Phone: input.Phone, DeviceID: input.DeviceID,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(input.Code) != 6 {
		writeError(w, http.StatusBadRequest, "code must contain six digits")
		return
	}
	for _, char := range input.Code {
		if char < '0' || char > '9' {
			writeError(w, http.StatusBadRequest, "code must contain six digits")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	defer tx.Rollback()

	var challengeID, expectedHash string
	var expired bool
	var attempts int
	err = tx.QueryRowContext(ctx, `
		SELECT id, code_hash, expires_at <= NOW(), attempts
		FROM mobile_auth_challenges
		WHERE phone = $1 AND device_hash = $2 AND used_at IS NULL
		ORDER BY created_at DESC
		LIMIT 1
		FOR UPDATE
	`, phone, deviceHash).Scan(&challengeID, &expectedHash, &expired, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusBadRequest, "verification code is invalid or expired")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if attempts >= otpMaxAttempts || expired {
		if _, err := tx.ExecContext(ctx, `UPDATE mobile_auth_challenges SET used_at = NOW() WHERE id = $1`, challengeID); err != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
			return
		}
		if err := tx.Commit(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
			return
		}
		writeError(w, http.StatusBadRequest, "verification code is invalid or expired")
		return
	}
	if subtle.ConstantTimeCompare([]byte(expectedHash), []byte(s.hashOTP(input.Code))) != 1 {
		_, updateErr := tx.ExecContext(ctx, `
			UPDATE mobile_auth_challenges
			SET attempts = attempts + 1,
			    used_at = CASE WHEN attempts + 1 >= $2 THEN NOW() ELSE used_at END
			WHERE id = $1
		`, challengeID, otpMaxAttempts)
		if updateErr != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
			return
		}
		if err := tx.Commit(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
			return
		}
		writeError(w, http.StatusBadRequest, "verification code is invalid or expired")
		return
	}

	user, err := findOrCreateUser(ctx, tx, phone)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not create account")
		return
	}
	deviceID, err := upsertTrustedDevice(ctx, tx, deviceHash, user.ID)
	if err != nil {
		if errors.Is(err, errDeviceBelongsToAnotherUser) {
			writeError(w, http.StatusConflict, "installation is already associated with another account")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "could not trust installation")
		return
	}
	token, err := createSessionTx(ctx, tx, deviceID, user.ID, s.settings.sessionTTL)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not create session")
		return
	}
	var hasProfile bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM profiles WHERE user_id = $1)`, user.ID).Scan(&hasProfile); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load account profile")
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE mobile_auth_challenges SET used_at = NOW() WHERE id = $1`, challengeID); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not complete verification")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not complete verification")
		return
	}
	writeJSON(w, http.StatusOK, verifyResult{
		Token: token, NeedsRegistration: !hasProfile, User: user,
	})
}

func findOrCreateUser(ctx context.Context, tx *sql.Tx, phone string) (userResponse, error) {
	var user userResponse
	var email, firstName, lastName, profileImageURL sql.NullString
	var createdAt, updatedAt sql.NullTime
	err := tx.QueryRowContext(ctx, `
		INSERT INTO users (id, phone)
		VALUES ($1, $2)
		ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone
		RETURNING id, phone, email, first_name, last_name, profile_image_url, created_at, updated_at
	`, uuid.NewString(), phone).Scan(
		&user.ID, &user.Phone, &email, &firstName, &lastName, &profileImageURL, &createdAt, &updatedAt,
	)
	if err != nil {
		return userResponse{}, err
	}
	user.Email = nullableString(email)
	user.FirstName = nullableString(firstName)
	user.LastName = nullableString(lastName)
	user.ProfileImageURL = nullableString(profileImageURL)
	user.CreatedAt = nullableTime(createdAt)
	user.UpdatedAt = nullableTime(updatedAt)
	return user, nil
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

var errDeviceBelongsToAnotherUser = errors.New("installation belongs to a different account")

func upsertTrustedDevice(ctx context.Context, tx *sql.Tx, deviceHash, userID string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO trusted_mobile_devices (id, user_id, secret_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (secret_hash) DO UPDATE
		SET last_used_at = NOW(), revoked_at = NULL
		WHERE trusted_mobile_devices.user_id = EXCLUDED.user_id
		RETURNING id
	`, uuid.NewString(), userID, deviceHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errDeviceBelongsToAnotherUser
	}
	return id, err
}

func (s *service) createSession(ctx context.Context, deviceID, userID string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE trusted_mobile_devices
		SET last_used_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, deviceID, userID)
	if err != nil {
		return "", err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if rows == 0 {
		return "", errors.New("trusted installation is no longer active")
	}
	token, err := createSessionTx(ctx, tx, deviceID, userID, s.settings.sessionTTL)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

func createSessionTx(ctx context.Context, tx *sql.Tx, deviceID, userID string, ttl time.Duration) (string, error) {
	token, err := generateToken()
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO mobile_sessions (id, user_id, device_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4, NOW() + ($5::double precision * INTERVAL '1 second'))
	`, uuid.NewString(), userID, deviceID, hashSecret(token), ttl.Seconds())
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *service) logout(w http.ResponseWriter, r *http.Request) {
	if s.settings.authOffLocalMode {
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
		return
	}
	token, ok := bearerToken(r.Header.Get("Authorization"))
	if !ok {
		writeError(w, http.StatusUnauthorized, "bearer token required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := s.db.ExecContext(ctx, `
		UPDATE mobile_sessions
		SET revoked_at = NOW()
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, hashSecret(token))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	rows, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
		return
	}
	if rows == 0 {
		writeError(w, http.StatusUnauthorized, "invalid or expired access token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *service) authenticatedUser(ctx context.Context, token string) (string, error) {
	var userID string
	err := s.db.QueryRowContext(ctx, `
		SELECT ms.user_id
		FROM mobile_sessions AS ms
		INNER JOIN trusted_mobile_devices AS device ON device.id = ms.device_id
		WHERE ms.token_hash = $1
		  AND ms.revoked_at IS NULL
		  AND ms.expires_at > NOW()
		  AND device.revoked_at IS NULL
		LIMIT 1
	`, hashSecret(token)).Scan(&userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errInvalidBearerToken
		}
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE mobile_sessions SET last_used_at = NOW() WHERE token_hash = $1`, hashSecret(token)); err != nil {
		return "", err
	}
	return userID, nil
}

func requestUserID(s *service, r *http.Request) (string, error) {
	if s.settings.authOffLocalMode {
		return s.settings.localTestUserID, nil
	}
	token, ok := bearerToken(r.Header.Get("Authorization"))
	if !ok {
		return "", errInvalidBearerToken
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return s.authenticatedUser(ctx, token)
}

var errInvalidBearerToken = errors.New("invalid bearer token")
