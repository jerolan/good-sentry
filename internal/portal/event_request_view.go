package portal

import (
	"encoding/json"
	"net/url"
)

type eventRequestView struct {
	Method, URL, Link string
	Headers, Query    [][2]string
	Body              json.RawMessage
	Environment       map[string]json.RawMessage
	Fields            any // Object or list for the structured body view.
}

func (details *eventDetails) RequestView() *eventRequestView {
	fields := details.Request
	if len(fields) == 0 {
		return nil
	}
	view := &eventRequestView{
		Method: "GET", Body: fields["data"], Environment: projectEntryObject(fields["env"]),
		Query:   eventRequestPairs(fields["query_string"], true),
		Headers: eventRequestPairs(fields["headers"], false),
	}
	if method := sdkTagText(fields["method"]); method != "" {
		view.Method = method
	}
	view.URL = sdkTagText(fields["url"])
	if u, err := url.Parse(view.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil {
		view.Link = view.URL
	}
	if len(view.Body) > 0 {
		switch view.Body[0] {
		case '{':
			view.Fields = projectEntryObject(view.Body)
		case '[':
			var items []json.RawMessage
			if json.Unmarshal(view.Body, &items) == nil {
				view.Fields = items
			}
		}
	}
	return view
}

func requestDisplayValue(raw json.RawMessage) string {
	var text string
	if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}
