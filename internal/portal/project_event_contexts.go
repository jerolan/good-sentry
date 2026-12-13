package portal

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
)

type sdkContextFields struct {
	requiredStrings string
	strings         string
	integers        string
	numbers         string
	booleans        string
	objects         string
	collections     string
}

// Known context types have a public display contract. The raw export always
// reads the stored event without applying the display projection.
var sdkDetailContextFields = map[string]sdkContextFields{
	"browser": {requiredStrings: "name", strings: "version"},
	"app": {
		strings:  "app_start_time device_app_hash build_type app_identifier app_name app_version app_build",
		integers: "app_memory",
		booleans: "in_foreground",
	},
	"device": {
		strings:  "name family model model_id arch orientation manufacturer brand screen_resolution boot_time timezone language cpu_description device_type battery_status device_unique_identifier",
		integers: "screen_height_pixels screen_width_pixels memory_size free_memory usable_memory storage_size free_storage external_storage_size external_free_storage processor_count",
		numbers:  "battery_level screen_density screen_dpi processor_frequency",
		booleans: "online charging low_memory simulator supports_vibration supports_accelerometer supports_gyroscope supports_audio supports_location_service",
	},
	"os": {
		requiredStrings: "name",
		strings:         "version build kernel_version theme raw_description",
		booleans:        "rooted",
	},
	"runtime": {strings: "name version raw_description"},
	"trace": {
		requiredStrings: "trace_id span_id",
		strings:         "parent_span_id op status origin",
		numbers:         "exclusive_time client_sample_rate",
		objects:         "dynamic_sampling_context",
		collections:     "tags",
	},
}

// Normalize new app and browser contexts after scrubbing. Do not change
// custom contexts or mutate the event supplied by the caller.
func storedSDKContexts(contexts map[string]json.RawMessage) map[string]json.RawMessage {
	if contexts["app"] == nil && contexts["browser"] == nil {
		return contexts
	}
	result := maps.Clone(contexts)
	for _, name := range []string{"app", "browser"} {
		var item map[string]json.RawMessage
		if json.Unmarshal(contexts[name], &item) != nil || item == nil {
			continue
		}
		var explicit string
		if raw, ok := item["type"]; ok && (json.Unmarshal(raw, &explicit) != nil || explicit != name) {
			continue
		}
		item["type"] = json.RawMessage(`"` + name + `"`)
		if data, err := json.Marshal(sdkDetailContextFields[name].project(item)); err == nil {
			result[name] = data
		}
	}
	return result
}

func normalizedSDKDetailContexts(raw json.RawMessage) any {
	var contexts map[string]json.RawMessage
	if json.Unmarshal(raw, &contexts) != nil || contexts == nil {
		return raw
	}
	items := make(map[string]map[string]json.RawMessage, len(contexts))
	defaultTypes := true
	for name, value := range contexts {
		var item map[string]json.RawMessage
		if json.Unmarshal(value, &item) != nil || item == nil {
			defaultTypes = false
			continue
		}
		items[name] = item
	}
	result := make(map[string]any, len(contexts))
	for name, value := range contexts {
		result[name] = value
		item := items[name]
		if item == nil {
			continue
		}
		var kind string
		if category, exists := item["type"]; exists {
			if json.Unmarshal(category, &kind) != nil {
				continue
			}
		} else if _, known := sdkDetailContextFields[name]; defaultTypes && known {
			kind = name
			item["type"] = json.RawMessage(`"` + name + `"`)
		}
		fields, known := sdkDetailContextFields[kind]
		if !known {
			continue
		}
		result[name] = fields.project(item)
	}
	return result
}

func (fields sdkContextFields) project(item map[string]json.RawMessage) map[string]json.RawMessage {
	result := map[string]json.RawMessage{"type": item["type"]}
	for _, key := range strings.Fields(fields.requiredStrings) {
		if !addSDKContextField(result, item, key, new(string)) {
			return item
		}
	}
	for _, group := range []struct {
		names string
		check any
	}{
		{fields.strings, new(string)}, {fields.integers, new(int64)},
		{fields.numbers, new(float64)}, {fields.booleans, new(bool)},
		{fields.objects, new(map[string]json.RawMessage)}, {fields.collections, nil},
	} {
		for _, key := range strings.Fields(group.names) {
			if value := item[key]; len(value) != 0 && !bytes.Equal(value, []byte("null")) {
				if !addSDKContextField(result, item, key, group.check) {
					return item
				}
			}
		}
	}
	return result
}

func addSDKContextField(result, item map[string]json.RawMessage, key string, check any) bool {
	value := item[key]
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return false
	}
	if check == nil {
		if value[0] != '{' && value[0] != '[' {
			return false
		}
	} else if json.Unmarshal(value, check) != nil {
		return false
	}
	result[key] = value
	return true
}
