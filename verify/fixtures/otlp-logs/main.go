// Command otlp-log-fixture encodes two ordinary OTLP/HTTP logs for the replacement test.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 || (os.Args[1] != "reference" && os.Args[1] != "candidate") {
		return errors.New("specify the reference or candidate fixture label")
	}
	label := os.Args[1]
	now := time.Now().UTC().Truncate(time.Second).Add(-time.Second + 150*time.Millisecond)
	trace := make([]byte, 16)
	if _, err := rand.Read(trace); err != nil {
		return err
	}
	span := []byte{0x18, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80}
	text := func(s string) *commonpb.AnyValue {
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
	}
	attribute := func(key, value string) *commonpb.KeyValue {
		return &commonpb.KeyValue{Key: key, Value: text(value)}
	}
	service := "otlp-" + label
	body := "OTLP " + label + " fixture local-person@example.test"
	data := &logspb.LogsData{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				attribute("service.name", service),
				attribute("deployment.environment.name", "otlp-local"),
				attribute("host.name", "otlp-linux"),
				attribute("fixture.override", "resource"),
			}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope: &commonpb.InstrumentationScope{Name: "goodsentry.otlp.fixture"},
				LogRecords: []*logspb.LogRecord{
					{
						TimeUnixNano: uint64(now.UnixNano()), SeverityNumber: logspb.SeverityNumber_SEVERITY_NUMBER_WARN,
						TraceId: trace, SpanId: span, Body: text(body),
						Attributes: []*commonpb.KeyValue{
							attribute("fixture.override", "record"),
							attribute("log_private_marker", "synthetic-redact-me"),
							{Key: "pool.size", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 7}}},
						},
					},
					{
						ObservedTimeUnixNano: uint64(now.Add(-time.Second).UnixNano()),
						SeverityNumber:       logspb.SeverityNumber_SEVERITY_NUMBER_INFO,
						Body:                 text("OTLP " + label + " companion"),
					},
				},
			}},
		}},
	}
	wire, err := proto.Marshal(data)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Wire    []byte `json:"wire"`
		Trace   string `json:"trace"`
		Span    string `json:"span"`
		Service string `json:"service"`
		Millis  int64  `json:"millis"`
	}{wire, hex.EncodeToString(trace), hex.EncodeToString(span), service, now.UnixMilli()})
}
