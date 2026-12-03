package portal

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const otlpProtobufType = "application/x-protobuf"
const otlpJSONType = "application/json"
const maxOTLPLogRecords = 2048

var errOTLPLogBatchTooLarge = errors.New("OTLP log batch exceeds the record or decoded size limit")

type OTLPLogConfig struct {
	Disabled bool
	Frozen   bool
}

func (p *portal) ingestOTLPLogs(w http.ResponseWriter, r *http.Request) {
	if p.otlpLogs.Disabled {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Logs are not enabled")
		return
	}
	if p.otlpLogs.Frozen {
		writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Events are not currently being accepted due to maintenance.")
		return
	}

	selectedProject, err := p.sharedAccounts.authenticateProject(r.Context(), 0, otlpProjectKey(r))
	if errors.Is(err, pgx.ErrNoRows) {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Invalid DSN")
		return
	}
	if err != nil {
		readError(w, r, "authenticate OTLP logs", err)
		return
	}
	if retrySeconds := selectedProject.intakeRetrySeconds(); retrySeconds != 0 {
		writeIngestThrottle(w, envelopeTransport, retrySeconds)
		return
	}
	mediaType := otlpProtobufType
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, err = mime.ParseMediaType(contentType)
		if err != nil || (mediaType != otlpProtobufType && mediaType != otlpJSONType) {
			writeGlitchTipAPIError(w, http.StatusUnsupportedMediaType, "Use application/x-protobuf or application/json")
			return
		}
	}

	payload, err := p.ingestLimits.readIngestPayload(w, r, envelopeTransport)
	switch {
	case errors.Is(err, errEnvelopeTooBig), errors.Is(err, errDecodedPayloadTooBig):
		writeGlitchTipAPIError(w, http.StatusRequestEntityTooLarge, "OTLP logs payload is too large")
		return
	case err != nil:
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Invalid compressed body")
		return
	}
	decode := decodeOTLPLogs
	if mediaType == otlpJSONType {
		decode = decodeOTLPJSONLogs
	}
	records, err := decode(payload, p.ingestLimits.decodedBytes)
	if errors.Is(err, errOTLPLogBatchTooLarge) {
		writeGlitchTipAPIError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	if err != nil {
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Malformed OTLP logs payload")
		return
	}
	if len(records) != 0 {
		_, err := p.sharedAccounts.saveStructuredLogs(r.Context(), selectedProject.ID,
			func(policy EventScrubPolicy, now time.Time) []structuredLogInsert {
				logs := make([]structuredLogInsert, 0, len(records))
				for _, record := range records {
					if validStructuredLogTime(record.timestamp, now) {
						logs = append(logs, policy.structuredLog(record.fields, record.timestamp, record.body))
					}
				}
				return logs
			})
		if err != nil {
			readError(w, r, "save OTLP logs", err)
			return
		}
	}
	w.Header().Set("Content-Type", mediaType)
	w.WriteHeader(http.StatusOK)
	if mediaType == otlpJSONType {
		_, _ = w.Write([]byte("{}"))
	}
}

func otlpProjectKey(r *http.Request) string {
	query := r.URL.Query()
	key := query.Get("sentry_key")
	if key == "" {
		key = query.Get("glitchtip_key")
	}
	if key == "" {
		scheme, bearer, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if strings.EqualFold(scheme, "Bearer") {
			key = strings.TrimSpace(bearer)
		}
	}
	if key == "" {
		key = ingestKey(r)
	}
	var id pgtype.UUID
	if id.Scan(key) != nil {
		return ""
	}
	return hex.EncodeToString(id.Bytes[:])
}

type otlpLog struct {
	timestamp time.Time
	body      string
	fields    map[string]any
}

