package portal

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
)

func readEventRequest(raw json.RawMessage) map[string]json.RawMessage {
	fields := projectEntryObject(raw)
	if len(fields) == 0 {
		return nil
	}
	result := make(map[string]json.RawMessage)
	for _, key := range projectRequestFields {
		value := fields[key]
		if len(value) == 0 || string(value) == "null" {
			continue
		}
		if key == "headers" || key == "query_string" {
			pairs := eventRequestPairs(value, key == "query_string")
			if len(pairs) != 0 {
				result[key], _ = json.Marshal(pairs)
			}
			continue
		}
		result[key] = value
	}
	return result
}

// Normalize pairs before applying the project policy so it can inspect each key.
func eventRequestPairs(raw json.RawMessage, query bool) [][2]string {
	if len(raw) == 0 {
		return nil
	}
	var pairs [][2]string
	switch raw[0] {
	case '"':
		var text string
		if !query || json.Unmarshal(raw, &text) != nil {
			return nil
		}
		values, err := url.ParseQuery(text)
		if err != nil {
			return nil
		}
		for key, list := range values {
			for _, value := range list {
				if value != "" {
					pairs = append(pairs, [2]string{key, value})
				}
			}
		}
	case '{':
		for key, value := range projectEntryObject(raw) {
			if !query && len(value) > 0 && value[0] == '[' {
				var values []json.RawMessage
				if json.Unmarshal(value, &values) != nil || len(values) == 0 {
					continue
				}
				value = values[0]
			}
			pairs = append(pairs, [2]string{key, sdkTagText(value)})
		}
	case '[':
		var rows [][]json.RawMessage
		if json.Unmarshal(raw, &rows) != nil {
			return nil
		}
		for _, row := range rows {
			if len(row) >= 2 {
				pairs = append(pairs, [2]string{sdkTagText(row[0]), sdkTagText(row[1])})
			}
		}
	}
	slices.SortFunc(pairs, func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return pairs
}
