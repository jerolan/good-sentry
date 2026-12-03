package portal

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
)

const structuredLogClockTolerance = 24 * time.Hour

type structuredLogInsert struct {
	ID             string          `json:"id"`
	Hour           time.Time       `json:"hour"`
	Level          int16           `json:"level"`
	Body           string          `json:"body"`
	Service        string          `json:"service"`
	Environment    string          `json:"environment"`
	Host           string          `json:"host"`
	TraceID        pgtype.UUID     `json:"trace_id"`
	SpanID         *int64          `json:"span_id"`
	SeverityNumber *int16          `json:"severity_number"`
	Data           json.RawMessage `json:"data"`
}

func (policy EventScrubPolicy) structuredEnvelopeLogs(items []json.RawMessage, now time.Time) []structuredLogInsert {
	var result []structuredLogInsert
	for _, item := range items {
		var payload struct {
			Items []map[string]any `json:"items"`
		}
		decoder := json.NewDecoder(bytes.NewReader(item))
		decoder.UseNumber()
		if !json.Valid(item) || decoder.Decode(&payload) != nil {
			continue
		}
		for _, fields := range payload.Items {
			timestamp, validTime := structuredLogTimestamp(fields["timestamp"], now)
			body, validBody := fields["body"].(string)
			if !validTime || !validBody {
				continue
			}
			result = append(result, policy.structuredLog(fields, timestamp, body))
		}
	}
	return result
}

func structuredLogTimestamp(input any, now time.Time) (time.Time, bool) {
	var timestamp time.Time
	switch value := input.(type) {
	case json.Number:
		seconds, err := value.Float64()
		if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return time.Time{}, false
		}
		for seconds > 1e11 {
			seconds /= 1000
		}
		if math.Abs(seconds-float64(now.UnixMilli())/1000) > structuredLogClockTolerance.Seconds() {
			return time.Time{}, false
		}
		timestamp = time.UnixMicro(int64(math.Round(seconds * 1e6)))
	case string:
		var err error
		timestamp, err = time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return time.Time{}, false
		}
	default:
		return time.Time{}, false
	}
	return timestamp.UTC(), validStructuredLogTime(timestamp, now)
}

func validStructuredLogTime(timestamp, now time.Time) bool {
	return !timestamp.Before(now.Add(-structuredLogClockTolerance)) &&
		!timestamp.After(now.Add(structuredLogClockTolerance))
}

func (policy EventScrubPolicy) structuredLog(fields map[string]any, timestamp time.Time, body string) structuredLogInsert {
	attributes, _ := fields["attributes"].(map[string]any)
	for key, value := range attributes {
		if typed, ok := value.(map[string]any); ok {
			if unwrapped, found := typed["value"]; found {
				attributes[key] = unwrapped
			}
		}
	}
	service := structuredLogText(fields, attributes, "service", "sentry.service", "service.name")
	environment := structuredLogText(fields, attributes, "environment", "sentry.environment", "deployment.environment.name")
	host := structuredLogText(fields, attributes, "host", "host.name")
	levelIndex := structuredLogLevelIndex(structuredLogText(fields, nil, "level"))
	if levelIndex < 0 {
		levelIndex = 2
	}

	data := make(map[string]any)
	for key, value := range fields {
		switch key {
		case "timestamp", "level", "body", "service", "environment", "host", "trace_id", "span_id", "severity_number", "attributes":
			continue
		}
		data[key] = value
	}
	for key, value := range attributes {
		switch key {
		case "sentry.service", "service.name", "sentry.environment", "deployment.environment.name",
			"host.name", "sentry.severity_number", "sentry.severity_text", "sentry.message.template":
			continue
		}
		data[key] = value
	}
	row := structuredLogInsert{
		ID: occurrenceID(timestamp), Hour: timestamp.Truncate(time.Hour), Level: int16(levelIndex),
		Body:        strings.ReplaceAll(policy.scrubStringField("body", body), "\x00", ""),
		Service:     policy.structuredLogResource("service", service),
		Environment: policy.structuredLogResource("environment", environment),
		Host:        policy.structuredLogResource("host", host),
		Data:        policy.scrubDetail(cleanStructuredLogValue(data, 0)),
	}
	var trace pgtype.UUID
	if trace.Scan(structuredLogText(fields, nil, "trace_id")) == nil && trace.Bytes != [16]byte{} {
		row.TraceID = trace
	}
	spanText := structuredLogText(fields, nil, "span_id")
	if span, err := strconv.ParseUint(spanText, 16, 64); err == nil {
		signed := int64(span)
		row.SpanID = &signed
	}
	severity := fields["severity_number"]
	if severity == nil {
		severity = attributes["sentry.severity_number"]
	}
	if value, ok := severity.(json.Number); ok {
		if n, err := value.Int64(); err == nil && n >= 1 && n <= 24 {
			number := int16(n)
			row.SeverityNumber = &number
		}
	}
	return row
}

func structuredLogLevelIndex(value string) int {
	level := strings.ToLower(value)
	if level == "warning" {
		level = "warn"
	}
	return slices.Index(structuredLogLevels[:], level)
}

func structuredLogLevelSelection(values []string) []int16 {
	var levels []int16
	for _, value := range values {
		if index := structuredLogLevelIndex(value); index >= 0 {
			levels = append(levels, int16(index))
		}
	}
	return levels
}

func structuredLogText(fields, attributes map[string]any, key string, aliases ...string) string {
	if value, ok := fields[key].(string); ok && value != "" {
		return value
	}
	for _, alias := range aliases {
		if value, ok := attributes[alias].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func (policy EventScrubPolicy) structuredLogResource(key, value string) string {
	value = strings.ReplaceAll(policy.scrubStringField(key, value), "\x00", "")
	for index, count := 0, 0; index < len(value); count++ {
		if count == 255 {
			return value[:index]
		}
		_, width := utf8.DecodeRuneInString(value[index:])
		index += width
	}
	return value
}

func cleanStructuredLogValue(value any, depth int) any {
	if depth > 48 {
		return nil
	}
	switch node := value.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(node))
		for key, child := range node {
			cleaned[strings.ReplaceAll(key, "\x00", "")] = cleanStructuredLogValue(child, depth+1)
		}
		return cleaned
	case []any:
		for i, child := range node {
			node[i] = cleanStructuredLogValue(child, depth+1)
		}
	case string:
		return strings.ReplaceAll(node, "\x00", "")
	}
	return value
}
