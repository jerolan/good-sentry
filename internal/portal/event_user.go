package portal

import "encoding/json"

// Limit the stored user to the public event fields. Arbitrary attributes
// belong in data, where the project policy also covers nested values.
func readEventUser(raw json.RawMessage) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil
	}
	user := eventUserStrings(fields, "id", "username", "email", "ip_address")
	var geo map[string]json.RawMessage
	if json.Unmarshal(fields["geo"], &geo) == nil && geo != nil {
		user["geo"], _ = json.Marshal(eventUserStrings(geo, "city", "country_code", "region", "subdivision"))
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(fields["data"], &data) == nil && data != nil {
		user["data"] = fields["data"]
	}
	return user
}

func eventUserStrings(fields map[string]json.RawMessage, keys ...string) map[string]json.RawMessage {
	result := make(map[string]json.RawMessage)
	for _, key := range keys {
		raw := fields[key]
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			var number json.Number
			if json.Unmarshal(raw, &number) != nil {
				continue
			}
			value = number.String()
		}
		result[key], _ = json.Marshal(value)
	}
	return result
}

func addEventUserTags(tags map[string]string, user map[string]json.RawMessage) {
	for _, key := range []string{"id", "username", "email"} {
		if value := limitEventTag(sdkTagText(user[key])); value != "" {
			tags["user."+key] = value
		}
	}
}

type eventUserSummary struct {
	Title, Label, Detail string
}

func (details *eventDetails) UserSummary() *eventUserSummary {
	if len(details.User) == 0 {
		return nil
	}
	summary := &eventUserSummary{Title: "Unknown User"}
	for _, key := range []string{"email", "ip_address", "id", "username"} {
		if text := sdkTagText(details.User[key]); text != "" {
			summary.Title = text
			break
		}
	}
	for _, field := range []struct{ key, label string }{{"id", "ID"}, {"username", "Username"}} {
		if text := sdkTagText(details.User[field.key]); text != "" && text != summary.Title {
			summary.Label, summary.Detail = field.label, text
			break
		}
	}
	return summary
}
