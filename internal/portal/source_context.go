package portal

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

type sourceExcerpt struct {
	Before []string `json:"pre_context"`
	Line   string   `json:"context_line"`
	After  []string `json:"post_context"`
}

// Source lines come only from the local map. Keep them out of frame decoding
// so incoming payloads cannot populate these fields.
func (f frame) MarshalJSON() ([]byte, error) {
	type fields frame
	return json.Marshal(struct {
		fields
		*sourceExcerpt
	}{fields(f), f.source})
}

func sourceContext(source string, line int) *sourceExcerpt {
	if line < 1 || line > len(source) {
		return nil
	}
	lines := make([]string, 0, 11)
	size := 0
	for n := 1; source != "" && n <= line+5; n++ {
		var text string
		text, source, _ = strings.Cut(source, "\n")
		if n < line-5 {
			continue
		}
		text = strings.TrimSuffix(text, "\r")
		size += len(text)
		if size > 8192 {
			return nil
		}
		lines = append(lines, text)
	}
	index := min(5, line-1)
	if index >= len(lines) {
		return nil
	}
	return &sourceExcerpt{Before: lines[:index:index], Line: lines[index], After: lines[index+1:]}
}

func (policy EventScrubPolicy) scrubSource(source *sourceExcerpt) *sourceExcerpt {
	if source == nil || !policy.enabled {
		return source
	}
	result := *source
	result.Before = slices.Clone(source.Before)
	result.After = slices.Clone(source.After)
	for i, text := range result.Before {
		result.Before[i] = policy.scrubStringField("pre_context", text)
	}
	result.Line = policy.scrubStringField("context_line", result.Line)
	for i, text := range result.After {
		result.After[i] = policy.scrubStringField("post_context", text)
	}
	return &result
}

// Only decode saved excerpts for display. Frames coming from the SDK
// still use the ingestion decoder and cannot inject a stored excerpt.
func loadSourceExcerpts(raw json.RawMessage, exceptions []sentryException) {
	if !bytes.Contains(raw, []byte(`"context_line"`)) {
		return
	}
	var saved struct {
		Values []struct {
			Stacktrace struct {
				Frames []json.RawMessage `json:"frames"`
			} `json:"stacktrace"`
		} `json:"values"`
	}
	if json.Unmarshal(raw, &saved) != nil || len(saved.Values) != len(exceptions) {
		return
	}
	for i, value := range saved.Values {
		frames := exceptions[i].Stacktrace.Frames
		if len(value.Stacktrace.Frames) != len(frames) {
			continue
		}
		for j, data := range value.Stacktrace.Frames {
			var excerpt sourceExcerpt
			if bytes.Contains(data, []byte(`"context_line"`)) && json.Unmarshal(data, &excerpt) == nil && frames[j].Line > 0 {
				frames[j].source = &excerpt
			}
		}
	}
}

type sourceLine struct {
	Number  int
	Text    string
	Current bool
}

func (f frame) SourceLines() []sourceLine {
	if f.source == nil {
		return nil
	}
	lines := make([]sourceLine, 0, len(f.source.Before)+1+len(f.source.After))
	for i, text := range f.source.Before {
		lines = append(lines, sourceLine{Number: f.Line - len(f.source.Before) + i, Text: text})
	}
	lines = append(lines, sourceLine{Number: f.Line, Text: f.source.Line, Current: true})
	for i, text := range f.source.After {
		lines = append(lines, sourceLine{Number: f.Line + i + 1, Text: text})
	}
	return lines
}
