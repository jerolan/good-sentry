package portal

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

const (
	defaultIngestRequestBytes = 15 << 20
	defaultIngestDecodedBytes = 5 << 20
	maxZstdWindow             = 8 << 20
)

var (
	errInvalidEnvelope      = errors.New("invalid envelope")
	errEnvelopeTooBig       = errors.New("envelope is too large")
	errDecodedPayloadTooBig = errors.New("decoded request body is too large")
	errDeflateBody          = errors.New("invalid deflate body")
	errBrotliBody           = errors.New("invalid Brotli body")
	errZstdBody             = errors.New("invalid Zstandard body")
	errContentEncoding      = errors.New("unsupported content encoding")
)

// IngestLimits bounds request bodies and the output of supported decoders.
type IngestLimits struct {
	requestBytes int64
	decodedBytes int64
}

// ParseIngestLimits reads the installation's wire and decoded byte limits.
func ParseIngestLimits(requestValue, decodedValue string) (IngestLimits, error) {
	limits := IngestLimits{decodedBytes: defaultIngestDecodedBytes}
	if decodedValue != "" {
		value, err := strconv.ParseInt(strings.TrimSpace(decodedValue), 10, 64)
		if err != nil || value < 0 || value > math.MaxInt64-(1<<20) {
			return IngestLimits{}, errors.New("GOODSENTRY_MAX_UNZIPPED_PAYLOAD_SIZE must be a non-negative byte count within the supported integer range")
		}
		limits.decodedBytes = value
	}
	limits.requestBytes = max(defaultIngestRequestBytes, limits.decodedBytes+(1<<20))
	if requestValue != "" {
		value, err := strconv.ParseInt(strings.TrimSpace(requestValue), 10, 64)
		if err != nil || value < 0 {
			return IngestLimits{}, errors.New("DATA_UPLOAD_MAX_MEMORY_SIZE must be a non-negative byte count within the supported integer range")
		}
		limits.requestBytes = value
	}
	return limits, nil
}

func ingestKey(r *http.Request) string {
	if key := r.URL.Query().Get("sentry_key"); key != "" {
		return key
	}
	auth, ok := strings.CutPrefix(r.Header.Get("X-Sentry-Auth"), "Sentry ")
	if !ok {
		return ""
	}
	for _, part := range strings.Split(auth, ",") {
		if key, ok := strings.CutPrefix(strings.TrimSpace(part), "sentry_key="); ok {
			return key
		}
	}
	return ""
}

func (limits IngestLimits) readIngestPayload(w http.ResponseWriter, r *http.Request, transport ingestTransport) ([]byte, error) {
	encoding := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	if encoding == "" || encoding == "identity" {
		limit := limits.requestBytes
		if transport == envelopeTransport {
			limit = min(limit, limits.decodedBytes)
		}
		payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if err != nil {
			return nil, envelopeReadError(err)
		}
		return payload, nil
	}

	var body io.Reader = http.MaxBytesReader(w, r.Body, limits.requestBytes)
	switch encoding {
	case "gzip":
		decoded, err := gzip.NewReader(body)
		if err != nil {
			return nil, envelopeReadError(err)
		}
		defer decoded.Close()
		body = decoded
	case "deflate":
		return readDeflatePayload(body, limits.decodedBytes)
	case "br":
		payload, err := readBoundedPayload(brotli.NewReader(body), limits.decodedBytes)
		return payload, compressedReadError(err, errBrotliBody)
	case "zstd":
		decoded, err := zstd.NewReader(body, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxZstdWindow))
		if err != nil {
			return nil, errZstdBody
		}
		defer decoded.Close()
		payload, err := readBoundedPayload(decoded, limits.decodedBytes)
		return payload, compressedReadError(err, errZstdBody)
	default:
		return nil, errContentEncoding
	}
	payload, err := readBoundedPayload(body, limits.decodedBytes)
	if err != nil {
		return nil, envelopeReadError(err)
	}
	return payload, nil
}

func readDeflatePayload(body io.Reader, decodedLimit int64) ([]byte, error) {
	// The compressed reader already enforces the request limit. Keep its bytes
	// to try both wire formats with the same decompressed limit on each attempt.
	wire, err := io.ReadAll(body)
	if err != nil {
		return nil, envelopeReadError(err)
	}
	wrapped, err := zlib.NewReader(bytes.NewReader(wire))
	if err == nil {
		payload, err := readBoundedPayload(wrapped, decodedLimit)
		wrapped.Close()
		if err == nil || errors.Is(err, errDecodedPayloadTooBig) {
			return payload, err
		}
	}
	raw := flate.NewReader(bytes.NewReader(wire))
	defer raw.Close()
	payload, err := readBoundedPayload(raw, decodedLimit)
	if errors.Is(err, errDecodedPayloadTooBig) {
		return nil, err
	}
	if err != nil {
		return nil, errDeflateBody
	}
	return payload, nil
}