func decodeOTLPLogs(payload []byte, decodedLimit int64) ([]otlpLog, error) {
	// LogsData and the HTTP ExportLogsServiceRequest both carry ResourceLogs in field 1.
	var request logspb.LogsData
	if err := (proto.UnmarshalOptions{RecursionLimit: 100}).Unmarshal(payload, &request); err != nil {
		return nil, err
	}
	count, allowed := otlpLogBatchSize(&request, decodedLimit)
	if !allowed {
		return nil, errOTLPLogBatchTooLarge
	}
	logs := make([]otlpLog, 0, count)
	for _, resourceLogs := range request.GetResourceLogs() {
		resourceAttributes := make(map[string]any)
		for _, attribute := range resourceLogs.GetResource().GetAttributes() {
			key := attribute.GetKey()
			if !strings.HasPrefix(key, "telemetry.sdk.") && !strings.HasPrefix(key, "telemetry.auto.") {
				resourceAttributes[key] = otlpAttribute(attribute.GetValue())
			}
		}
		for _, scopeLogs := range resourceLogs.GetScopeLogs() {
			for _, record := range scopeLogs.GetLogRecords() {
				log, err := normalizeOTLPLog(record, resourceAttributes)
				if err != nil {
					return nil, err
				}
				logs = append(logs, log)
			}
		}
	}
	return logs, nil
}

func otlpLogBatchSize(request *logspb.LogsData, remaining int64) (int, bool) {
	count := 0
	for _, resourceLogs := range request.GetResourceLogs() {
		// The shared resource will be materialized in every log record.
		resourceSize := int64(proto.Size(resourceLogs.GetResource()))
		for _, scopeLogs := range resourceLogs.GetScopeLogs() {
			records := scopeLogs.GetLogRecords()
			if len(records) > maxOTLPLogRecords-count {
				return 0, false
			}
			count += len(records)
			for _, record := range records {
				remaining -= resourceSize + int64(proto.Size(record))
				if remaining < 0 {
					return 0, false
				}
			}
		}
	}
	return count, true
}

func normalizeOTLPLog(record *logspb.LogRecord, resourceAttributes map[string]any) (otlpLog, error) {
	nanos := record.GetTimeUnixNano()
	if nanos == 0 {
		nanos = record.GetObservedTimeUnixNano()
	}
	attributes := make(map[string]any, len(resourceAttributes)+len(record.GetAttributes()))
	for key, value := range resourceAttributes {
		attributes[key] = value
	}
	for _, attribute := range record.GetAttributes() {
		attributes[attribute.GetKey()] = otlpAttribute(attribute.GetValue())
	}
	return newOTLPLog(nanos, otlpAttribute(record.GetBody()), int(record.GetSeverityNumber()),
		record.GetSeverityText(), record.GetTraceId(), record.GetSpanId(), attributes)
}

func newOTLPLog(nanos uint64, bodyValue any, severity int, severityText string, trace, span []byte, attributes map[string]any) (otlpLog, error) {
	body, text := bodyValue.(string)
	if bodyValue != nil && !text {
		return otlpLog{}, errors.New("OTLP log body must be text")
	}
	timestamp := time.Unix(int64(nanos/1e9), int64(nanos%1e9)).UTC()
	level := strings.ToLower(severityText)
	if severity >= 1 && severity <= 24 {
		level = structuredLogLevels[(severity-1)/4]
	}
	fields := map[string]any{"attributes": attributes, "level": level}
	if severity > 0 && severity <= math.MaxInt16 {
		fields["severity_number"] = json.Number(strconv.Itoa(severity))
	}
	if len(trace) == 16 {
		fields["trace_id"] = hex.EncodeToString(trace)
	}
	if len(span) == 8 && binary.BigEndian.Uint64(span) != 0 {
		fields["span_id"] = hex.EncodeToString(span)
	}
	return otlpLog{timestamp: timestamp, body: body, fields: fields}, nil
}

func otlpAttribute(value *commonpb.AnyValue) any {
	switch field := value.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return field.StringValue
	case *commonpb.AnyValue_BoolValue:
		return field.BoolValue
	case *commonpb.AnyValue_IntValue:
		return field.IntValue
	case *commonpb.AnyValue_DoubleValue:
		if !math.IsNaN(field.DoubleValue) && !math.IsInf(field.DoubleValue, 0) {
			return field.DoubleValue
		}
	case *commonpb.AnyValue_BytesValue:
		return hex.EncodeToString(field.BytesValue)
	case *commonpb.AnyValue_ArrayValue, *commonpb.AnyValue_KvlistValue:
		if encoded, err := protojson.Marshal(value); err == nil {
			return string(encoded)
		}
	}
	return nil
}
