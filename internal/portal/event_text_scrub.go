package portal

import (
	"encoding/json"
	"slices"
)

type sdkMessageSource struct {
	message  json.RawMessage
	logentry json.RawMessage
}

func (source sdkMessageSource) text() string {
	message, _ := sentryMessageText(source.message)
	if message == "" {
		message, _ = sentryMessageText(source.logentry)
	}
	return message
}

func (policy EventScrubPolicy) eventText(item event) event {
	if !policy.enabled || item.CSP != nil {
		return item
	}
	if item.LogMessage != "" {
		source := sdkMessageSource{
			message:  policy.scrubDetail(item.sdkMessage.message),
			logentry: policy.scrubDetail(item.sdkMessage.logentry),
		}
		item.LogMessage = source.text()
	}
	if item.MessageOnly {
		item.Message = item.LogMessage
	} else {
		item.Message = policy.scrubStringField("value", item.Message)
		if item.Type != "" {
			item.Type = policy.scrubStringField("type", item.Type)
		}
	}
	item.causes = slices.Clone(item.causes)
	for i := range item.causes {
		cause := &item.causes[i]
		cause.Type = policy.scrubStringField("type", cause.Type)
		cause.Value = policy.scrubStringField("value", cause.Value)
	}
	if item.searchURL != "" {
		item.searchURL = policy.scrubStringField("url", item.searchURL)
	}
	if item.Grouping.locationField != "" {
		item.Grouping.Location = policy.scrubStringField(item.Grouping.locationField, item.Grouping.Location)
	}
	if item.Grouping.requestURL != "" {
		item.Grouping.requestURL = policy.scrubStringField("url", item.Grouping.requestURL)
	}
	return item
}

func (item event) withFilteredText() event {
	if item.CSP == nil {
		item.Message = "[Filtered]"
		item.searchURL = ""
		item.causes = slices.Clone(item.causes)
		for i := range item.causes {
			item.causes[i].Type = "[Filtered]"
			item.causes[i].Value = "[Filtered]"
		}
		if item.Grouping.requestURL != "" {
			item.Grouping.requestURL = "[Filtered]"
		}
		if item.Grouping.locationField != "" {
			item.Grouping.Location = "[Filtered]"
		}
		if !item.MessageOnly && item.Type != "" {
			item.Type = "[Filtered]"
		}
		if item.LogMessage != "" {
			item.LogMessage = "[Filtered]"
		}
	}
	return item
}