func readBoundedPayload(body io.Reader, decodedLimit int64) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(body, decodedLimit+1))
	if int64(len(payload)) > decodedLimit {
		return nil, errDecodedPayloadTooBig
	}
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func compressedReadError(err, malformed error) error {
	if err == nil {
		return nil
	}
	if normalized := envelopeReadError(err); normalized != errInvalidEnvelope {
		return normalized
	}
	return malformed
}

func envelopeReadError(err error) error {
	if errors.Is(err, errDecodedPayloadTooBig) {
		return errDecodedPayloadTooBig
	}
	var limit *http.MaxBytesError
	if errors.Is(err, errEnvelopeTooBig) || errors.As(err, &limit) {
		return errEnvelopeTooBig
	}
	return errInvalidEnvelope
}

type envelopeCapture struct {
	SpanBatch   bool
	Transaction *sdkTransaction
	ID          string
	Event       event
	Reports     []userReport
	Logs        []json.RawMessage
}

// parseEnvelope consumes length-delimited items as bytes; only lengthless items
// use newlines as payload delimiters.
func parseEnvelope(payload []byte) (envelopeCapture, error) {
	var header struct {
		ID string `json:"event_id"`
	}
	line, remaining, _ := cutLine(payload)
	if json.Unmarshal(line, &header) != nil || len(line) == 0 || line[0] != '{' {
		return envelopeCapture{}, errInvalidEnvelope
	}
	var captured envelopeCapture
	if validEventID(header.ID) {
		captured.ID = strings.ToLower(header.ID)
	}
	for len(remaining) > 0 {
		var item struct {
			Type        string `json:"type"`
			ContentType string `json:"content_type"`
			Length      *int   `json:"length"`
		}
		var found bool
		line, remaining, found = cutLine(remaining)
		if !found || json.Unmarshal(line, &item) != nil || item.Type == "" {
			return envelopeCapture{}, errInvalidEnvelope
		}
		var content []byte
		if item.Length == nil {
			content, remaining, _ = cutLine(remaining)
		} else {
			n := *item.Length
			if n < 0 || n > len(remaining) {
				return envelopeCapture{}, errInvalidEnvelope
			}
			content, remaining = remaining[:n], remaining[n:]
			if len(remaining) > 0 {
				if remaining[0] != '\n' {
					return envelopeCapture{}, errInvalidEnvelope
				}
				remaining = remaining[1:]
			}
		}
		switch item.Type {
		case "span":
			if item.ContentType == "application/vnd.sentry.items.span.v2+json" {
				captured.SpanBatch = true
			}
		case "transaction":
			if captured.Transaction != nil || captured.Event.ID != "" {
				return envelopeCapture{}, errInvalidEnvelope
			}
			transaction, err := parseTransaction(content, header.ID)
			if err != nil {
				return envelopeCapture{}, err
			}
			captured.Transaction = transaction
		case "feedback", "user_report":
			report, err := parseUserReport(item.Type, content)
			if err != nil {
				return envelopeCapture{}, err
			}
			captured.Reports = append(captured.Reports, report)
		case "log":
			captured.Logs = append(captured.Logs, content)
		case "event":
			if captured.Transaction != nil || captured.Event.ID != "" {
				return envelopeCapture{}, errInvalidEnvelope
			}
			occurrence, err := parseEvent(content, envelopeTransport)
			if err != nil || (header.ID != "" && strings.ToLower(header.ID) != occurrence.ID) {
				return envelopeCapture{}, errInvalidEnvelope
			}
			captured.Event = occurrence
		}
	}
	return captured, nil
}

func cutLine(data []byte) (line, remaining []byte, found bool) {
	return bytes.Cut(data, []byte{'\n'})
}

type sentryStackTrace struct {
	Frames []frame `json:"frames"`
}

type sentryException struct {
	Type          string            `json:"type"`
	Value         string            `json:"value"`
	Mechanism     json.RawMessage   `json:"mechanism,omitempty"`
	Stacktrace    sentryStackTrace  `json:"stacktrace"`
	RawStacktrace *sentryStackTrace `json:"raw_stacktrace,omitempty"`
}

