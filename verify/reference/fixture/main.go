// Command reference-fixture sends a single synthetic exception over a test DSN.
package main

import (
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
	if err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: environment,
		Release:     "goodsentry-reference-fixture@1",
		ServerName:  "synthetic-backend",
		HTTPClient:  client,
	}); err != nil {
		return errors.New("could not initialize Sentry SDK with the test DSN")
	}

	id := captureSyntheticException()
	if id == nil {
		return errors.New("the SDK did not capture an event")
	}
	if !sentry.Flush(10 * time.Second) {
		return errors.New("timed out flushing SDK events")
	}
	fmt.Println(*id)
	return nil
}

func captureSyntheticException() *sentry.EventID {
	return sentry.CaptureException(errors.New("goodsentry reference: synthetic backend exception"))
}
