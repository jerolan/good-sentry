package portal

import (
	"strings"
	"testing"
)

func TestTransactionSearchUsesScrubbedText(t *testing.T) {
	payload := []byte(`{"event_id":"1234567890abcdef1234567890abcdef","platform":"go","transaction":"juniper checkout","exception":{"values":[{"type":"Error","value":"payment"}]}}`)
	item, err := parseEvent(payload, envelopeTransport)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["transaction"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(item.issueSearchText("payment"), "juniper checkout") {
		t.Fatal("missing transaction")
	}
	for _, filtered := range []event{policy.eventText(item), item.withFilteredText()} {
		if strings.Contains(filtered.issueSearchText("payment"), "juniper") {
			t.Fatal("indexed a filtered transaction")
		}
	}
}

func TestIssueURLSearch(t *testing.T) {
	payload := []byte(`{"event_id":"1234567890abcdef1234567890abcdef","platform":"go","request":{"url":"https://orchard.example.test/flower/pear?probe=hazelnut#walnut"},"exception":{"values":[{"type":"Error","value":"payment"}]}}`)
	item, err := parseEvent(payload, envelopeTransport)
	if err != nil {
		t.Fatal(err)
	}
	if text := item.issueSearchText("payment"); text != "payment https://orchard.example.test/flower/pear" {
		t.Fatalf("unexpected search text %q", text)
	}
	if item.Grouping.requestURL != "" {
		t.Fatal("changed grouping fallback")
	}
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["url"]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, filtered := range []event{policy.eventText(item), item.withFilteredText()} {
		if strings.Contains(filtered.issueSearchText("payment"), "orchard") {
			t.Fatal("indexed a filtered request URL")
		}
	}
}