type rawEventDetails struct {
	Contexts    json.RawMessage `json:"contexts"`
	Breadcrumbs json.RawMessage `json:"breadcrumbs"`
	Extra       json.RawMessage `json:"extra"`
	User        json.RawMessage `json:"user"`
	Request     json.RawMessage `json:"request"`
	SDK         json.RawMessage `json:"sdk"`
	Modules     json.RawMessage `json:"modules"`
}

type eventSDK struct {
	Name         string    `json:"name"`
	Version      string    `json:"version"`
	Integrations []*string `json:"integrations,omitempty"`
	Packages     []struct {
		Name    string `json:"name,omitempty"`
		Version string `json:"version,omitempty"`
	} `json:"packages,omitempty"`
}

type eventDetails struct {
	SDK         *eventSDK                  `json:"sdk,omitempty"`
	Modules     map[string]*string         `json:"modules,omitempty"`
	Request     map[string]json.RawMessage `json:"request,omitempty"`
	User        map[string]json.RawMessage `json:"user,omitempty"`
	Extra       map[string]json.RawMessage `json:"extra,omitempty"`
	Contexts    map[string]json.RawMessage `json:"contexts,omitempty"`
	Breadcrumbs *eventBreadcrumbs          `json:"breadcrumbs,omitempty"`
}

func (raw rawEventDetails) decode() *eventDetails {
	var details eventDetails
	if json.Unmarshal(raw.Contexts, &details.Contexts) != nil {
		details.Contexts = nil
	}
	if json.Unmarshal(raw.Breadcrumbs, &details.Breadcrumbs) != nil {
		details.Breadcrumbs = nil
	}
	if json.Unmarshal(raw.Extra, &details.Extra) != nil {
		details.Extra = nil
	}
	details.User = readEventUser(raw.User)
	details.Request = readEventRequest(raw.Request)
	var sdk eventSDK
	if json.Unmarshal(raw.SDK, &sdk) == nil && sdk.Name != "" && sdk.Version != "" {
		details.SDK = &sdk
	}
	if json.Unmarshal(raw.Modules, &details.Modules) != nil {
		details.Modules = nil
	}
	if details.SDK == nil && len(details.Modules) == 0 &&
		len(details.Request) == 0 && len(details.User) == 0 &&
		len(details.Extra) == 0 && len(details.Contexts) == 0 &&
		(details.Breadcrumbs == nil || len(details.Breadcrumbs.Values) == 0) {
		return nil
	}
	return &details
}

type eventBreadcrumbs struct {
	Values []eventBreadcrumb `json:"values"`
}

type eventBreadcrumb struct {
	Category  string          `json:"category,omitempty"`
	Message   string          `json:"message,omitempty"`
	Level     string          `json:"level,omitempty"`
	Type      string          `json:"type,omitempty"`
	Timestamp json.RawMessage `json:"timestamp,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

func (b *eventBreadcrumbs) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		return json.Unmarshal(raw, &b.Values)
	}
	var wrapper struct {
		Values []eventBreadcrumb `json:"values"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return err
	}
	b.Values = wrapper.Values
	return nil
}

type sentryMessage struct {
	Formatted string `json:"formatted"`
	Message   string `json:"message"`
}

func (m sentryMessage) text() string {
	if m.Formatted != "" {
		return m.Formatted
	}
	return m.Message
}

func decodeSentryExceptions(raw []byte) ([]sentryException, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if raw[0] == '[' {
		// sentry-go sends the values as an array.
		var values []sentryException
		err := json.Unmarshal(raw, &values)
		return values, err
	}
	var wrapper struct {
		Values []sentryException `json:"values"`
	}
	err := json.Unmarshal(raw, &wrapper)
	return wrapper.Values, err
}

func sentryMessageText(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	var formatted sentryMessage
	err := json.Unmarshal(raw, &formatted)
	return formatted.text(), err
}

func eventLabel(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) != nil || utf8.RuneCountInString(name) > 255 || strings.ContainsRune(name, 0) {
		return ""
	}
	return name
}

