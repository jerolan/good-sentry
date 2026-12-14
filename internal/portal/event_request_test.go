package portal

import (
	"encoding/json"
	"testing"
)

func TestRequestPolicyAppliesToDecodedQueryKeys(t *testing.T) {
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["tenant_code"]}`)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"query_string":"topic=pear&tenant_code=orchard&topic=red+apple","headers":{"Content-Type":["application/json"]}}`)
	details := policy.eventDetails(decodeEventDetails(nil, nil, nil, nil, raw))
	var pairs [][2]string
	if json.Unmarshal(details.Request["query_string"], &pairs) != nil || len(pairs) != 3 ||
		pairs[0] != [2]string{"tenant_code", "[Filtered]"} ||
		pairs[1] != [2]string{"topic", "pear"} || pairs[2] != [2]string{"topic", "red apple"} {
		t.Fatal("expected a filtered query value and both ordinary topics")
	}
	if string(details.Request["headers"]) != `[["Content-Type","application/json"]]` {
		t.Fatal("missing content type")
	}
}
