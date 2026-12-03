package portal

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type otlpJSONAttribute struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type otlpJSONResource struct {
	Resource json.RawMessage `json:"resource"`
	Scopes   []struct {
		Records []json.RawMessage `json:"logRecords"`
	} `json:"scopeLogs"`
}

type otlpJSONRecord struct {
	Time         json.RawMessage     `json:"timeUnixNano"`
	ObservedTime json.RawMessage     `json:"observedTimeUnixNano"`
	Body         json.RawMessage     `json:"body"`
	Severity     int                 `json:"severityNumber"`
	SeverityText string              `json:"severityText"`
	TraceID      string              `json:"traceId"`
	SpanID       string              `json:"spanId"`
	Attributes   []otlpJSONAttribute `json:"attributes"`
}

func decodeOTLPJSONLogs(payload []byte, decodedLimit int64) ([]otlpLog, error) {
	var request struct {
		Resources []otlpJSONResource `json:"resourceLogs"`
	}
	if err := json.Unmarshal(payload, &request); err != nil {
		return nil, err
	}
	count, allowed := otlpJSONLogBatchSize(request.Resources, decodedLimit)
	if !allowed {
		return nil, errOTLPLogBatchTooLarge
	}
	result := make([]otlpLog, 0, count)
	for _, entry := range request.Resources {
		resourceAttributes, err := decodeOTLPJSONResource(entry.Resource)
		if err != nil {
			return nil, err
		}
		for _, scope := range entry.Scopes {
			for _, raw := range scope.Records {
				log, err := normalizeOTLPJSONLog(raw, resourceAttributes)
				if err != nil {
					return nil, err
				}
				result = append(result, log)
			}
		}
	}
	return result, nil
}

func otlpJSONLogBatchSize(resources []otlpJSONResource, remaining int64) (int, bool) {
	count := 0
	for _, entry := range resources {
		for _, scope := range entry.Scopes {
			if len(scope.Records) > maxOTLPLogRecords-count {
				return 0, false
			}
			count += len(scope.Records)
			for _, record := range scope.Records {
				remaining -= int64(len(entry.Resource)) + int64(len(record))
				if remaining < 0 {
					return 0, false
				}
			}
		}
	}
	return count, true
}

func decodeOTLPJSONResource(raw json.RawMessage) (map[string]any, error) {
	var resource struct {
		Attributes []otlpJSONAttribute `json:"attributes"`
	}
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &resource); err != nil {
			return nil, err
		}
	}
	values := make(map[string]any, len(resource.Attributes))
	for _, attribute := range resource.Attributes {
		if strings.HasPrefix(attribute.Key, "telemetry.sdk.") || strings.HasPrefix(attribute.Key, "telemetry.auto.") {
			continue
		}
		value, err := decodeOTLPJSONValue(attribute.Value)
		if err != nil {
			return nil, err
		}
		values[attribute.Key] = value
	}
	return values, nil
}

func normalizeOTLPJSONLog(raw json.RawMessage, resourceAttributes map[string]any) (otlpLog, error) {
	var record otlpJSONRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return otlpLog{}, err
	}
	nanos, err := otlpJSONTime(record.Time)
	if err != nil {
		return otlpLog{}, err
	}
	if nanos == 0 {
		nanos, err = otlpJSONTime(record.ObservedTime)
		if err != nil {
			return otlpLog{}, err
		}
	}
	body, err := decodeOTLPJSONValue(record.Body)
	if err != nil {
		return otlpLog{}, err
	}
	trace, err := hex.DecodeString(record.TraceID)
	if err != nil || (len(trace) != 0 && len(trace) != 16) {
		return otlpLog{}, errors.New("invalid OTLP log trace ID")
	}
	span, err := hex.DecodeString(record.SpanID)
	if err != nil || (len(span) != 0 && len(span) != 8) {
		return otlpLog{}, errors.New("invalid OTLP log span ID")
	}
	attributes := make(map[string]any, len(resourceAttributes)+len(record.Attributes))
	for key, value := range resourceAttributes {
		attributes[key] = value
	}
	for _, attribute := range record.Attributes {
		value, err := decodeOTLPJSONValue(attribute.Value)
		if err != nil {
			return otlpLog{}, err
		}
		attributes[attribute.Key] = value
	}
	return newOTLPLog(nanos, body, record.Severity, record.SeverityText, trace, span, attributes)
}

func otlpJSONTime(raw json.RawMessage) (uint64, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	text := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
	}
	nanos, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, errors.New("invalid OTLP log timestamp")
	}
	return nanos, nil
}

func decodeOTLPJSONValue(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return value, nil
	}
	for _, key := range [...]string{"stringValue", "intValue", "doubleValue", "boolValue"} {
		if selected, found := object[key]; found {
			return selected, nil
		}
	}
	return value, nil
}
