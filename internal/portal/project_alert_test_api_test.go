package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type replacementAlertTestRule struct {
	ID         int64 `json:"id"`
	Recipients []struct {
		ID int64 `json:"id"`
	} `json:"alertRecipients"`
}

type replacementAlertReceiver struct {
	transport http.RoundTripper
}

func (receiver replacementAlertReceiver) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "http" || request.URL.Host != "alert-receiver:8090" ||
		(request.URL.Path != "/accepted" && request.URL.Path != "/unavailable") {
		return nil, errors.New("unexpected integration fixture destination")
	}
	return receiver.transport.RoundTrip(request)
}

func TestProjectAlertWebhookReplacementFixture(t *testing.T) {
	if os.Getenv("GOODSENTRY_LOCAL_ALERT_FIXTURE") != "enabled" {
		t.Skip("requires the disposable PostgreSQL and receiver from the replacement runner")
	}

	publicURL, err := url.Parse(os.Getenv("PUBLIC_URL"))
	if err != nil || publicURL.Scheme != "http" || publicURL.Hostname() != "127.0.0.1" || publicURL.Port() == "" {
		t.Fatal("the alert test fixture requires a loopback public URL")
	}
	database := os.Getenv("DATABASE_URL")
	dsn, err := url.Parse(database)
	if err != nil || dsn.Hostname() != "postgres" || dsn.Path != "/postgres" {
		t.Fatal("the alert test fixture requires the disposable Compose database")
	}
	db, err := pgxpool.New(t.Context(), database)
	if err != nil {
		t.Fatal("the alert test fixture could not connect to its disposable database")
	}
	defer db.Close()

	var fixture struct {
		Organization string                   `json:"org"`
		Writer       map[string]string        `json:"writer"`
		Reader       map[string]string        `json:"reader"`
		Outsider     map[string]string        `json:"outside"`
		Success      replacementAlertTestRule `json:"ok"`
		Unavailable  replacementAlertTestRule `json:"fail"`
		Email        replacementAlertTestRule `json:"email"`
		WithIssue    struct {
			Slug  string                   `json:"slug"`
			Rule  replacementAlertTestRule `json:"rule"`
			Batch replacementAlertTestRule `json:"batch"`
		} `json:"withIssue"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&fixture); err != nil || len(fixture.Success.Recipients) != 1 ||
		len(fixture.Unavailable.Recipients) != 1 || len(fixture.Email.Recipients) != 1 ||
		fixture.WithIssue.Slug == "" || len(fixture.WithIssue.Rule.Recipients) != 1 {
		t.Fatal("could not read the synthetic project alert fixture")
	}

	client := newProjectAlertWebhookClient()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client.Transport = replacementAlertReceiver{transport: transport}
	app := &portal{db: db, publicURL: *publicURL, sessions: newSessionRegistry(), alertWebhookClient: client}
	mux := http.NewServeMux()
	mux.Handle("POST "+projectAlertTestPath, http.NewCrossOriginProtection().Handler(http.HandlerFunc(app.testProjectAlertAPI)))
	pathFor := func(project string, rule replacementAlertTestRule, recipient *int64) string {
		path := fmt.Sprintf("/api/0/projects/%s/%s/alerts/%d/test/",
			fixture.Organization, project, rule.ID)
		if recipient != nil {
			path += "?recipient_id=" + strconv.FormatInt(*recipient, 10)
		}
		return path
	}
	request := func(headers map[string]string, path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, publicURL.String()+path, nil)
		req.RemoteAddr = "127.0.0.1:6000"
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		reply := httptest.NewRecorder()
		mux.ServeHTTP(reply, req)
		if reply.Code != status {
			t.Fatalf("alert test returned HTTP %d, expected %d", reply.Code, status)
		}
		return reply
	}
	assertResult := func(reply *httptest.ResponseRecorder, kind, status string) {
		t.Helper()
		var results []projectAlertTestResult
		if err := json.NewDecoder(reply.Body).Decode(&results); err != nil || len(results) != 1 ||
			results[0].RecipientType != kind || results[0].Status != status || results[0].Message != nil {
			t.Fatalf("unexpected alert test result for %s", kind)
		}
	}

	path := pathFor("disposable-alert-receiver", fixture.Success, &fixture.Success.Recipients[0].ID)
	request(fixture.Reader, path, http.StatusForbidden)
	request(fixture.Outsider, path, http.StatusNotFound)
	absent := request(fixture.Writer, pathFor("disposable-alert-receiver", fixture.Success, &fixture.Unavailable.Recipients[0].ID), http.StatusOK)
	if absent.Body.String() != "[]\n" {
		t.Fatal("a recipient from a different rule should yield an empty test result")
	}
	assertResult(request(fixture.Writer, path, http.StatusOK), "webhook", "sent")
	assertResult(request(fixture.Writer, pathFor("disposable-alert-receiver", fixture.Unavailable, nil), http.StatusOK), "webhook", "sent")
	assertResult(request(fixture.Writer, pathFor("disposable-alert-receiver", fixture.Email, nil), http.StatusOK), "email", "skipped")
	issuePath := pathFor(fixture.WithIssue.Slug, fixture.WithIssue.Rule, &fixture.WithIssue.Rule.Recipients[0].ID)
	request(fixture.Reader, issuePath, http.StatusForbidden)
	request(fixture.Outsider, issuePath, http.StatusNotFound)
	request(fixture.Writer, pathFor(fixture.WithIssue.Slug, fixture.Success, nil), http.StatusNotFound)
	assertResult(request(fixture.Writer, issuePath, http.StatusOK), "webhook", "sent")
	batch := fixture.WithIssue.Batch
	if len(batch.Recipients) != 3 {
		t.Fatal("expected a mixed rule with three destinations")
	}
	batchPath := pathFor(fixture.WithIssue.Slug, batch, nil)
	request(fixture.Reader, batchPath, http.StatusForbidden)
	request(fixture.Outsider, batchPath, http.StatusNotFound)
	reply := request(fixture.Writer, batchPath, http.StatusOK)
	var results []projectAlertTestResult
	if err := json.NewDecoder(reply.Body).Decode(&results); err != nil || len(results) != 3 {
		t.Fatal("expected one test result per destination")
	}
	for i, kind := range []string{"webhook", "email", "webhook"} {
		want := "sent"
		if kind == "email" {
			want = "skipped"
		}
		if results[i].RecipientType != kind || results[i].Status != want || results[i].Message != nil {
			t.Fatalf("unexpected result at index %d", i)
		}
	}
	assertResult(request(fixture.Writer, pathFor(fixture.WithIssue.Slug, batch, &batch.Recipients[2].ID), http.StatusOK), "webhook", "sent")
}
