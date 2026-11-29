package models

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
)

var kindNames = map[reflect.Kind]string{reflect.Map: "object", reflect.Slice: "array", reflect.String: "string", reflect.Bool: "boolean", reflect.Float64: "number"}

func schemaMismatch(schema json.RawMessage, answer string) string {
	var s, v any
	if json.Unmarshal([]byte(answer), &v) != nil {
		return "the answer is not valid JSON"
	}
	json.Unmarshal(schema, &s)
	return mismatchAt(s, v, "$")
}

func jsonKind(v any) string {
	if f, ok := v.(float64); ok && f == float64(int64(f)) {
		return "integer"
	}
	return kindNames[reflect.ValueOf(v).Kind()]
}

func mismatchAt(schema, v any, path string) string {
	s, _ := schema.(map[string]any)
	if want, _ := s["type"].(string); want != "" && want != jsonKind(v) && !(want == "number" && jsonKind(v) == "integer") {
		return fmt.Sprintf("%s is %s, want %s", path, jsonKind(v), want)
	}
	if enum, ok := s["enum"].([]any); ok && !slices.Contains(enum, v) {
		return fmt.Sprintf("%s is not one of the allowed values", path)
	}
	switch x := v.(type) {
	case map[string]any:
		required, _ := s["required"].([]any)
		for _, key := range required {
			if _, ok := x[key.(string)]; !ok {
				return fmt.Sprintf("%s lacks %q", path, key)
			}
		}
		props, _ := s["properties"].(map[string]any)
		for key, e := range x {
			sub, known := props[key]
			if m := mismatchAt(sub, e, path+"."+key); known && m != "" {
				return m
			} else if !known && s["additionalProperties"] == false {
				return fmt.Sprintf("%s has the unexpected key %q", path, key)
			}
		}
	case []any:
		if limit, ok := s["maxItems"].(float64); ok && float64(len(x)) > limit {
			return fmt.Sprintf("%s has more than %d items", path, int(limit))
		}
		for i, e := range x {
			if m := mismatchAt(s["items"], e, fmt.Sprintf("%s[%d]", path, i)); m != "" {
				return m
			}
		}
	}
	return ""
}
