package portal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const frameVariableLimit = 16 * 1024

// The limit counts characters for plain strings. For containers it counts
// the ASCII JSON representation with a space after each separator.
func frameVariableSize(value any) int {
	if s, ok := value.(string); ok {
		return utf8.RuneCountInString(s)
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(value) != nil {
		return frameVariableLimit + 1
	}
	size := 0
	quoted, escaped := false, false
	for _, r := range string(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})) {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case !quoted && (r == ',' || r == ':'):
			size++
		case r > 0xffff:
			size += 11
		case r >= 127:
			size += 5
		}
		size++
	}
	return size
}

func readFrameVariables(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&values) != nil || values == nil {
		return nil
	}
	for key, value := range values {
		switch value.(type) {
		case string, []any, map[string]any:
			if size := frameVariableSize(value); size > frameVariableLimit {
				values[key] = fmt.Sprintf("[Truncated: %d bytes]", size)
			}
		default:
			delete(values, key)
		}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return nil
	}
	return data
}
