package portal

import (
	"encoding/json"
	"slices"
	"strings"
)

const maxEventTagLength = 255

func readSDKTags(raw json.RawMessage) map[string]string {
	var document map[string]json.RawMessage
	if len(raw) == 0 {
		return nil
	}
	if json.Unmarshal(raw, &document) != nil {
		var pairs []json.RawMessage
		if json.Unmarshal(raw, &pairs) != nil {
			return nil
		}
		document = make(map[string]json.RawMessage, len(pairs))
		for _, rawPair := range pairs {
			var pair []json.RawMessage
			if json.Unmarshal(rawPair, &pair) == nil && len(pair) == 2 {
				if key := sdkTagText(pair[0]); key != "" {
					document[key] = pair[1]
				}
			}
		}
	}

	tags := make(map[string]string, len(document))
	for key, rawValue := range document {
		if value := sdkTagText(rawValue); value != "" {
			tags[key] = value
		}
	}
	return tags
}

func sdkTagText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	switch string(raw) {
	case "true":
		return "True"
	case "false":
		return "False"
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

func limitEventTag(value string) string {
	value = strings.ReplaceAll(value, "\x00", "")
	runes := []rune(value)
	if len(runes) > maxEventTagLength {
		return string(runes[:maxEventTagLength])
	}
	return value
}

func (policy EventScrubPolicy) eventTags(item event) map[string]string {
	tags := make(map[string]string, len(item.Tags)+2)
	rawKeys := make([]string, 0, len(item.Tags))
	for key := range item.Tags {
		rawKeys = append(rawKeys, key)
	}
	slices.Sort(rawKeys)
	for _, rawKey := range rawKeys {
		key := limitEventTag(rawKey)
		value := limitEventTag(policy.scrubStringField(rawKey, item.Tags[rawKey]))
		if key != "" && value != "" {
			tags[key] = value
		}
	}
	if item.Environment != "" {
		tags["environment"] = item.Environment
	}
	if item.Release != "" {
		tags["release"] = item.Release
	}
	return tags
}
