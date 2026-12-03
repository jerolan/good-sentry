package portal

import (
	"errors"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"
)

func TestOTLPLogBudgetIncludesResourcesForEachRecord(t *testing.T) {
	text := func(s string) *commonpb.AnyValue {
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
	}
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
		{Key: "service.name", Value: text("inventory-worker")},
		{Key: "deployment.environment.name", Value: text("warehouse")},
	}}
	first := &logspb.LogRecord{Body: text("Inventory started")}
	second := &logspb.LogRecord{Body: text("Inventory complete")}
	request := &logspb.LogsData{ResourceLogs: []*logspb.ResourceLogs{{
		Resource: resource,
		ScopeLogs: []*logspb.ScopeLogs{{
			LogRecords: []*logspb.LogRecord{first, second},
		}},
	}}}
	payload, err := proto.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	budget := int64(2*proto.Size(resource) + proto.Size(first) + proto.Size(second))
	logs, err := decodeOTLPLogs(payload, budget)
	if err != nil || len(logs) != 2 {
		t.Fatalf("expected two records at the budget, got %d and %v", len(logs), err)
	}
	if _, err := decodeOTLPLogs(payload, budget-1); !errors.Is(err, errOTLPLogBatchTooLarge) {
		t.Fatalf("expected a batch limit error when one resource copy exceeds the budget, got %v", err)
	}
}
