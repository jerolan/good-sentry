// Command transaction emits only synthetic transactions to a loopback test DSN.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/getsentry/sentry-go"
)

func main() {
	raw := os.Getenv("SENTRY_DSN")
	dsn, err := url.Parse(raw)
	if err != nil || dsn.Scheme != "http" || dsn.Hostname() != "127.0.0.1" || dsn.Port() == "" || dsn.User == nil {
		log.Fatal("a loopback test DSN is required")
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	web := os.Getenv("VERIFY_HTTP_TRANSACTIONS") == "1"
	method := ""
	err = sentry.Init(sentry.ClientOptions{Dsn: raw, HTTPClient: client, EnableTracing: true, TracesSampleRate: 1, Environment: "reference-test",
		BeforeSendTransaction: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			if web {
				event.Request = &sentry.Request{Method: method, URL: "http://127.0.0.1/items/42"}
			}
			fmt.Println(event.EventID, event.Transaction, len(event.Spans))
			return event
		},
	})
	if err != nil {
		log.Fatal("cannot initialize local SDK")
	}
	names := []string{"checkout", "checkout", "inventory"}
	if os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "continue" {
		names = []string{"checkout", "fulfillment", "fulfillment"}
	}
	for i, name := range names {
		op := "task"
		if web {
			name = "/items/{id}"
			op = "http.server"
			method = []string{"GET", "POST", "GET"}[i]
			if i == 2 && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "continue" {
				method = "PUT"
			}
		}
		if os.Getenv("VERIFY_CUSTOM_OP") == "1" {
			name = "catalog"
			op = []string{"queue.process", "catalog.refresh", "db"}[i]
			if i == 2 && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "continue" {
				op = "worker.compact"
			}
		}
		tx := sentry.StartTransaction(context.Background(), name, sentry.WithOpName(op))
		tx.StartTime = time.Now().UTC().Truncate(time.Millisecond).Add(time.Duration(i-5) * time.Second)
		if os.Getenv("VERIFY_TRANSACTION_TREND") == "1" && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "initial" {
			tx.StartTime = time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
			if i == 0 {
				tx.StartTime = tx.StartTime.Add(-24 * time.Hour)
			}
		}
		if stamp := os.Getenv("VERIFY_SEALED_HOUR"); stamp != "" && (i == 0 || os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "initial") {
			tx.StartTime, err = time.Parse(time.RFC3339, stamp)
			if err != nil {
				log.Fatal("invalid test hour")
			}
		}
		tx.EndTime = tx.StartTime.Add(time.Duration(120-40*i) * time.Millisecond)
		tx.Status = sentry.SpanStatusOK
		if i == 1 {
			tx.Status = sentry.SpanStatusInternalError
		}
		for n, op := range []string{"cache.get", "app.render"} {
			ms := 8
			if os.Getenv("VERIFY_SPAN_GROUPS") == "1" && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "initial" {
				if i == 2 {
					op = "cache.get"
				}
				if op == "app.render" {
					ms = 10 + 2*i
				}
			}
			description := "fixture " + op
			if os.Getenv("VERIFY_SPAN_PATHS") == "1" && n == 0 {
				op = "http.client"
				id := []string{"482", "a82b9c8a-5934-4c25-86ae-f79155bb27fd", "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"}[i]
				description = "/catalog/" + id + "/items?sort=price"
			}
			if os.Getenv("VERIFY_SPAN_SQL") == "1" && n == 0 {
				op = "db.sql.query"
				description = fmt.Sprintf("SELECT label FROM catalog WHERE price > %d.25 AND category = 'type%d' AND id IN (%s)", i+1, i, []string{"1", "21, 22", "51, 52, 53"}[i])
			}
			span := tx.StartChild(op, sentry.WithDescription(description))
			span.StartTime = tx.StartTime.Add(time.Duration(10*n) * time.Millisecond)
			span.EndTime = span.StartTime.Add(time.Duration(ms) * time.Millisecond)
			span.Finish()
		}
		if os.Getenv("VERIFY_OTHER_OPERATIONS") == "1" && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "initial" && i == 0 {
			for j, op := range []string{"job.prepare", "job.read", "job.map", "job.write", "job.finish"} {
				span := tx.StartChild(op, sentry.WithDescription("fixture "+op))
				span.StartTime = tx.StartTime.Add(time.Duration(30+10*j) * time.Millisecond)
				span.EndTime = span.StartTime.Add(time.Duration(j+1) * time.Millisecond)
				span.Finish()
			}
		}
		if os.Getenv("VERIFY_REPEATED_SPANS") == "1" && os.Getenv("GOODSENTRY_TRANSACTION_VARIANT") == "initial" {
			for j := 0; j < 7-i; j++ {
				span := tx.StartChild("db.query", sentry.WithDescription("product lookup"))
				span.StartTime = tx.StartTime.Add(time.Duration(20+3*j) * time.Millisecond)
				span.EndTime = span.StartTime.Add(2 * time.Millisecond)
				span.Finish()
			}
		}
		tx.Finish()
	}
	if !sentry.Flush(15 * time.Second) {
		log.Fatal("transaction flush timed out")
	}
}
