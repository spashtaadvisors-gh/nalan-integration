package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type settings struct {
	databaseURL    string
	listenAddress  string
	environment    string
	smsProviderURL string
	smsBearerToken string
	otpPepper      string
	sessionTTL     time.Duration
}

func loadSettings() (settings, error) {
	cfg := settings{
		databaseURL:    strings.TrimSpace(os.Getenv("DATABASE_URL")),
		listenAddress:  envOrDefault("LISTEN_ADDR", ":8080"),
		environment:    strings.ToLower(envOrDefault("APP_ENV", "production")),
		smsProviderURL: strings.TrimSpace(os.Getenv("SMS_PROVIDER_URL")),
		smsBearerToken: strings.TrimSpace(os.Getenv("SMS_PROVIDER_BEARER_TOKEN")),
		otpPepper:      os.Getenv("OTP_PEPPER"),
		sessionTTL:     30 * 24 * time.Hour,
	}
	if cfg.databaseURL == "" {
		return settings{}, errors.New("DATABASE_URL is required")
	}
	if cfg.environment != "development" && cfg.environment != "production" {
		return settings{}, errors.New("APP_ENV must be development or production")
	}
	if cfg.environment == "production" {
		providerURL, err := url.Parse(cfg.smsProviderURL)
		if err != nil || providerURL.Scheme != "https" || providerURL.Host == "" ||
			providerURL.User != nil || providerURL.RawQuery != "" || providerURL.Fragment != "" {
			return settings{}, errors.New("SMS_PROVIDER_URL must be an HTTPS URL in production")
		}
		if cfg.smsBearerToken == "" {
			return settings{}, errors.New("SMS_PROVIDER_BEARER_TOKEN is required in production")
		}
		if len(cfg.otpPepper) < 32 {
			return settings{}, errors.New("OTP_PEPPER must contain at least 32 characters in production")
		}
	} else if cfg.otpPepper == "" {
		cfg.otpPepper = "routerunner-development-otp-pepper"
	}
	if configured := strings.TrimSpace(os.Getenv("MOBILE_SESSION_TTL")); configured != "" {
		ttl, err := time.ParseDuration(configured)
		if err != nil || ttl <= 0 {
			return settings{}, errors.New("MOBILE_SESSION_TTL must be a positive Go duration")
		}
		cfg.sessionTTL = ttl
	}
	return cfg, nil
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

type service struct {
	db       *sql.DB
	settings settings
	client   *http.Client
}

func newService(db *sql.DB, cfg settings) *service {
	return &service{
		db:       db,
		settings: cfg,
		client:   &http.Client{Timeout: 5 * time.Second},
	}
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/mobile/auth/start", s.startAuth)
	mux.HandleFunc("POST /api/mobile/auth/verify", s.verifyAuth)
	mux.HandleFunc("POST /api/mobile/auth/logout", s.logout)
	mux.HandleFunc("GET /api/profiles/me", s.getProfile)
	mux.HandleFunc("PUT /api/profiles/me", s.updateProfile)
	return mux
}

func (s *service) health(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func main() {
	cfg, err := loadSettings()
	if err != nil {
		log.Fatal(err)
	}
	db, err := sql.Open("pgx", cfg.databaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := db.PingContext(ctx); err != nil {
		cancel()
		log.Fatalf("connect to database: %v", err)
	}
	cancel()

	app := newService(db, cfg)
	cleanupCtx, cancelCleanup := context.WithCancel(context.Background())
	defer cancelCleanup()
	go app.cleanupChallenges(cleanupCtx)
	server := &http.Server{
		Addr:              cfg.listenAddress,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("shut down HTTP server: %v", err)
		}
	}()
	log.Printf("mobile auth service listening on %s (%s)", cfg.listenAddress, cfg.environment)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve HTTP: %v", err)
	}
}

func (s *service) cleanupChallenges(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := s.db.ExecContext(cleanupCtx, `
			DELETE FROM mobile_auth_challenges
			WHERE created_at < NOW() - INTERVAL '24 hours'
		`)
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("clean up old mobile auth challenges: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func parseClientIP(remoteAddr string) (string, error) {
	if ip := net.ParseIP(strings.Trim(remoteAddr, "[]")); ip != nil {
		return ip.String(), nil
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return "", fmt.Errorf("parse remote address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", errors.New("remote address is not an IP")
	}
	return ip.String(), nil
}

func requestClientIP(r *http.Request) (string, error) {
	forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if forwarded != "" {
		if strings.Contains(forwarded, ",") {
			return "", errors.New("forwarded address must contain one IP")
		}
		return parseClientIP(forwarded)
	}
	return parseClientIP(r.RemoteAddr)
}
