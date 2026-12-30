package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type settings struct {
	databaseURL           string
	eventGridWebhookToken string
	listenAddress         string
	serverCertificateFile string
	serverKeyFile         string
	appEnvironment        string
	adminURL              string
	smtpHost              string
	smtpPort              string
	smtpUsername          string
	smtpPassword          string
	smtpFrom              string
}

func loadSettings() (settings, error) {
	value := settings{
		databaseURL:           os.Getenv("DATABASE_URL"),
		eventGridWebhookToken: strings.TrimSpace(os.Getenv("EVENT_GRID_WEBHOOK_TOKEN")),
		listenAddress:         envOrDefault("LISTEN_ADDR", ":8443"),
		serverCertificateFile: "/run/secrets/tls-cert",
		serverKeyFile:         "/run/secrets/tls-key",
		appEnvironment:        envOrDefault("APP_ENV", "development"),
		adminURL:              envOrDefault("ADMIN_URL", "http://localhost:8446/admin"),
		smtpHost:              strings.TrimSpace(os.Getenv("SMTP_HOST")),
		smtpPort:              envOrDefault("SMTP_PORT", "587"),
		smtpUsername:          os.Getenv("SMTP_USERNAME"),
		smtpPassword:          os.Getenv("SMTP_PASSWORD"),
		smtpFrom:              envOrDefault("SMTP_FROM", "no-reply@routerunner.local"),
	}
	for name, configured := range map[string]string{
		"DATABASE_URL":             value.databaseURL,
		"EVENT_GRID_WEBHOOK_TOKEN": value.eventGridWebhookToken,
	} {
		if strings.TrimSpace(configured) == "" {
			return settings{}, fmt.Errorf("%s is required", name)
		}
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
	switch {
	case strings.HasPrefix(databaseURL, "postgresql+asyncpg://"):
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql+asyncpg://")
	case strings.HasPrefix(databaseURL, "postgresql://"):
		return "postgres://" + strings.TrimPrefix(databaseURL, "postgresql://")
	default:
		return databaseURL
	}
}

func newServerTLSConfig(value settings) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(value.serverCertificateFile, value.serverKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load matching service TLS certificate and key: %w", err)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{certificate},
	}, nil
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
		return fmt.Errorf("get database connection pool: %w", err)
	}
	defer sqlDatabase.Close()

	tlsConfig, err := newServerTLSConfig(value)
	if err != nil {
		return err
	}
	service := matchingService{
		db: database, config: value,
		notifier: newAssignmentNotifier(database, value),
	}
	server := &http.Server{
		Addr:              value.listenAddress,
		Handler:           newRouter(api{db: database, eventHandler: service.handleEventGrid}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		TLSConfig:         tlsConfig,
	}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	workerErrors := make(chan error, 1)
	go func() { workerErrors <- service.runRetryWorker(workerCtx) }()
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("matching API listening with TLS on %s", value.listenAddress)
		if err := server.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- fmt.Errorf("serve matching API: %w", err)
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-workerErrors:
		if ctx.Err() == nil && err != nil {
			runErr = fmt.Errorf("matching retry worker stopped: %w", err)
		}
	case err := <-serverErrors:
		runErr = err
	}
	cancelWorkers()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("matching API shutdown failed: %v", err)
	}
	return runErr
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
