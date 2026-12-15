package portal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSDKMetadataUsesEventPolicy(t *testing.T) {
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["version","internal-module"]}`)
	if err != nil {
		t.Fatal(err)
	}
	item, err := parseEvent([]byte(`{
 "event_id":"12345678901234567890123456789012","message":"sample",
 "sdk":{"name":"sample.sdk","version":"private","packages":[{"name":"adapter","version":"private"}],"unknown":"private"},
 "modules":{"internal-module":"private","public":"1.2","unversioned":null}
 }`), envelopeTransport)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(policy.eventDetails(item.Details))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private") || strings.Count(string(raw), "[Filtered]") != 3 ||
		!strings.Contains(string(raw), `"public":"1.2"`) || !strings.Contains(string(raw), `"unversioned":null`) {
		t.Fatalf("unexpected SDK or module metadata: %s", raw)
	}
}

func TestMalformedSDKDoesNotDiscardModules(t *testing.T) {
	item, err := parseEvent([]byte(`{"event_id":"12345678901234567890123456789012","message":"sample","sdk":{"name":"example","version":true},"modules":{"public":"1.2"}}`), envelopeTransport)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(item.Details)
	if err != nil || string(raw) != `{"modules":{"public":"1.2"}}` {
		t.Fatalf("expected only modules, got %s (%v)", raw, err)
	}
}
