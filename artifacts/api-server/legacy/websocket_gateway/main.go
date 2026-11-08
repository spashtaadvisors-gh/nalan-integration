package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

const (
	defaultListenAddress   = ":8443"
	defaultRedisPrefix     = "routerunner:ws"
	defaultDeliveryMTLSURL = "https://delivery-service:8443"
	defaultDeliveryHTTPURL = "http://delivery-service:8080"
	defaultMatchingMTLSURL = "https://matching-service:8443"
	defaultMatchingHTTPURL = "http://matching-service:8081"
	defaultMobileAuthURL   = "http://mobile-auth-service:8080"
	defaultLocationURL     = "http://location-service:8081"
	connectionTTL          = 90 * time.Second
	pingInterval           = 25 * time.Second
	pongTimeout            = 60 * time.Second
	maxMessageSize         = 16 * 1024
	maxAuthRequestSize     = 16 * 1024
	maxLocationRequestSize = 4 * 1024
)

type settings struct {
	listenAddress             string
	databaseURL               string
	redisURL                  string
	redisPrefix               string
	certFile                  string
	keyFile                   string
	notificationCAFile        string
	notificationClientDNSName string
	internalMTLSEnabled       bool
	notificationServiceToken  string
	deliveryServiceToken      string
	matchingServiceToken      string
	gatewayInstanceURL        string
	deliveryServiceURL        string
	deliveryServiceCAFile     string
	matchingServiceURL        string
	matchingServiceCAFile     string
	mobileAuthServiceURL      string
	locationServiceURL        string
	allowedOrigins            map[string]struct{}
	authOffLocalMode          bool
	localTestUserID           string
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
	defaultDeliveryURL := defaultDeliveryMTLSURL
	defaultMatchingURL := defaultMatchingMTLSURL
	if !internalMTLSEnabled {
		defaultDeliveryURL = defaultDeliveryHTTPURL
		defaultMatchingURL = defaultMatchingHTTPURL
	}
	cfg := settings{
		listenAddress:             envOrDefault("LISTEN_ADDR", defaultListenAddress),
		databaseURL:               strings.TrimSpace(os.Getenv("DATABASE_URL")),
		redisURL:                  strings.TrimSpace(os.Getenv("REDIS_URL")),
		redisPrefix:               envOrDefault("REDIS_CONNECTION_PREFIX", defaultRedisPrefix),
		certFile:                  strings.TrimSpace(os.Getenv("TLS_CERT_FILE")),
		keyFile:                   strings.TrimSpace(os.Getenv("TLS_KEY_FILE")),
		notificationCAFile:        envOrDefault("NOTIFICATION_SERVICE_CA_FILE", "/run/secrets/notification-service-ca.crt"),
		notificationClientDNSName: envOrDefault("NOTIFICATION_CLIENT_DNS_NAME", "notification-service"),
		internalMTLSEnabled:       internalMTLSEnabled,
		notificationServiceToken:  strings.TrimSpace(os.Getenv("NOTIFICATION_SERVICE_TOKEN")),
		deliveryServiceToken:      strings.TrimSpace(os.Getenv("GATEWAY_DELIVERY_TOKEN")),
		matchingServiceToken:      strings.TrimSpace(os.Getenv("MATCHING_SERVICE_TOKEN")),
		gatewayInstanceURL:        strings.TrimSpace(os.Getenv("GATEWAY_INSTANCE_URL")),
		deliveryServiceURL:        envOrDefault("DELIVERY_SERVICE_URL", defaultDeliveryURL),
		deliveryServiceCAFile:     envOrDefault("DELIVERY_SERVICE_CA_FILE", "/run/secrets/delivery-service-ca.crt"),
		matchingServiceURL:        envOrDefault("MATCHING_SERVICE_URL", defaultMatchingURL),
		matchingServiceCAFile:     envOrDefault("MATCHING_SERVICE_CA_FILE", "/run/secrets/matching-service-ca.crt"),
		mobileAuthServiceURL:      envOrDefault("MOBILE_AUTH_SERVICE_URL", defaultMobileAuthURL),
		locationServiceURL:        envOrDefault("LOCATION_SERVICE_URL", defaultLocationURL),
		allowedOrigins:            make(map[string]struct{}),
		authOffLocalMode:          authOffLocalMode,
		localTestUserID:           strings.TrimSpace(os.Getenv("LOCAL_TEST_USER_ID")),
	}
	for name, value := range map[string]string{
		"DATABASE_URL":         cfg.databaseURL,
		"REDIS_URL":            cfg.redisURL,
		"TLS_CERT_FILE":        cfg.certFile,
		"TLS_KEY_FILE":         cfg.keyFile,
		"GATEWAY_INSTANCE_URL": cfg.gatewayInstanceURL,
	} {
		if value == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
	}
	if (cfg.certFile == "") != (cfg.keyFile == "") {
		return settings{}, errors.New("TLS_CERT_FILE and TLS_KEY_FILE must be configured together")
	}
	if cfg.authOffLocalMode {
		if _, err := uuid.Parse(cfg.localTestUserID); err != nil {
			return settings{}, errors.New("LOCAL_TEST_USER_ID must be a UUID when AUTH_OFF_LOCAL_MODE is true")
		}
	} else if !cfg.internalMTLSEnabled {
		if cfg.notificationServiceToken == "" {
			return settings{}, errors.New("NOTIFICATION_SERVICE_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
		}
		if cfg.deliveryServiceToken == "" {
			return settings{}, errors.New("GATEWAY_DELIVERY_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
		}
		if cfg.matchingServiceToken == "" {
			return settings{}, errors.New("MATCHING_SERVICE_TOKEN is required when INTERNAL_MTLS_ENABLED is false")
		}
	}
	instanceURL, err := url.Parse(cfg.gatewayInstanceURL)
	if err != nil || instanceURL.Scheme != "https" || instanceURL.Host == "" ||
		instanceURL.User != nil || instanceURL.RawQuery != "" || instanceURL.Fragment != "" ||
		(instanceURL.Path != "" && instanceURL.Path != "/") {
		return settings{}, errors.New("GATEWAY_INSTANCE_URL must be an HTTPS origin without a path, query, or fragment")
	}
	deliveryURL, err := url.Parse(cfg.deliveryServiceURL)
	expectedDeliveryScheme := "https"
	if !cfg.internalMTLSEnabled {
		expectedDeliveryScheme = "http"
	}
	if err != nil || deliveryURL.Scheme != expectedDeliveryScheme || deliveryURL.Host == "" ||
		deliveryURL.User != nil || deliveryURL.RawQuery != "" || deliveryURL.Fragment != "" ||
		(deliveryURL.Path != "" && deliveryURL.Path != "/" && deliveryURL.Path != "/delivery") {
		return settings{}, fmt.Errorf("DELIVERY_SERVICE_URL must be an %s origin or /delivery endpoint without a query or fragment", strings.ToUpper(expectedDeliveryScheme))
	}
	deliveryURL.Path = "/delivery"
	cfg.deliveryServiceURL = deliveryURL.String()
	matchingURL, err := url.Parse(cfg.matchingServiceURL)
	expectedMatchingScheme := "https"
	if !cfg.internalMTLSEnabled {
		expectedMatchingScheme = "http"
	}
	if err != nil || matchingURL.Scheme != expectedMatchingScheme || matchingURL.Host == "" ||
		matchingURL.User != nil || matchingURL.RawQuery != "" || matchingURL.Fragment != "" ||
		(matchingURL.Path != "" && matchingURL.Path != "/" && matchingURL.Path != "/offers") {
		return settings{}, fmt.Errorf("MATCHING_SERVICE_URL must be an %s origin or /offers endpoint without a query or fragment", strings.ToUpper(expectedMatchingScheme))
	}
	matchingURL.Path = "/offers"
	cfg.matchingServiceURL = matchingURL.String()
	authURL, err := url.Parse(cfg.mobileAuthServiceURL)
	if err != nil || (authURL.Scheme != "http" && authURL.Scheme != "https") || authURL.Host == "" ||
		authURL.User != nil || authURL.RawQuery != "" || authURL.Fragment != "" ||
		(authURL.Path != "" && authURL.Path != "/") {
		return settings{}, errors.New("MOBILE_AUTH_SERVICE_URL must be an HTTP(S) origin without a path, query, or fragment")
	}
	cfg.mobileAuthServiceURL = strings.TrimRight(cfg.mobileAuthServiceURL, "/")
	locationURL, err := url.Parse(cfg.locationServiceURL)
	if err != nil || (locationURL.Scheme != "http" && locationURL.Scheme != "https") || locationURL.Host == "" ||
		locationURL.User != nil || locationURL.RawQuery != "" || locationURL.Fragment != "" ||
		(locationURL.Path != "" && locationURL.Path != "/") {
		return settings{}, errors.New("LOCATION_SERVICE_URL must be an HTTP(S) origin without a path, query, or fragment")
	}
	cfg.locationServiceURL = strings.TrimRight(cfg.locationServiceURL, "/")
	for _, origin := range strings.Split(os.Getenv("WEBSOCKET_ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.allowedOrigins[origin] = struct{}{}
		}
	}
	return cfg, nil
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

type identity struct {
	UserID          string `json:"user_id"`
	DeviceSessionID string `json:"device_session_id"`
}

type sessionAuthenticator interface {
	Authenticate(context.Context, string) (identity, error)
	ValidateSession(context.Context, identity) error
}

type deliveryServiceCaller interface {
	CreateDelivery(context.Context, string, json.RawMessage) (int, []byte, error)
	ReportMilestone(context.Context, string, string, string) (int, []byte, error)
}

func newMobileAuthProxy(serviceURL string) (http.Handler, error) {
	target, err := url.Parse(serviceURL)
	if err != nil {
		return nil, fmt.Errorf("parse mobile auth service URL: %w", err)
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" ||
		target.User != nil || target.RawQuery != "" || target.Fragment != "" ||
		(target.Path != "" && target.Path != "/") {
		return nil, errors.New("mobile auth service URL must be an HTTP(S) origin")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 10 * time.Second
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	proxy.Transport = transport
	proxy.FlushInterval = 100 * time.Millisecond
	proxy.Director = func(request *http.Request) {
		request.URL.Scheme = target.Scheme
		request.URL.Host = target.Host
		request.Host = target.Host
		for _, header := range []string{
			"X-User-Id", "X-User-Roles", "X-Forwarded-For", "X-Forwarded-Host",
			"X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Prefix",
			"X-Forwarded-Server", "X-Real-IP", "Forwarded",
		} {
			request.Header.Del(header)
		}
		if request.TLS != nil {
			request.Header.Set("X-Forwarded-Proto", "https")
		} else {
			request.Header.Set("X-Forwarded-Proto", "http")
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("proxy mobile auth request to service: %v", err)
		http.Error(w, "mobile authentication service unavailable", http.StatusServiceUnavailable)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxAuthRequestSize {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAuthRequestSize)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

func newLocationServiceProxy(serviceURL string) (http.Handler, error) {
	target, err := url.Parse(serviceURL)
	if err != nil {
		return nil, fmt.Errorf("parse location service URL: %w", err)
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" ||
		target.User != nil || target.RawQuery != "" || target.Fragment != "" ||
		(target.Path != "" && target.Path != "/") {
		return nil, errors.New("location service URL must be an HTTP(S) origin")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 5 * time.Second
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	proxy.Transport = transport
	proxy.Director = func(request *http.Request) {
		request.URL.Scheme = target.Scheme
		request.URL.Host = target.Host
		request.URL.Path = "/location"
		request.URL.RawPath = ""
		request.URL.RawQuery = ""
		request.Host = target.Host
		for _, header := range []string{
			"X-User-Id", "X-User-Roles", "X-Forwarded-For", "X-Forwarded-Host",
			"X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Prefix",
			"X-Forwarded-Server", "X-Real-IP", "Forwarded",
		} {
			request.Header.Del(header)
		}
		request.Header["X-Forwarded-For"] = nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("proxy partner location request to service: %v", err)
		http.Error(w, "location service unavailable", http.StatusServiceUnavailable)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxLocationRequestSize {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxLocationRequestSize)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

type deliveryHTTPClient struct {
	endpoint     string
	client       *http.Client
	serviceToken string
}

func newDeliveryHTTPClient(cfg settings) (*deliveryHTTPClient, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.internalMTLSEnabled {
		certificate, err := tls.LoadX509KeyPair(cfg.certFile, cfg.keyFile)
		if err != nil {
			return nil, fmt.Errorf("load gateway certificate for delivery service: %w", err)
		}
		caPEM, err := os.ReadFile(cfg.deliveryServiceCAFile)
		if err != nil {
			return nil, fmt.Errorf("read delivery service CA file: %w", err)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("delivery service CA file contains no valid certificates")
		}
		transport.TLSClientConfig = &tls.Config{
			MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}, RootCAs: roots,
		}
	} else if !cfg.authOffLocalMode && strings.TrimSpace(cfg.deliveryServiceToken) == "" {
		return nil, errors.New("GATEWAY_DELIVERY_TOKEN is required when internal mTLS is disabled")
	}
	return &deliveryHTTPClient{
		endpoint:     cfg.deliveryServiceURL,
		serviceToken: cfg.deliveryServiceToken,
		client: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *deliveryHTTPClient) CreateDelivery(ctx context.Context, userID string, payload json.RawMessage) (int, []byte, error) {
	return c.post(ctx, c.endpoint, userID, "customer", payload)
}

func (c *deliveryHTTPClient) ReportMilestone(
	ctx context.Context,
	partnerID, deliveryID, eventType string,
) (int, []byte, error) {
	payload, err := json.Marshal(struct {
		EventType string `json:"eventType"`
	}{EventType: eventType})
	if err != nil {
		return 0, nil, fmt.Errorf("serialize delivery milestone: %w", err)
	}
	endpoint := strings.TrimRight(c.endpoint, "/") + "/" + deliveryID + "/milestones"
	return c.post(ctx, endpoint, partnerID, "delivery_partner", payload)
}

func (c *deliveryHTTPClient) post(
	ctx context.Context,
	endpoint, userID, role string,
	payload []byte,
) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, fmt.Errorf("create delivery service request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-User-Id", userID)
	request.Header.Set("X-User-Roles", role)
	if c.serviceToken != "" {
		request.Header.Set("Authorization", "Bearer "+c.serviceToken)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("call delivery service: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return 0, nil, fmt.Errorf("read delivery service response: %w", err)
	}
	if len(body) > 1<<20 {
		return 0, nil, errors.New("delivery service response exceeds 1 MiB")
	}
	return response.StatusCode, body, nil
}

type postgresAuthenticator struct {
	db *sql.DB
}

func (a postgresAuthenticator) Authenticate(ctx context.Context, token string) (identity, error) {
	tokenHash := sha256.Sum256([]byte(token))
	var result identity
	err := a.db.QueryRowContext(ctx, `
		SELECT ms.user_id, ms.id
		FROM mobile_sessions AS ms
		INNER JOIN trusted_mobile_devices AS device ON device.id = ms.device_id
		WHERE ms.token_hash = $1
		  AND ms.revoked_at IS NULL
		  AND ms.expires_at > NOW()
		  AND device.revoked_at IS NULL
		LIMIT 1
	`, hex.EncodeToString(tokenHash[:])).Scan(&result.UserID, &result.DeviceSessionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return identity{}, errInvalidToken
		}
		return identity{}, fmt.Errorf("look up mobile session: %w", err)
	}
	return result, nil
}

func (a postgresAuthenticator) ValidateSession(ctx context.Context, current identity) error {
	var active bool
	err := a.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM mobile_sessions AS ms
			INNER JOIN trusted_mobile_devices AS device ON device.id = ms.device_id
			WHERE ms.id = $1
			  AND ms.user_id = $2
			  AND ms.revoked_at IS NULL
			  AND ms.expires_at > NOW()
			  AND device.revoked_at IS NULL
		)
	`, current.DeviceSessionID, current.UserID).Scan(&active)
	if err != nil {
		return fmt.Errorf("validate mobile session: %w", err)
	}
	if !active {
		return errInvalidToken
	}
	return nil
}

type connectionRecord struct {
	ConnectionID    string    `json:"connection_id"`
	UserID          string    `json:"user_id"`
	DeviceSessionID string    `json:"device_session_id"`
	GatewayURL      string    `json:"gateway_url"`
	ConnectedAt     time.Time `json:"connected_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
}

type connectionRegistry interface {
	Register(context.Context, connectionRecord, time.Duration) error
	Refresh(context.Context, connectionRecord, time.Duration) error
	Remove(context.Context, connectionRecord) error
	FindByUser(context.Context, string) ([]connectionRecord, error)
	FindBySession(context.Context, string) ([]connectionRecord, error)
}

type redisRegistry struct {
	client      *redis.Client
	prefix      string
	instanceURL string
}

func (r redisRegistry) connectionKey(connectionID string) string {
	return r.prefix + ":connection:" + connectionID
}

func (r redisRegistry) userIndexKey(userID string) string {
	return r.prefix + ":user:" + userID
}

func (r redisRegistry) sessionIndexKey(sessionID string) string {
	return r.prefix + ":session:" + sessionID
}

func (r redisRegistry) Register(ctx context.Context, record connectionRecord, ttl time.Duration) error {
	return r.write(ctx, record, ttl, false)
}

func (r redisRegistry) Refresh(ctx context.Context, record connectionRecord, ttl time.Duration) error {
	return r.write(ctx, record, ttl, true)
}

func (r redisRegistry) write(ctx context.Context, record connectionRecord, ttl time.Duration, requireExisting bool) error {
	if record.GatewayURL == "" {
		record.GatewayURL = r.instanceURL
	}
	expiry := time.Now().Add(ttl).UnixMilli()
	action := "register"
	if requireExisting {
		action = "refresh"
	}
	script := redis.NewScript(`
		if ARGV[1] == "refresh" and redis.call("EXISTS", KEYS[1]) == 0 then
			return 0
		end
		if ARGV[1] == "register" then
			redis.call("HSET", KEYS[1],
				"connection_id", ARGV[2],
				"user_id", ARGV[3],
				"device_session_id", ARGV[4],
				"gateway_url", ARGV[5],
				"connected_at", ARGV[6],
				"last_seen_at", ARGV[7])
		else
			redis.call("HSET", KEYS[1], "last_seen_at", ARGV[7])
		end
		redis.call("PEXPIRE", KEYS[1], ARGV[8])
		redis.call("ZADD", KEYS[2], ARGV[9], ARGV[2])
		redis.call("ZADD", KEYS[3], ARGV[9], ARGV[2])
		redis.call("PEXPIRE", KEYS[2], ARGV[10])
		redis.call("PEXPIRE", KEYS[3], ARGV[10])
		return 1
	`)
	result, err := script.Run(ctx, r.client,
		[]string{r.connectionKey(record.ConnectionID), r.userIndexKey(record.UserID), r.sessionIndexKey(record.DeviceSessionID)},
		action, record.ConnectionID, record.UserID, record.DeviceSessionID,
		record.GatewayURL,
		record.ConnectedAt.UTC().Format(time.RFC3339Nano),
		record.LastSeenAt.UTC().Format(time.RFC3339Nano),
		ttl.Milliseconds(), expiry, (ttl + time.Minute).Milliseconds(),
	).Int()
	if err != nil {
		return fmt.Errorf("write connection to Redis: %w", err)
	}
	if result == 0 {
		return errors.New("connection record expired before heartbeat")
	}
	return nil
}

func (r redisRegistry) Remove(ctx context.Context, record connectionRecord) error {
	_, err := r.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.Del(ctx, r.connectionKey(record.ConnectionID))
		pipe.ZRem(ctx, r.userIndexKey(record.UserID), record.ConnectionID)
		pipe.ZRem(ctx, r.sessionIndexKey(record.DeviceSessionID), record.ConnectionID)
		return nil
	})
	if err != nil {
		return fmt.Errorf("remove connection from Redis: %w", err)
	}
	return nil
}

func (r redisRegistry) FindByUser(ctx context.Context, userID string) ([]connectionRecord, error) {
	return r.find(ctx, r.userIndexKey(userID))
}

func (r redisRegistry) FindBySession(ctx context.Context, sessionID string) ([]connectionRecord, error) {
	return r.find(ctx, r.sessionIndexKey(sessionID))
}

func (r redisRegistry) find(ctx context.Context, indexKey string) ([]connectionRecord, error) {
	now := time.Now().UnixMilli()
	if err := r.client.ZRemRangeByScore(ctx, indexKey, "-inf", fmt.Sprint(now)).Err(); err != nil {
		return nil, fmt.Errorf("prune expired Redis connection index: %w", err)
	}
	ids, err := r.client.ZRange(ctx, indexKey, 0, -1).Result()
	if err != nil {
		return nil, fmt.Errorf("read Redis connection index: %w", err)
	}
	records := make([]connectionRecord, 0, len(ids))
	for _, id := range ids {
		values, err := r.client.HGetAll(ctx, r.connectionKey(id)).Result()
		if err != nil {
			return nil, fmt.Errorf("read Redis connection %s: %w", id, err)
		}
		if len(values) == 0 {
			if err := r.client.ZRem(ctx, indexKey, id).Err(); err != nil {
				return nil, fmt.Errorf("remove stale Redis connection index entry: %w", err)
			}
			continue
		}
		connectedAt, err := time.Parse(time.RFC3339Nano, values["connected_at"])
		if err != nil {
			return nil, fmt.Errorf("parse connected_at for connection %s: %w", id, err)
		}
		lastSeenAt, err := time.Parse(time.RFC3339Nano, values["last_seen_at"])
		if err != nil {
			return nil, fmt.Errorf("parse last_seen_at for connection %s: %w", id, err)
		}
		records = append(records, connectionRecord{
			ConnectionID: id, UserID: values["user_id"], DeviceSessionID: values["device_session_id"],
			GatewayURL:  values["gateway_url"],
			ConnectedAt: connectedAt, LastSeenAt: lastSeenAt,
		})
	}
	return records, nil
}

type gateway struct {
	authenticator             sessionAuthenticator
	registry                  connectionRegistry
	origins                   map[string]struct{}
	instanceURL               string
	notificationClientDNSName string
	requireNotificationMTLS   bool
	notificationServiceToken  string
	authOffLocalMode          bool
	localTestUserID           string
	ticketStore               *redis.Client
	deliveryService           deliveryServiceCaller
	matchingOffers            matchingOfferCaller
matchingAvailability      matchingAvailabilityCaller
	mobileAuthProxy           http.Handler
	locationServiceProxy      http.Handler
	mu                        sync.Mutex
	writeMu                   sync.Mutex
	connections               map[string]*websocket.Conn
}

func newGateway(auth sessionAuthenticator, registry connectionRegistry, origins map[string]struct{}, instanceURL ...string) *gateway {
	gatewayURL := ""
	clientDNSName := "notification-service"
	if len(instanceURL) > 0 {
		gatewayURL = strings.TrimRight(instanceURL[0], "/")
	}
	if len(instanceURL) > 1 && strings.TrimSpace(instanceURL[1]) != "" {
		clientDNSName = strings.TrimSpace(instanceURL[1])
	}
	return &gateway{
		authenticator:             auth,
		registry:                  registry,
		origins:                   origins,
		instanceURL:               gatewayURL,
		notificationClientDNSName: clientDNSName,
		connections:               make(map[string]*websocket.Conn),
	}
}

func (g *gateway) routes(db *sql.DB, redisClient *redis.Client) http.Handler {
	g.ticketStore = redisClient
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := redisClient.Ping(ctx).Err(); err != nil {
			http.Error(w, "Redis unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /ws", g.serveWebSocket)
	mux.HandleFunc("POST /offers", g.serveNotification)
	mux.HandleFunc("POST /delivery", g.serveNotification)
	mux.HandleFunc("POST /api/deliveries", g.createDeliveryHTTP(db))
	mux.HandleFunc("GET /api/deliveries", g.deliverySnapshotHTTP(db))
	mux.HandleFunc("GET /api/deliveries/history", g.deliveryHistoryHTTP(db))
	mux.HandleFunc("GET /api/partners/me/offers", g.offerSnapshotHTTP(db))
	mux.HandleFunc("POST /api/partners/me/offers/accept", g.acceptOfferHTTP(db))
	mux.HandleFunc("GET /api/partners/me/availability", g.availabilityHTTP(db))
	mux.HandleFunc("PUT /api/partners/me/availability", g.availabilityHTTP(db))
	authProxy := g.mobileAuthProxy
	if authProxy == nil {
		authProxy = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "mobile authentication service unavailable", http.StatusServiceUnavailable)
		})
	}
	mux.Handle("POST /api/mobile/auth/start", authProxy)
	mux.Handle("POST /api/mobile/auth/verify", authProxy)
	mux.Handle("POST /api/mobile/auth/logout", authProxy)
	mux.HandleFunc("POST /api/mobile/ws-ticket", g.createWebSocketTicket)
	mux.Handle("GET /api/profiles/me", authProxy)
	mux.Handle("PUT /api/profiles/me", authProxy)
	locationProxy := g.locationServiceProxy
	if locationProxy == nil {
		locationProxy = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "location service unavailable", http.StatusServiceUnavailable)
		})
	}
	mux.Handle("POST /api/partners/me/location", locationProxy)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if _, allowed := g.origins[origin]; !allowed {
				http.Error(w, "origin is not allowed", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Vary", "Origin")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

type notificationRequest struct {
	ConnectionID string          `json:"connectionId"`
	UserID       string          `json:"userId"`
	Message      json.RawMessage `json:"message"`
}

func (g *gateway) serveNotification(w http.ResponseWriter, r *http.Request) {
	if g.authOffLocalMode {
		// The unauthenticated callback is available only in the local test mode.
	} else if g.requireNotificationMTLS {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			http.Error(w, "verified notification service certificate required", http.StatusUnauthorized)
			return
		}
		if g.notificationClientDNSName != "" {
			if err := r.TLS.PeerCertificates[0].VerifyHostname(g.notificationClientDNSName); err != nil {
				http.Error(w, "notification service certificate identity is invalid", http.StatusUnauthorized)
				return
			}
		}
	} else if !hasBearerToken(r.Header.Get("Authorization"), g.notificationServiceToken) {
		http.Error(w, "notification service authentication required", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request notificationRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid notification request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain exactly one JSON object", http.StatusBadRequest)
		return
	}
	if _, err := uuid.Parse(request.ConnectionID); err != nil {
		http.Error(w, "connectionId must be a UUID", http.StatusBadRequest)
		return
	}
	if _, err := uuid.Parse(request.UserID); err != nil {
		http.Error(w, "userId must be a UUID", http.StatusBadRequest)
		return
	}
	if len(request.Message) == 0 || !json.Valid(request.Message) {
		http.Error(w, "message must be valid JSON", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	records, err := g.registry.FindByUser(ctx, request.UserID)
	if err != nil {
		log.Printf("lookup notification connection in Redis: %v", err)
		http.Error(w, "connection lookup failed", http.StatusServiceUnavailable)
		return
	}
	owned := false
	for _, record := range records {
		if record.ConnectionID == request.ConnectionID &&
			record.UserID == request.UserID && record.GatewayURL == g.instanceURL {
			owned = true
			break
		}
	}
	if !owned {
		http.Error(w, "connection is not owned by this gateway", http.StatusNotFound)
		return
	}
	// Queued offers can arrive after a driver went unavailable. Fail closed for
	// offers only; assignment and delivery progress notifications must still pass.
	var event struct {
EventType string `json:"eventType"`
EventTypeSnake string `json:"event_type"`
Type string `json:"type"`
	}
	_ = json.Unmarshal(request.Message, &event)
	if event.EventType == "OfferSentToPartner" || event.EventTypeSnake == "OfferSentToPartner" || event.Type == "offer.sent" {
if g.matchingAvailability == nil {
log.Printf("discarding offer notification: matching availability client unavailable")
w.WriteHeader(http.StatusAccepted)
return
}
status, body, err := g.matchingAvailability.Availability(ctx, request.UserID, nil)
var availability struct { IsAvailable bool `json:"isAvailable"` }
if err != nil || status != http.StatusOK || json.Unmarshal(body, &availability) != nil {
// Do not retry an offer here: the notification consumer processes Kafka
// records serially, so retrying could block unrelated delivery progress.
log.Printf("discarding offer notification: availability could not be confirmed (status=%d)", status)
w.WriteHeader(http.StatusAccepted)
return
}
if !availability.IsAvailable {
w.WriteHeader(http.StatusAccepted)
return
}
	}
	g.mu.Lock()
	socket := g.connections[request.ConnectionID]
	g.mu.Unlock()
	if socket == nil {
		http.Error(w, "connection is no longer active", http.StatusGone)
		return
	}
	g.writeMu.Lock()
	err = socket.WriteMessage(websocket.TextMessage, request.Message)
	g.writeMu.Unlock()
	if err != nil {
		log.Printf("write notification to connection %s: %v", request.ConnectionID, err)
		http.Error(w, "notification delivery failed", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func hasBearerToken(header, expected string) bool {
	const prefix = "Bearer "
	if expected == "" || !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return len(provided) == len(expected) &&
		subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func (g *gateway) serveWebSocket(w http.ResponseWriter, r *http.Request) {
	var currentIdentity identity
	if g.authOffLocalMode {
		currentIdentity = identity{
			UserID: g.localTestUserID, DeviceSessionID: "local-test-session",
		}
	} else if ticket := webSocketTicketFromProtocols(r.Header.Get("Sec-WebSocket-Protocol")); ticket != "" {
		var err error
		currentIdentity, err = g.consumeWebSocketTicket(r.Context(), ticket)
		if err != nil {
			if errors.Is(err, errInvalidWebSocketTicket) {
				http.Error(w, "invalid or expired websocket ticket", http.StatusUnauthorized)
				return
			}
			log.Printf("consume websocket ticket: %v", err)
			http.Error(w, "websocket authentication unavailable", http.StatusServiceUnavailable)
			return
		}
	} else {
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			http.Error(w, "bearer token required", http.StatusUnauthorized)
			return
		}
		authCtx, cancelAuth := context.WithTimeout(r.Context(), 3*time.Second)
		var err error
		currentIdentity, err = g.authenticator.Authenticate(authCtx, token)
		cancelAuth()
		if err != nil {
			if !errors.Is(err, errInvalidToken) {
				log.Printf("authenticate websocket connection: %v", err)
				http.Error(w, "authentication service unavailable", http.StatusServiceUnavailable)
				return
			}
			http.Error(w, "invalid or expired access token", http.StatusUnauthorized)
			return
		}
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:   1024,
		WriteBufferSize:  1024,
		HandshakeTimeout: 10 * time.Second,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return true
			}
			_, allowed := g.origins[origin]
			return allowed
		},
	}
	socket, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	record := connectionRecord{
		ConnectionID: uuid.NewString(), UserID: currentIdentity.UserID, DeviceSessionID: currentIdentity.DeviceSessionID,
		GatewayURL:  g.instanceURL,
		ConnectedAt: now, LastSeenAt: now,
	}
	registerCtx, cancelRegister := context.WithTimeout(context.Background(), 3*time.Second)
	err = g.registry.Register(registerCtx, record, connectionTTL)
	cancelRegister()
	if err != nil {
		log.Printf("register websocket connection %s in Redis: %v", record.ConnectionID, err)
		_ = socket.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "connection registry unavailable"),
			time.Now().Add(time.Second))
		_ = socket.Close()
		return
	}
	g.addConnection(record.ConnectionID, socket)
	defer func() {
		g.removeConnection(record.ConnectionID)
		removeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := g.registry.Remove(removeCtx, record); err != nil {
			log.Printf("remove websocket connection %s from Redis: %v", record.ConnectionID, err)
		}
		_ = socket.Close()
	}()

	socket.SetReadLimit(maxMessageSize)
	_ = socket.SetReadDeadline(time.Now().Add(pongTimeout))
	socket.SetPongHandler(func(string) error {
		now := time.Now().UTC()
		record.LastSeenAt = now
		if err := socket.SetReadDeadline(now.Add(pongTimeout)); err != nil {
			return err
		}
		refreshCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if !g.authOffLocalMode {
			if err := g.authenticator.ValidateSession(refreshCtx, currentIdentity); err != nil {
				if errors.Is(err, errInvalidToken) {
					_ = socket.WriteControl(websocket.CloseMessage,
						websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "mobile session revoked or expired"),
						time.Now().Add(time.Second))
					return err
				}
				log.Printf("revalidate mobile session for connection %s: %v", record.ConnectionID, err)
				return fmt.Errorf("revalidate mobile session: %w", err)
			}
		}
		if err := g.registry.Refresh(refreshCtx, record, connectionTTL); err != nil {
			log.Printf("refresh websocket connection %s in Redis: %v", record.ConnectionID, err)
			return err
		}
		return nil
	})
	if err := socket.WriteJSON(map[string]string{
		"type": "connection.established", "connection_id": record.ConnectionID,
	}); err != nil {
		return
	}

	writeDone := make(chan struct{})
	stopWriter := make(chan struct{})
	go func() {
		defer close(writeDone)
		ticker := time.NewTicker(pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopWriter:
				return
			case <-ticker.C:
				if err := socket.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					return
				}
			}
		}
	}()
	for {
		messageType, message, err := socket.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("websocket connection %s closed unexpectedly: %v", record.ConnectionID, err)
			}
			break
		}
		if messageType == websocket.TextMessage {
			if err := g.handleMobileMessage(r.Context(), socket, currentIdentity, message); err != nil {
				log.Printf("handle websocket message for connection %s: %v", record.ConnectionID, err)
				break
			}
		}
	}
	close(stopWriter)
	_ = socket.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	_ = socket.Close()
	<-writeDone
}

type mobileMessage struct {
	Type    string          `json:"type"`
	Request json.RawMessage `json:"request"`
}

type deliveryCreatedMessage struct {
	Type       string `json:"type"`
	DeliveryID string `json:"delivery_id"`
	Status     string `json:"status"`
}

type deliveryMilestoneMessage struct {
	Type       string `json:"type"`
	DeliveryID string `json:"delivery_id"`
}

type deliveryMilestoneReportedMessage struct {
	Type       string `json:"type"`
	DeliveryID string `json:"delivery_id"`
	EventType  string `json:"event_type"`
	Status     string `json:"status"`
}

type mobileErrorMessage struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (g *gateway) handleMobileMessage(ctx context.Context, socket *websocket.Conn, current identity, payload []byte) error {
	var message mobileMessage
	if err := json.Unmarshal(payload, &message); err != nil {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "invalid_message", Message: "message must be a JSON object",
		})
	}
	if eventType, ok := deliveryMilestoneEventType(message.Type); ok {
		return g.handleDeliveryMilestone(ctx, socket, current, payload, eventType)
	}
	if message.Type != "delivery.request" {
		return nil
	}
	requestBody := bytes.TrimSpace(message.Request)
	if len(requestBody) == 0 || !json.Valid(requestBody) || requestBody[0] != '{' {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "invalid_delivery_request", Message: "request must be a JSON object",
		})
	}
	if g.deliveryService == nil {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
		})
	}
	requestCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, responseBody, err := g.deliveryService.CreateDelivery(requestCtx, current.UserID, requestBody)
	if err != nil {
		log.Printf("call delivery service for user %s: %v", current.UserID, err)
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
		})
	}
	if status != http.StatusCreated {
		if status < http.StatusBadRequest || status >= http.StatusInternalServerError {
			log.Printf("delivery service returned unexpected status %d", status)
			return g.writeMobileMessage(socket, mobileErrorMessage{
				Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
			})
		}
		var serviceError struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(responseBody, &serviceError); err != nil || serviceError.Error == "" {
			serviceError.Error = "delivery request was rejected"
		}
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "delivery_request_rejected", Message: serviceError.Error,
		})
	}
	var created struct {
		DeliveryID string `json:"delivery_id"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(responseBody, &created); err != nil || created.DeliveryID == "" || created.Status == "" {
		log.Printf("delivery service returned invalid successful response")
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service returned an invalid response",
		})
	}
	return g.writeMobileMessage(socket, deliveryCreatedMessage{
		Type: "delivery.created", DeliveryID: created.DeliveryID, Status: created.Status,
	})
}

func deliveryMilestoneEventType(messageType string) (string, bool) {
	switch messageType {
	case "delivery.arrived_pickup":
		return "PartnerArrivedAtPickup", true
	case "delivery.arrived_dropoff":
		return "PartnerArrivedAtDropoff", true
	case "delivery.pickedup", "delivery.picked_up":
		return "ItemPickedUp", true
	case "delivery.delivered":
		return "ItemDelivered", true
	default:
		return "", false
	}
}

func (g *gateway) handleDeliveryMilestone(
	ctx context.Context,
	socket *websocket.Conn,
	current identity,
	payload []byte,
	eventType string,
) error {
	var message deliveryMilestoneMessage
	if err := json.Unmarshal(payload, &message); err != nil {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "invalid_message", Message: "message must be a JSON object",
		})
	}
	deliveryID, err := uuid.Parse(strings.TrimSpace(message.DeliveryID))
	if err != nil {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "invalid_delivery_id", Message: "delivery_id must be a valid UUID",
		})
	}
	if g.deliveryService == nil {
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
		})
	}
	requestCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, responseBody, err := g.deliveryService.ReportMilestone(
		requestCtx, current.UserID, deliveryID.String(), eventType,
	)
	if err != nil {
		log.Printf("report delivery milestone for partner %s: %v", current.UserID, err)
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
		})
	}
	if status != http.StatusOK {
		if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
			var serviceError struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(responseBody, &serviceError); err != nil || serviceError.Error == "" {
				serviceError.Error = "delivery milestone was rejected"
			}
			return g.writeMobileMessage(socket, mobileErrorMessage{
				Type: "error", Code: "milestone_rejected", Message: serviceError.Error,
			})
		}
		log.Printf("delivery service returned unexpected milestone status %d", status)
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service is unavailable",
		})
	}
	var result struct {
		DeliveryID string `json:"delivery_id"`
		EventType  string `json:"event_type"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil ||
		result.DeliveryID != deliveryID.String() || result.EventType != eventType || result.Status == "" {
		log.Printf("delivery service returned invalid milestone response")
		return g.writeMobileMessage(socket, mobileErrorMessage{
			Type: "error", Code: "service_unavailable", Message: "delivery service returned an invalid response",
		})
	}
	return g.writeMobileMessage(socket, deliveryMilestoneReportedMessage{
		Type: "delivery.milestone.updated", DeliveryID: result.DeliveryID,
		EventType: result.EventType, Status: result.Status,
	})
}

