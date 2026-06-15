package registry

import (
	"os"
	"testing"
	"time"
)

func TestAppendAndReadExecutionLogs(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-logs-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	for i := 0; i < 3; i++ {
		entry := ExecutionLogEntry{
			Timestamp: time.Now(),
			ToolName:  "demo_tool",
			Mode:      "test",
			Stdout:    "ok",
			Success:   true,
			ExitCode:  0,
		}
		if err := AppendExecutionLog(tmpDir, "demo_tool", entry); err != nil {
			t.Fatalf("AppendExecutionLog failed: %v", err)
		}
	}

	logs, err := ReadExecutionLogs(tmpDir, "demo_tool", 5)
	if err != nil {
		t.Fatalf("ReadExecutionLogs failed: %v", err)
	}
	if len(logs) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(logs))
	}

	// limit should return only the most recent entries
	limited, err := ReadExecutionLogs(tmpDir, "demo_tool", 2)
	if err != nil {
		t.Fatalf("ReadExecutionLogs failed: %v", err)
	}
	if len(limited) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(limited))
	}
}

func TestReadExecutionLogsMissingFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-logs-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logs, err := ReadExecutionLogs(tmpDir, "does_not_exist", 5)
	if err != nil {
		t.Fatalf("expected no error for missing log file, got %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected 0 entries, got %d", len(logs))
	}
}

func TestAppendExecutionLogRotation(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-logs-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	for i := 0; i < maxLogEntries+10; i++ {
		entry := ExecutionLogEntry{
			Timestamp: time.Now(),
			ToolName:  "rotating_tool",
			Mode:      "invocation",
			Success:   true,
		}
		if err := AppendExecutionLog(tmpDir, "rotating_tool", entry); err != nil {
			t.Fatalf("AppendExecutionLog failed: %v", err)
		}
	}

	logs, err := ReadExecutionLogs(tmpDir, "rotating_tool", maxLogEntries+10)
	if err != nil {
		t.Fatalf("ReadExecutionLogs failed: %v", err)
	}
	if len(logs) != maxLogEntries {
		t.Fatalf("expected log to be capped at %d entries, got %d", maxLogEntries, len(logs))
	}
}
