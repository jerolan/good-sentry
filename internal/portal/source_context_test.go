package portal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSourceExcerpt(t *testing.T) {
	source := "outside\n1\r\n2\n3\n4\n\ncurrent\n6\n7\n8\n9\n10\noutside"
	excerpt := sourceContext(source, 7)
	if excerpt == nil || excerpt.Line != "current" || strings.Join(excerpt.Before, ",") != "1,2,3,4," || strings.Join(excerpt.After, ",") != "6,7,8,9,10" {
		t.Fatalf("wrong source lines: %+v", excerpt)
	}
	if sourceContext(source, 14) != nil || sourceContext("", 1) != nil || sourceContext(strings.Repeat("x", 8193), 1) != nil {
		t.Fatal("accepted missing or oversized source lines")
	}
	policy, err := ParseEventScrubPolicy(`{"enabled":true,"sensitive_keys":["context_line","pre_context","post_context"]}`)
	if err != nil {
		t.Fatal(err)
	}
	frames := []frame{{Line: 7, source: excerpt}}
	data, err := json.Marshal(policy.scrubFrames(frames))
	if err != nil || strings.Contains(string(data), "current") || strings.Contains(string(data), `"10"`) || frames[0].source.Line != "current" {
		t.Fatalf("source scrubbing failed: %s", data)
	}
}

func TestSavedSourceDisplay(t *testing.T) {
	raw := json.RawMessage(`{"exception":{"values":[{"type":"Error","value":"sample","stacktrace":{"frames":[{"lineno":12,"context_line":"sample text","pre_context":["before"],"post_context":["after"]}]}}]}}`)
	item := decodeStoredEvent(event{}, raw, nil)
	if len(item.Frames) != 1 {
		t.Fatal("missing frame")
	}
	lines := item.Frames[0].SourceLines()
	if len(lines) != 3 || lines[0].Number != 11 || !lines[1].Current || lines[1].Text != "sample text" || lines[2].Number != 13 {
		t.Fatalf("incorrect source lines: %+v", lines)
	}
	var incoming frame
	if err := json.Unmarshal([]byte(`{"lineno":12,"context_line":"unverified"}`), &incoming); err != nil || incoming.source != nil {
		t.Fatal("accepted stored context through incoming frame")
	}
}