func (g *gateway) writeMobileMessage(socket *websocket.Conn, message any) error {
	g.writeMu.Lock()
	defer g.writeMu.Unlock()
	return socket.WriteJSON(message)
}

func (g *gateway) addConnection(id string, socket *websocket.Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.connections[id] = socket
}

func (g *gateway) removeConnection(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.connections, id)
}

func (g *gateway) closeConnections() {
	g.mu.Lock()
	sockets := make([]*websocket.Conn, 0, len(g.connections))
	for _, socket := range g.connections {
		sockets = append(sockets, socket)
	}
	g.mu.Unlock()
	for _, socket := range sockets {
		_ = socket.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseGoingAway, "gateway shutting down"),
			time.Now().Add(time.Second))
		_ = socket.Close()
	}
}

func bearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func notificationTLSConfig(cfg settings) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(cfg.certFile, cfg.keyFile)
	if err != nil {
		return nil, fmt.Errorf("load gateway TLS certificate and key: %w", err)
	}
	if !cfg.internalMTLSEnabled {
		return &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{certificate},
			ClientAuth:   tls.NoClientCert,
		}, nil
	}
	caPEM, err := os.ReadFile(cfg.notificationCAFile)
	if err != nil {
		return nil, fmt.Errorf("read notification service CA file: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("notification service CA file contains no valid certificates")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{certificate},
		ClientCAs:    clientCAs,
		ClientAuth:   tls.VerifyClientCertIfGiven,
	}, nil
}

