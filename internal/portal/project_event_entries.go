package portal

import "encoding/json"

type projectEventEntry struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

func projectEventEntries(payload map[string]json.RawMessage) []projectEventEntry {
	entries := make([]projectEventEntry, 0, 5)
	if value := projectExceptionEntry(payload["exception"]); value != nil {
		entries = append(entries, projectEventEntry{"exception", value})
	}
	if value := projectEntryObject(payload["breadcrumbs"]); projectEntryValues(value) != nil {
		entries = append(entries, projectEventEntry{"breadcrumbs", value})
	}
	if value := projectEntryObject(payload["logentry"]); len(value) != 0 {
		entries = append(entries, projectEventEntry{"message", value})
	} else if value, _ := sentryMessageText(payload["message"]); value != "" {
		entries = append(entries, projectEventEntry{"message", map[string]string{"formatted": value}})
	}
	if value := projectEntryObject(payload["request"]); len(value) != 0 {
		entries = append(entries, projectEventEntry{"request", projectRequestEntry(value)})
	}
	if value := projectEntryObject(payload["csp"]); len(value) != 0 {
		entries = append(entries, projectEventEntry{"csp", value})
	}
	return entries
}

func projectEntryObject(raw json.RawMessage) map[string]json.RawMessage {
	var value map[string]json.RawMessage
	_ = json.Unmarshal(raw, &value)
	return value
}

func projectEntryValues(value map[string]json.RawMessage) []json.RawMessage {
	var values []json.RawMessage
	_ = json.Unmarshal(value["values"], &values)
	return values
}

var projectRequestFields = map[string]string{
	"apiTarget": "api_target", "bodySize": "body_size", "cookies": "cookies", "data": "data",
	"env": "env", "fragment": "fragment", "method": "method", "protocol": "protocol", "url": "url",
	"headers": "headers", "query": "query_string",
}

func projectRequestEntry(source map[string]json.RawMessage) map[string]any {
	result := make(map[string]any, len(projectRequestFields)+1)
	for name, key := range projectRequestFields {
		result[name] = source[key]
	}
	result["inferredContentType"] = nil
	var headers [][]json.RawMessage
	if json.Unmarshal(source["headers"], &headers) == nil {
		for _, pair := range headers {
			if len(pair) == 2 && eventLabel(pair[0]) == "Content-Type" {
				result["inferredContentType"] = pair[1]
				break
			}
		}
	}
	return result
}

func projectExceptionEntry(raw json.RawMessage) map[string]any {
	source := projectEntryObject(raw)
	values := projectEntryValues(source)
	if values == nil {
		return nil
	}
	exceptions := make([]any, 0, len(values))
	hasSystemFrames := false
	for _, encoded := range values {
		exception := projectEntryObject(encoded)
		stack := projectEntryObject(exception["stacktrace"])
		var frames []map[string]json.RawMessage
		if json.Unmarshal(stack["frames"], &frames) != nil || frames == nil {
			exceptions = append(exceptions, encoded)
			continue
		}
		visibleFrames := make([]map[string]any, 0, len(frames))
		for _, item := range frames {
			frame := projectEventFrame(item)
			visibleFrames = append(visibleFrames, frame)
			hasSystemFrames = hasSystemFrames || string(item["in_app"]) == "true"
		}
		projected := make(map[string]any, len(exception))
		for key, value := range exception {
			projected[key] = value
		}
		renderedStack := make(map[string]any, len(stack))
		for key, value := range stack {
			renderedStack[key] = value
		}
		renderedStack["frames"] = visibleFrames
		projected["stacktrace"] = renderedStack
		exceptions = append(exceptions, projected)
	}
	return map[string]any{"values": exceptions, "hasSystemFrames": hasSystemFrames}
}

var projectEventFrameNames = map[string]string{
	"abs_path": "absPath", "colno": "colNo", "lineno": "lineNo", "in_app": "inApp",
}

func projectEventFrame(source map[string]json.RawMessage) map[string]any {
	result := make(map[string]any, len(source)+1)
	for key, value := range source {
		if publicName, renamed := projectEventFrameNames[key]; renamed {
			key = publicName
		}
		result[key] = value
	}
	if _, numbered := result["lineNo"]; numbered {
		delete(result, "pre_context")
		delete(result, "post_context")
		if _, hasContext := result["context"]; !hasContext {
			result["context"] = projectFrameContext(source)
		}
	}
	return result
}

func projectFrameContext(source map[string]json.RawMessage) [][]any {
	lines := make([][]any, 0)
	var number *int
	_ = json.Unmarshal(source["lineno"], &number)
	if number == nil {
		return lines
	}
	var before, after []json.RawMessage
	_ = json.Unmarshal(source["pre_context"], &before)
	_ = json.Unmarshal(source["post_context"], &after)
	current := source["context_line"]
	if len(before) == 0 && len(after) == 0 && (len(current) == 0 || string(current) == "null") {
		return lines
	}
	for offset, line := range before {
		lines = append(lines, []any{*number - len(before) + offset, line})
	}
	lines = append(lines, []any{*number, current})
	for offset, line := range after {
		lines = append(lines, []any{*number + offset + 1, line})
	}
	return lines
}
