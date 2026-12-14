// Command reference-fixture sends a single synthetic exception over a test DSN.
package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

func main() {
	log.SetFlags(0)
	if err := run(os.Getenv("SENTRY_DSN")); err != nil {
		log.Fatal(err)
	}
}

func run(dsn string) error {
	destination, err := url.Parse(dsn)
	if err != nil || destination.Scheme != "http" || destination.Hostname() != "127.0.0.1" ||
		destination.Port() == "" || destination.User == nil || destination.User.Username() == "" {
		return errors.New("SENTRY_DSN must be an explicit HTTP 127.0.0.1 test DSN with a port and client key")
	}

	transport := &receiptTransport{RoundTripper: &http.Transport{}}
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	environment := os.Getenv("SENTRY_ENVIRONMENT")
	if environment == "" {
		environment = "reference-test"
	}
	release := os.Getenv("GOODSENTRY_FIXTURE_RELEASE")
	if release == "" {
		release = "goodsentry-reference-fixture@1"
	}
	omitRelease := os.Getenv("GOODSENTRY_FIXTURE_NO_RELEASE") == "1"
	retryID := os.Getenv("GOODSENTRY_FIXTURE_EVENT_ID")
	if retryID != "" {
		if _, err := hex.DecodeString(retryID); err != nil || len(retryID) != 32 {
			return errors.New("GOODSENTRY_FIXTURE_EVENT_ID must be a 32-character hex event ID")
		}
	}
	customTags := make(map[string]string)
	if raw := os.Getenv("GOODSENTRY_FIXTURE_TAGS"); raw != "" {
		if json.Unmarshal([]byte(raw), &customTags) != nil || customTags == nil {
			return errors.New("GOODSENTRY_FIXTURE_TAGS must be a JSON object of tag strings")
		}
	}
	if feature := os.Getenv("GOODSENTRY_FIXTURE_FEATURE_TAG"); feature != "" {
		customTags["parity_feature"] = feature
	}
	frameProbe := os.Getenv("GOODSENTRY_FIXTURE_FRAME_PROBE")
	searchFile := os.Getenv("GOODSENTRY_FIXTURE_SEARCH_FILE")
	if err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: environment,
		Release:     release,
		ServerName:  "synthetic-backend",
		HTTPClient:  client,
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			if requestURL := os.Getenv("GOODSENTRY_FIXTURE_REQUEST_URL"); requestURL != "" {
				event.Request = &sentry.Request{URL: requestURL, Method: "GET"}
			}
			if transaction := os.Getenv("GOODSENTRY_FIXTURE_TRANSACTION"); transaction != "" {
				event.Transaction = transaction
			}
			if frameProbe != "" && len(event.Exception) > 0 {
				trace := event.Exception[len(event.Exception)-1].Stacktrace
				if trace != nil && len(trace.Frames) > 0 {
					last := &trace.Frames[len(trace.Frames)-1]
					last.Function = "fixtureStackSymbol " + frameProbe
					last.Filename = "fixture/frames/" + frameProbe
					last.Module = "fixture/module/" + frameProbe
					last.Lineno = 731
					last.InApp = true
				}
			}
			if searchFile != "" && len(event.Exception) > 0 {
				trace := event.Exception[len(event.Exception)-1].Stacktrace
				if trace != nil && len(trace.Frames) > 1 {
					trace.Frames[len(trace.Frames)-2].Filename = searchFile
				}
			}
			if os.Getenv("GOODSENTRY_FIXTURE_WARNING") == "1" {
				event.Level = sentry.LevelWarning
			}
			if len(customTags) > 0 {
				event.Tags = customTags
			}
			if omitRelease {
				event.Release = ""
			}
			if os.Getenv("GOODSENTRY_FIXTURE_DEFAULT_FINGERPRINT") == "1" {
				event.Fingerprint = []string{"{{ default }}"}
			}
			if os.Getenv("GOODSENTRY_FIXTURE_CHAIN") == "1" && len(event.Exception) > 0 {
				filename := "orchid.go"
				if os.Getenv("GOODSENTRY_FIXTURE_VARIANT") == "alternate" {
					filename = "dahlia.go"
				}
				cause := sentry.Exception{Type: "CatalogError", Value: "record unavailable",
					Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{
						{Function: "readCatalog", Filename: "samples/" + filename, Lineno: 42, InApp: true},
					}}}
				event.Exception = append([]sentry.Exception{cause}, event.Exception...)
			}
			if retryID != "" {
				event.EventID = sentry.EventID(retryID)
			}
			return event
		},
	}); err != nil {
		return errors.New("could not initialize Sentry SDK with the test DSN")
	}

	message := "goodsentry reference: synthetic backend exception"
	switch os.Getenv("GOODSENTRY_FIXTURE_VARIANT") {
	case "alternate":
		message = "goodsentry reference: distinct synthetic backend exception"
	case "search":
		message = "goodsentry reference: blackcurrant checksum mismatch"
	}
	if text := os.Getenv("GOODSENTRY_FIXTURE_TEXT_PROBE"); text != "" {
		message = "fixture orchard diagnostic " + text
	}
	if frameProbe != "" {
		message = "fixture stack redaction"
	}
	if searchFile != "" {
		message = "fixture search by stack file"
	}
	id := captureSyntheticException(message)
	if id == nil {
		return errors.New("the SDK did not capture an event")
	}
	if !sentry.Flush(10 * time.Second) {
		return errors.New("timed out flushing SDK events")
	}
	if os.Getenv("GOODSENTRY_FIXTURE_VERIFY_RECEIPT") == "1" {
		status := transport.status.Load()
		if status < 200 || status >= 300 {
			return fmt.Errorf("loopback SDK ingest returned HTTP %d", status)
		}
	}
	fmt.Println(*id)
	return nil
}

func captureSyntheticException(message string) *sentry.EventID {
	return sentry.CaptureException(errors.New(message))
}

type receiptTransport struct {
	http.RoundTripper
	status atomic.Int32
}

func (transport *receiptTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := transport.RoundTripper.RoundTrip(request)
	if response != nil {
		transport.status.Store(int32(response.StatusCode))
	}
	return response, err
}
