package portal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExtraPolicyKeepsNumbersAndWithholdsUnvisitedData(t *testing.T) {
	policy, err := ParseEventScrubPolicy(`{"enabled":true}`)
	if err != nil {
		t.Fatal(err)
	}
	extra := `{"count":9007199254740993,"branch":` + strings.Repeat(`{"child":`, 52) + `{"authToken":"synthetic"}` + strings.Repeat("}", 52) + "}"
	details := decodeEventDetails(nil, nil, []byte(extra), nil, nil)
	data, err := json.Marshal(policy.eventDetails(details))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "synthetic") || !strings.Contains(string(data), "[Filtered]") || !strings.Contains(string(data), "9007199254740993") {
		t.Fatal("expected a filtered branch and the original integer")
	}
}
