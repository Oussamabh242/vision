package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

func parseToolArgs(args string) (map[string]any, error) {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return nil, fmt.Errorf("empty arguments")
	}

	parsed := map[string]any{}
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		return parsed, nil
	}

	// Fallback for models that send raw string instead of JSON.
	return map[string]any{"query": trimmed}, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				return strings.TrimSpace(t)
			}
		default:
			s := strings.TrimSpace(fmt.Sprintf("%v", t))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}