func parseEvent(content []byte, transport ingestTransport) (event, error) {
	var body struct {
		rawEventDetails
		ID          string          `json:"event_id"`
		Exception   json.RawMessage `json:"exception"`
		Message     json.RawMessage `json:"message"`
		Logentry    json.RawMessage `json:"logentry"`
		Level       json.RawMessage `json:"level"`
		Environment json.RawMessage `json:"environment"`
		Release     json.RawMessage `json:"release"`
		Platform    json.RawMessage `json:"platform"`
		Transaction json.RawMessage `json:"transaction"`
		Culprit     json.RawMessage `json:"culprit"`
		Fingerprint json.RawMessage `json:"fingerprint"`
		Tags        json.RawMessage `json:"tags"`
		DebugMeta   json.RawMessage `json:"debug_meta"`
	}
	if json.Unmarshal(content, &body) != nil || !validEventID(body.ID) {
		return event{}, errInvalidEnvelope
	}

	var level, platform, location string
	_ = json.Unmarshal(body.Level, &level)
	_ = json.Unmarshal(body.Platform, &platform)
	legacyPython := transport == legacyStoreTransport && platform == "python"
	rawLocation, locationKey := body.Transaction, "transaction"
	if len(rawLocation) == 0 {
		rawLocation, locationKey = body.Culprit, "culprit"
	}
	_ = json.Unmarshal(rawLocation, &location)
	var locationField string
	if location != "" && (legacyPython || locationKey == "transaction") {
		locationField = locationKey
	}
	var goDefault bool
	if platform == "go" {
		var goFingerprint []string
		_ = json.Unmarshal(body.Fingerprint, &goFingerprint)
		goDefault = len(goFingerprint) == 0 ||
			(len(goFingerprint) == 1 && goFingerprint[0] == "{{ default }}")
	}
	var fingerprint []string
	var legacySupported bool
	if legacyPython {
		fingerprint, legacySupported = legacyPythonFingerprint(body.Fingerprint)
	}
	var request struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(body.Request, &request)
	source := sdkMessageSource{message: body.Message, logentry: body.Logentry}
	message := source.text()
	captured := event{
		ID: strings.ToLower(body.ID), Level: level, LogMessage: message,
		sdkMessage:      source,
		searchURL:       issueSearchURL(request.URL),
		browserEnvelope: transport == envelopeTransport && platform == "javascript",
		Details:         body.rawEventDetails.decode(),
		Environment:     eventLabel(body.Environment),
		Release:         eventLabel(body.Release),
		Tags:            readSDKTags(body.Tags),
		Grouping: issueGroupingHints{
			UseReference:  goDefault || legacySupported,
			fingerprint:   fingerprint,
			Location:      location,
			locationField: locationField,
		},
	}

	exceptions, err := decodeSentryExceptions(body.Exception)
	if err != nil {
		return event{}, errInvalidEnvelope
	}
	if len(exceptions) > 0 {
		exception := exceptions[len(exceptions)-1]
		if exception.Value == "" {
			return event{}, errInvalidEnvelope
		}
		for _, inner := range exceptions[:len(exceptions)-1] {
			// Keep the same public fields as the outer exception, without arbitrary mechanism data.
			clearSourceMapPositions(inner.Stacktrace.Frames)
			captured.causes = append(captured.causes, sentryException{
				Type: inner.Type, Value: inner.Value, Stacktrace: inner.Stacktrace,
			})
		}
		captured.Type = exception.Type
		captured.Message = exception.Value
		captured.Frames = exception.Stacktrace.Frames
		if captured.browserEnvelope {
			captured.debugImages = browserDebugIDs(body.DebugMeta)
		}
		if len(captured.debugImages) == 0 {
			clearSourceMapPositions(captured.Frames)
		}
		if legacySupported && !ordinaryLegacyPythonException(exception) {
			captured.Grouping.UseReference = false
		}
		if captured.Grouping.UseReference {
			for index := len(exceptions) - 1; index >= 0; index-- {
				if frames := exceptions[index].Stacktrace.Frames; len(frames) != 0 {
					captured.Grouping.Frames = frames
					break
				}
			}
		}
		if legacySupported && captured.Grouping.UseReference && captured.Grouping.Location == "" {
			captured.Grouping.requestURL = request.URL
		}
		return captured, nil
	}

	if message == "" {
		return event{}, errInvalidEnvelope
	}
	captured.Type = "message"
	captured.Message = message
	captured.MessageOnly = true
	return captured, nil
}

func legacyPythonFingerprint(raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	var parts []*string
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, false
	}
	fingerprint := make([]string, len(parts))
	for index, part := range parts {
		if part == nil {
			return nil, false
		}
		fingerprint[index] = *part
	}
	return fingerprint, true
}

func ordinaryLegacyPythonException(exception sentryException) bool {
	if len(exception.Mechanism) == 0 {
		return true
	}
	var mechanism struct {
		Synthetic bool `json:"synthetic"`
	}
	return json.Unmarshal(exception.Mechanism, &mechanism) == nil && !mechanism.Synthetic
}

func validEventID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
