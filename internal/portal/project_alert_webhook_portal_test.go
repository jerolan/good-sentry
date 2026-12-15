package portal

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestProjectAlertWebhookBrowserFixture serves the real portal routes with a
// transport limited to the controlled Compose receiver.
func TestProjectAlertWebhookBrowserFixture(t *testing.T) {
	if os.Getenv("GOODSENTRY_LOCAL_ALERT_BROWSER_FIXTURE") != "enabled" {
		t.Skip("requires the disposable browser webhook database and receiver")
	}

	publicURL, err := url.Parse(os.Getenv("PUBLIC_URL"))
	if err != nil || publicURL.Scheme != "http" || publicURL.Hostname() != "127.0.0.1" || publicURL.Port() == "" {
		t.Fatal("the browser alert fixture requires a loopback public URL")
	}
	database := os.Getenv("DATABASE_URL")
	dsn, err := url.Parse(database)
	if err != nil || dsn.Hostname() != "postgres" || dsn.Path != "/postgres" {
		t.Fatal("the browser alert fixture requires the disposable Compose database")
	}
	db, err := pgxpool.New(t.Context(), database)
	if err != nil {
		t.Fatal("the browser alert fixture could not connect to its disposable database")
	}
	defer db.Close()

	client := newProjectAlertWebhookClient()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client.Transport = replacementAlertReceiver{transport: transport}
	var prefixes []netip.Prefix
	for _, raw := range strings.Split(os.Getenv("GOODSENTRY_SIGNIN_PROXY_CIDRS"), ",") {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || !prefix.Addr().IsPrivate() {
			t.Fatal("the alert browser fixture requires known private proxy prefixes")
		}
		prefixes = append(prefixes, prefix)
	}
	limits, err := ParseIngestLimits(os.Getenv("DATA_UPLOAD_MAX_MEMORY_SIZE"), os.Getenv("GOODSENTRY_MAX_UNZIPPED_PAYLOAD_SIZE"))
	if err != nil {
		t.Fatal("could not configure the fixture SDK intake")
	}
	app := &portal{
		db: db, publicURL: *publicURL, sessions: newSessionRegistry(), alertWebhookClient: client,
		ingestLimits:   limits,
		loginTransport: LoginTransport{ProxyCIDRs: prefixes},
	}
	server := &http.Server{
		Addr: ":8000", Handler: app.routes("", EventScrubPolicy{}, AccountConfig{}, "", "", false),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if os.Getenv("GOODSENTRY_LOCAL_ALERT_FIXTURE_MODE") == "automatic" {
		go runProjectAlertWorker(ctx, db, *publicURL, client, nil)
	}
	go func() {
		<-ctx.Done()
		wait, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = server.Shutdown(wait)
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal("could not listen on the disposable browser fixture port")
	}
}
