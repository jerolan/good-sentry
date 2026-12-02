package portal

import "testing"

func TestLegacyPythonGroupingScrubsTheSelectedLocation(t *testing.T) {
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["transaction"]}`)
	if err != nil {
		t.Fatal(err)
	}
	item, err := parseEvent([]byte(`{
		"event_id":"cf4b3d9b23d646f9a4c059d497aa17d6","platform":"python",
		"transaction":"synthetic-route","culprit":"another-route",
		"exception":{"values":[{"type":"RuntimeError","value":"a synthetic exception"}]}
	}`), legacyStoreTransport)
	if err != nil {
		t.Fatal(err)
	}
	if !item.Grouping.UseReference || item.Grouping.Location != "synthetic-route" {
		t.Fatal("expected ordinary default grouping with the transaction alias")
	}
	_, attributes, _ := glitchTipV7EventData(policy.eventText(item))
	if attributes.transaction != "[Filtered]" {
		t.Fatal("expected the selected location to be scrubbed before grouping and storage")
	}
}

func TestLegacyPythonFingerprintLeavesCoercionOutsideGrouping(t *testing.T) {
	for _, raw := range []string{`[null]`, `["segment",1]`, `"malformed"`} {
		if _, ok := legacyPythonFingerprint([]byte(raw)); ok {
			t.Fatal("expected existing grouping fallback for non-string fingerprint parts")
		}
	}
}

func TestLegacyPythonRequestFallbackUsesScrubbedURL(t *testing.T) {
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["url"]}`)
	if err != nil {
		t.Fatal(err)
	}
	item, err := parseEvent([]byte(`{
		"event_id":"cf4b3d9b23d646f9a4c059d497aa17d6","platform":"python",
		"request":{"url":"https://fixture.invalid/example?ordinary=value"},
		"exception":{"values":[{"type":"RuntimeError","value":"a synthetic exception"}]}
	}`), legacyStoreTransport)
	if err != nil {
		t.Fatal(err)
	}
	if !item.Grouping.UseReference || item.Grouping.requestURL == "" {
		t.Fatal("expected a request fallback for ordinary legacy grouping")
	}
	for _, filtered := range []event{policy.eventText(item), item.withFilteredText()} {
		_, attributes, _ := glitchTipV7EventData(filtered)
		if attributes.transaction != "[Filtered]" {
			t.Fatal("expected the request URL to be scrubbed before grouping and storage")
		}
	}
}
