package portal

import (
	"encoding/json"
	"testing"
)

func TestStoredNamedBrowserContexts(t *testing.T) {
	input := map[string]json.RawMessage{
		"secondary": json.RawMessage(`{"type":"device","online":false,"extra":1}`),
		"replay":    json.RawMessage(`{"type":"browser","name":"Embedded","extra":1}`),
		"custom":    json.RawMessage(`{"type":"flow","extra":1}`),
		"app":       json.RawMessage(`{"type":null,"extra":1}`),
	}
	got := storedSDKContexts(input, true)
	for key, want := range map[string]string{
		"secondary": `{"online":false,"type":"device"}`,
		"replay":    `{"name":"Embedded","type":"browser"}`,
		"custom":    `{"type":"flow","extra":1}`,
		"app":       `{"type":null,"extra":1}`,
	} {
		if string(got[key]) != want {
			t.Errorf("%s = %s, want %s", key, got[key], want)
		}
	}
	if string(input["secondary"]) != `{"type":"device","online":false,"extra":1}` {
		t.Fatal("original context changed")
	}
	if string(storedSDKContexts(input, false)["secondary"]) != string(input["secondary"]) {
		t.Fatal("changed named device on other SDKs")
	}
}
