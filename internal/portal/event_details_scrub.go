package portal

import (
	"bytes"
	"encoding/json"
)

func (policy EventScrubPolicy) eventDetails(details *eventDetails) *eventDetails {
	if !policy.enabled || details == nil {
		return details
	}
	return decodeEventDetails(
		policy.scrubDetail(details.Contexts), policy.scrubDetail(details.Breadcrumbs),
		policy.scrubDetail(details.Extra), policy.scrubDetail(details.User),
		policy.scrubDetail(details.Request),
	)
}

func (policy EventScrubPolicy) scrubDetail(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil
	}
	updated, _ := json.Marshal(policy.scrubNode(document, 0))
	return updated
}

func (policy EventScrubPolicy) scrubNode(node any, depth int) any {
	if depth > 48 {
		return policy.placeholder
	}
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			value[key] = policy.scrubField(key, child, depth+1)
		}
	case []any:
		for i, child := range value {
			if pair, ok := child.([]any); ok && len(pair) >= 2 {
				if name, ok := pair[0].(string); ok {
					pair[1] = policy.scrubField(name, pair[1], depth+1)
					continue
				}
			}
			value[i] = policy.scrubNode(child, depth+1)
		}
	case string:
		return policy.scrubText(value)
	}
	return node
}

func (policy EventScrubPolicy) scrubField(key string, value any, depth int) any {
	if policy.sensitiveKey(key) {
		return policy.placeholder
	}
	return policy.scrubNode(value, depth)
}
