package registry

import "testing"

func TestSynthesizeTestInput(t *testing.T) {
	manifest := ToolManifest{
		Name: "demo_tool",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"email": map[string]any{
					"type":        "string",
					"description": "User email address",
				},
				"count": map[string]any{
					"type": "integer",
				},
				"enabled": map[string]any{
					"type": "boolean",
				},
				"tags": map[string]any{
					"type": "array",
				},
				"options": map[string]any{
					"type": "object",
				},
				"mode": map[string]any{
					"type": "string",
					"enum": []any{"fast", "slow"},
				},
				"label": map[string]any{
					"type":    "string",
					"default": "preset",
				},
				"plain": map[string]any{
					"type": "string",
				},
			},
		},
	}

	input := SynthesizeTestInput(manifest)

	if input["email"] != "test@example.com" {
		t.Errorf("expected email heuristic value, got %v", input["email"])
	}
	if input["count"] != 1 {
		t.Errorf("expected count to be 1, got %v", input["count"])
	}
	if input["enabled"] != true {
		t.Errorf("expected enabled to be true, got %v", input["enabled"])
	}
	if arr, ok := input["tags"].([]any); !ok || len(arr) != 0 {
		t.Errorf("expected tags to be empty array, got %v", input["tags"])
	}
	if obj, ok := input["options"].(map[string]any); !ok || len(obj) != 0 {
		t.Errorf("expected options to be empty object, got %v", input["options"])
	}
	if input["mode"] != "fast" {
		t.Errorf("expected mode to use first enum value, got %v", input["mode"])
	}
	if input["label"] != "preset" {
		t.Errorf("expected label to use default value, got %v", input["label"])
	}
	if input["plain"] != "test" {
		t.Errorf("expected plain string to fall back to 'test', got %v", input["plain"])
	}
}