var errInvalidToken = errors.New("invalid or expired access token")

func main() {
	cfg, err := loadSettings()
	if err != nil {
		log.Fatal(err)
	}
	tlsConfig, err := notificationTLSConfig(cfg)
	if err != nil {
		log.Fatal(err)
	}
	deliveryClient, err := newDeliveryHTTPClient(cfg)
	if err != nil {
		log.Fatal(err)
	}
	matchingClient, err := newMatchingOfferHTTPClient(cfg)
	if err != nil {
		log.Fatal(err)
	}
	mobileAuthProxy, err := newMobileAuthProxy(cfg.mobileAuthServiceURL)
	if err != nil {
		log.Fatal(err)
	}
	locationServiceProxy, err := newLocationServiceProxy(cfg.locationServiceURL)
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := sql.Open("pgx", cfg.databaseURL)
	if err != nil {
		log.Fatalf("open PostgreSQL connection: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	redisOptions, err := redis.ParseURL(cfg.redisURL)
	if err != nil {
		log.Fatalf("parse REDIS_URL: %v", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	startupCtx, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	if err := db.PingContext(startupCtx); err != nil {
		cancelStartup()
		log.Fatalf("connect to PostgreSQL: %v", err)
	}
	if err := redisClient.Ping(startupCtx).Err(); err != nil {
		cancelStartup()
		log.Fatalf("connect to Redis: %v", err)
	}
	cancelStartup()

	registry := redisRegistry{client: redisClient, prefix: cfg.redisPrefix, instanceURL: strings.TrimRight(cfg.gatewayInstanceURL, "/")}
	gateway := newGateway(postgresAuthenticator{db: db}, registry, cfg.allowedOrigins,
		cfg.gatewayInstanceURL, cfg.notificationClientDNSName)
	gateway.requireNotificationMTLS = cfg.internalMTLSEnabled
	gateway.notificationServiceToken = cfg.notificationServiceToken
	gateway.authOffLocalMode = cfg.authOffLocalMode
	gateway.localTestUserID = cfg.localTestUserID
	gateway.deliveryService = deliveryClient
	gateway.matchingOffers = matchingClient
gateway.matchingAvailability = matchingClient
	gateway.mobileAuthProxy = mobileAuthProxy
	gateway.locationServiceProxy = locationServiceProxy
	server := &http.Server{
		Addr: cfg.listenAddress, Handler: gateway.routes(db, redisClient),
		ReadHeaderTimeout: 5 * time.Second, TLSConfig: tlsConfig,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServeTLS(cfg.certFile, cfg.keyFile)
	}()
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve websocket gateway: %v", err)
		}
	case <-ctx.Done():
		gateway.closeConnections()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful gateway shutdown: %v", err)
			if closeErr := server.Close(); closeErr != nil {
				log.Printf("force gateway shutdown: %v", closeErr)
			}
		}
		if err := <-serverErrors; !errors.Is(err, http.ErrServerClosed) {
			log.Printf("websocket gateway stopped with error: %v", err)
		}
	}
}
