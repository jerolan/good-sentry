package portal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFrameVariablesBoundIndividualValues(t *testing.T) {
	exact := strings.Repeat("é", frameVariableLimit)
	data, _ := json.Marshal(map[string]any{"vars": map[string]any{"exact": exact, "over": exact + "x", "nested": []string{strings.Repeat("a", 16381)}, "step": "checkout"}})
	var f frame
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if json.Unmarshal(f.Variables, &got) != nil || got["exact"] != exact || got["step"] != "checkout" || got["over"] != "[Truncated: 16385 bytes]" || got["nested"] != "[Truncated: 16385 bytes]" {
		t.Fatal("expected independent string and array limits")
	}
	if len(fallbackEventPolicy.scrubFrames([]frame{f})[0].Variables) != 0 {
		t.Fatal("invalid policy retained frame variables")
	}
	if frameVariableSize(map[string]any{"a": "é", "b": "😀"}) != 36 {
		t.Fatal("expected escaped Unicode and separator spaces")
	}
}
