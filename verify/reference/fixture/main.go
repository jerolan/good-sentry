// Command reference-fixture sends a single synthetic exception over a test DSN.
package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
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

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{},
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
	if err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: environment,
		Release:     release,
		ServerName:  "synthetic-backend",
		HTTPClient:  client,
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			if feature := os.Getenv("GOODSENTRY_FIXTURE_FEATURE_TAG"); feature != "" {
				event.Tags = map[string]string{"parity_feature": feature}
			}
			if omitRelease {
				event.Release = ""
			}
			if os.Getenv("GOODSENTRY_FIXTURE_DEFAULT_FINGERPRINT") == "1" {
				event.Fingerprint = []string{"{{ default }}"}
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
	id := captureSyntheticException(message)
	if id == nil {
		return errors.New("the SDK did not capture an event")
	}
	if !sentry.Flush(10 * time.Second) {
		return errors.New("timed out flushing SDK events")
	}
	fmt.Println(*id)
	return nil
}

func captureSyntheticException(message string) *sentry.EventID {
	return sentry.CaptureException(errors.New(message))
}
