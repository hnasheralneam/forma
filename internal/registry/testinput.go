package registry

import "strings"

// SynthesizeTestInput builds a plausible input map from a tool's input_schema for use as a
// smoke-test invocation when the caller doesn't supply explicit test_input.
func SynthesizeTestInput(manifest ToolManifest) map[string]any {
	input := make(map[string]any)

	properties, _ := manifest.InputSchema["properties"].(map[string]any)
	for name, propVal := range properties {
		prop, ok := propVal.(map[string]any)
		if !ok {
			continue
		}
		input[name] = synthesizeValue(name, prop)
	}

	return input
}

func synthesizeValue(name string, prop map[string]any) any {
	if def, ok := prop["default"]; ok {
		return def
	}

	if enumList, ok := prop["enum"].([]any); ok && len(enumList) > 0 {
		return enumList[0]
	}

	propType, _ := prop["type"].(string)
	switch strings.ToLower(propType) {
	case "string":
		return synthesizeStringValue(name, prop)
	case "number", "integer":
		return 1
	case "boolean":
		return true
	case "array":
		return []any{}
	case "object":
		return map[string]any{}
	default:
		return "test"
	}
}

func synthesizeStringValue(name string, prop map[string]any) string {
	lowerName := strings.ToLower(name)
	desc, _ := prop["description"].(string)
	lowerDesc := strings.ToLower(desc)
	hint := lowerName + " " + lowerDesc

	switch {
	case strings.Contains(hint, "email"):
		return "test@example.com"
	case strings.Contains(hint, "url") || strings.Contains(hint, "link"):
		return "https://example.com"
	case strings.Contains(hint, "path") || strings.Contains(hint, "file"):
		return "test.txt"
	case strings.Contains(hint, "name"):
		return "Test"
	case strings.Contains(hint, "date"):
		return "2024-01-01"
	case strings.Contains(hint, "color"):
		return "#00E5FF"
	default:
		return "test"
	}
}
