package registry

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverAndRun(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-tools-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	toolDir := filepath.Join(tmpDir, "test_echo")
	if err := os.MkdirAll(toolDir, 0755); err != nil {
		t.Fatalf("failed to create tool dir: %v", err)
	}

	manifestContent := `
name: test_echo
description: "A test tool that echoes input back"
execution_command: "cat"
input_schema:
  type: object
  properties:
    msg:
      type: string
`
	if err := os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}

	reg := NewRegistry(tmpDir)
	if err := reg.Discover(); err != nil {
		t.Fatalf("failed to discover tools: %v", err)
	}

	tool, ok := reg.GetTool("test_echo")
	if !ok {
		t.Fatalf("expected tool test_echo to be found")
	}

	if tool.Manifest.Description != "A test tool that echoes input back" {
		t.Errorf("unexpected description: %s", tool.Manifest.Description)
	}

	// Now run the tool (it executes 'cat', which should just echo the stdin JSON back)
	ctx := context.Background()
	input := map[string]any{"msg": "hello world"}
	output, err := RunTool(ctx, tool, input)
	if err != nil {
		t.Fatalf("failed to run tool: %v", err)
	}

	var outMap map[string]any
	importJSON := []byte(output)
	if err := json.Unmarshal(importJSON, &outMap); err != nil {
		t.Fatalf("failed to parse output JSON: %v", err)
	}

	if outMap["msg"] != "hello world" {
		t.Errorf("expected msg to be 'hello world', got '%v'", outMap["msg"])
	}
}
