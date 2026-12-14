package portal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChainedErrorStorage(t *testing.T) {
	raw := []byte(`{"event_id":"1234567890abcdef1234567890abcdef","platform":"go","exception":{"values":[
		{"type":"Inner","value":"orchid","stacktrace":{"frames":[{"filename":"dir/orchid.go","function":"orchid","lineno":42}]}},
		{"type":"Outer","value":"checkout","stacktrace":{"frames":[{"filename":"checkout.go"}]}}
	]}}`)
	item, err := parseEvent(raw, envelopeTransport)
	if err != nil {
		t.Fatal(err)
	}
	data, attrs, _ := eventStorageData(item)
	if len(data.Exception.Values) != 2 || data.Exception.Values[0].Value != "orchid" ||
		data.Exception.Values[1].Value != "checkout" || attrs.title != "Outer: checkout" {
		t.Fatal("missing or reordered error chain")
	}
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["value","filename","function"]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, filtered := range []event{policy.eventFrames(policy.eventText(item)), fallbackEventPolicy.eventFrames(item.withFilteredText())} {
		data, attrs, _ := eventStorageData(filtered)
		payload, err := json.Marshal(data)
		if err != nil || strings.Contains(string(payload), "orchid") || strings.Contains(filtered.issueSearchText(attrs.title), "orchid") {
			t.Fatal("filtered cause reached storage or search")
		}
	}
	if !strings.Contains(item.issueSearchText(attrs.title), "orchid.go") {
		t.Fatal("missing cause in original search")
	}
}
