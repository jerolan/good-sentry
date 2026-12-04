// Command goodsentry runs the GoodSentry portal or migrates its PostgreSQL database.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jerolan/good-sentry/internal/portal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := "serve"
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 || (command != "serve" && command != "migrate") {
		return errors.New("usage: goodsentry [serve|migrate]")
	}

	storage := portal.StorageMode(os.Getenv("GOODSENTRY_STORAGE"))
	if storage != portal.StorageNative && storage != portal.StorageGlitchTipV7 {
		return errors.New("GOODSENTRY_STORAGE must be empty or glitchtip-v7")
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("invalid PostgreSQL configuration")
	}
	defer db.Close()

	checkSchema := portal.CheckSchema
	if storage == portal.StorageGlitchTipV7 {
		checkSchema = portal.CheckGlitchTipV7Schema
	}

	if command == "migrate" {
		migrationCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if storage == portal.StorageGlitchTipV7 {
			if err := checkSchema(migrationCtx, db); err != nil {
				return errors.New("GlitchTip v7.0.0 schema is unavailable; migrate it with GlitchTip")
			}
			log.Print("GlitchTip v7.0.0 schema verified")
			return nil
		}
		if err := portal.Migrate(migrationCtx, db); err != nil {
			return errors.New("PostgreSQL migration failed")
		}
		log.Print("PostgreSQL migrations applied")
		return nil
	}

	publicURL, err := url.Parse(os.Getenv("PUBLIC_URL"))
	if err != nil || publicURL.Hostname() == "" || publicURL.User != nil ||
		(publicURL.Scheme != "http" && publicURL.Scheme != "https") ||
		strings.TrimSuffix(publicURL.Path, "/") != "" || publicURL.RawQuery != "" ||
		publicURL.ForceQuery || publicURL.Fragment != "" {
		return errors.New("PUBLIC_URL must be an absolute HTTP or HTTPS origin")
	}
	user, password := os.Getenv("PORTAL_USER"), os.Getenv("PORTAL_PASSWORD")
	if user == "" || strings.Contains(user, ":") || password == "" {
		return errors.New("PORTAL_USER without a colon and PORTAL_PASSWORD are required")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return errors.New("PORT must be between 1 and 65535")
	}

	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = checkSchema(startupCtx, db)
	cancel()
	if err != nil {
		return errors.New("PostgreSQL schema is unavailable; check DATABASE_URL and run goodsentry migrate")
	}

	loginTransport := portal.LoginTransport{
		RailwayEdge: os.Getenv("RAILWAY_REPLICA_ID") != "" && os.Getenv("RAILWAY_TCP_PROXY_PORT") == "",
	}
	for _, value := range strings.Split(os.Getenv("GOODSENTRY_SIGNIN_PROXY_CIDRS"), ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return errors.New("GOODSENTRY_SIGNIN_PROXY_CIDRS must contain comma-separated network prefixes")
		}
		loginTransport.ProxyCIDRs = append(loginTransport.ProxyCIDRs, prefix)
	}
	otlpLogs := portal.OTLPLogConfig{
		Disabled: !glitchTipEnvBool("GLITCHTIP_ENABLE_LOGS", true),
		Frozen:   glitchTipEnvBool("MAINTENANCE_EVENT_FREEZE", false),
	}
	scrubPolicy, err := portal.ParseEventScrubPolicy(os.Getenv("GLITCHTIP_PII_SCRUB_DEFAULT"))
	if err != nil {
		return errors.New("GLITCHTIP_PII_SCRUB_DEFAULT must contain a valid JSON scrubbing policy")
	}
	ingestLimits, err := portal.ParseIngestLimits(os.Getenv("DATA_UPLOAD_MAX_MEMORY_SIZE"), os.Getenv("GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE"))
	if err != nil {
		return err
	}
	var accounts portal.AccountConfig
	if storage == portal.StorageGlitchTipV7 {
		if enabled := strings.TrimSpace(os.Getenv("GOODSENTRY_ENABLE_USER_REGISTRATION")); enabled != "" {
			accounts.RegistrationEnabled, err = strconv.ParseBool(enabled)
			if err != nil {
				return errors.New("GOODSENTRY_ENABLE_USER_REGISTRATION must be true or false")
			}
		}
		if enabled := strings.TrimSpace(os.Getenv("ENABLE_ORGANIZATION_CREATION")); enabled != "" {
			accounts.OrganizationCreationEnabled, err = strconv.ParseBool(enabled)
			if err != nil {
				return errors.New("ENABLE_ORGANIZATION_CREATION must be true or false")
			}
		}
		if enabled := strings.TrimSpace(os.Getenv("EMAIL_INVITE_REQUIRE_VERIFICATION")); enabled != "" {
			accounts.InviteRequiresVerified, err = strconv.ParseBool(enabled)
			if err != nil {
				return errors.New("EMAIL_INVITE_REQUIRE_VERIFICATION must be true or false")
			}
		}
		accounts.Email.SigningSecret = os.Getenv("GOODSENTRY_GLITCHTIP_SECRET_KEY")
		accounts.Email.SMTP, err = portal.ParseAccountEmailSMTP(portal.AccountEmailSMTPSettings{
			URL: os.Getenv("EMAIL_URL"), Backend: os.Getenv("EMAIL_BACKEND"), Sender: os.Getenv("DEFAULT_FROM_EMAIL"),
			Enabled: os.Getenv("EMAIL_ENABLED"), Host: os.Getenv("EMAIL_HOST"), Port: os.Getenv("EMAIL_PORT"),
			Username: os.Getenv("EMAIL_HOST_USER"), Password: os.Getenv("EMAIL_HOST_PASSWORD"),
			UseTLS: os.Getenv("EMAIL_USE_TLS"), UseSSL: os.Getenv("EMAIL_USE_SSL"), Timeout: os.Getenv("EMAIL_TIMEOUT"),
		})
		if err != nil {
			return err
		}
		if accounts.Email.SMTP != nil && accounts.Email.SigningSecret == "" {
			return errors.New("SMTP email confirmation requires GOODSENTRY_GLITCHTIP_SECRET_KEY")
		}
	}
	var logArchiveDir string
	if strings.EqualFold(os.Getenv("GLITCHTIP_ENABLE_DUCKDB"), "true") {
		logArchiveDir = os.Getenv("GLITCHTIP_COLD_STORAGE_DIR")
	}
	var activeHTTP *portal.ActiveHTTPWorker
	if storage == portal.StorageGlitchTipV7 && glitchTipEnvBool("GLITCHTIP_ENABLE_UPTIME", true) && glitchTipEnvBool("GOODSENTRY_ENABLE_HTTP_UPTIME", false) {
		loopback := os.Getenv("GOODSENTRY_HTTP_UPTIME_LOOPBACK_ORIGIN")
		if loopback != "" {
			address, err := netip.ParseAddr(publicURL.Hostname())
			if err != nil || !address.IsLoopback() || os.Getenv("RAILWAY_REPLICA_ID") != "" {
				return errors.New("the HTTP uptime loopback origin requires a local non-Railway instance")
			}
		}
		worker, err := portal.NewActiveHTTPWorker(db, loopback)
		if err != nil {
			return errors.New("GOODSENTRY_HTTP_UPTIME_LOOPBACK_ORIGIN must be an HTTP loopback origin with a port")
		}
		activeHTTP = worker
	}
	sourceMapDir := os.Getenv("GOODSENTRY_SOURCE_MAP_BLOBS_DIR")
	sourceMapUploads := glitchTipEnvBool("GOODSENTRY_ENABLE_SOURCE_MAP_UPLOADS", false)
	if sourceMapUploads && (sourceMapDir == "" || storage != portal.StorageGlitchTipV7) {
		return errors.New("source-map uploads require glitchtip-v7 storage and GOODSENTRY_SOURCE_MAP_BLOBS_DIR")
	}
	handler := portal.New(db, *publicURL, user, password, storage, os.Getenv("GOODSENTRY_GLITCHTIP_OPERATOR_EMAIL"), loginTransport, scrubPolicy, ingestLimits, accounts, otlpLogs, logArchiveDir, sourceMapDir, sourceMapUploads, activeHTTP)
	server := &http.Server{
		Addr:              net.JoinHostPort("", port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}
	if storage == portal.StorageGlitchTipV7 {
		partitionCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		ensureSharedPartitions(partitionCtx, db)
		go maintainSharedPartitions(partitionCtx, db)
		go portal.RunIssueMergeWorker(partitionCtx, db)
		if glitchTipEnvBool("GLITCHTIP_ENABLE_UPTIME", true) {
			go monitorOverdueHeartbeats(partitionCtx, db)
			if activeHTTP != nil {
				go activeHTTP.Run(partitionCtx)
			}
		}
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()

	select {
	case err := <-done:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func maintainSharedPartitions(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ensureSharedPartitions(ctx, db)
		}
	}
}

func ensureSharedPartitions(ctx context.Context, db *pgxpool.Pool) {
	attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	days, weeks, err := portal.ReconcileGlitchTipLogPartitions(attempt, db, time.Now())
	if err != nil && ctx.Err() == nil {
		log.Printf("Maintain GlitchTip log partitions: %v", err)
	}
	if days+weeks != 0 {
		log.Printf("Created GlitchTip log partitions: %d daily and %d weekly", days, weeks)
	}

	uptimeAttempt, cancelUptime := context.WithTimeout(ctx, 10*time.Second)
	defer cancelUptime()
	checkWeeks, statWeeks, err := portal.ReconcileGlitchTipUptimePartitions(uptimeAttempt, db, time.Now())
	if err != nil && ctx.Err() == nil {
		log.Printf("Maintain GlitchTip uptime partitions: %v", err)
	}
	if checkWeeks+statWeeks != 0 {
		log.Printf("Created GlitchTip uptime partitions: %d check weeks and %d statistics weeks", checkWeeks, statWeeks)
	}
}

func monitorOverdueHeartbeats(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	previous := time.Now()
	var lastLog time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case tick := <-ticker.C:
			attempt, cancel := context.WithTimeout(ctx, time.Second)
			err := portal.RecordOverdueHeartbeats(attempt, db, previous, tick)
			cancel()
			if err == nil {
				previous = tick
			} else if ctx.Err() == nil && tick.Sub(lastLog) >= time.Minute {
				log.Printf("Record overdue heartbeat checks: %v", err)
				lastLog = tick
			}
		}
	}
}

func glitchTipEnvBool(name string, fallback bool) bool {
	value, found := os.LookupEnv(name)
	if !found {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "on", "ok", "y", "yes", "1":
		return true
	default:
		return false
	}
}
