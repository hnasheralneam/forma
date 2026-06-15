package registry

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// maxLogEntries caps how many execution log entries are retained per tool
const maxLogEntries = 50

// ExecutionLogEntry represents a single recorded execution of a tool (test run or real invocation)
type ExecutionLogEntry struct {
	Timestamp  time.Time      `json:"timestamp"`
	ToolName   string         `json:"tool_name"`
	Mode       string         `json:"mode"` // "test" | "invocation" | "ui_invocation"
	Input      map[string]any `json:"input,omitempty"`
	Stdout     string         `json:"stdout"`
	Stderr     string         `json:"stderr"`
	ExitCode   int            `json:"exit_code"`
	DurationMs int64          `json:"duration_ms"`
	TimedOut   bool           `json:"timed_out"`
	Success    bool           `json:"success"`
	Error      string         `json:"error,omitempty"`
	Step       int            `json:"step,omitempty"`
}

// AppendExecutionLog appends an execution log entry for a tool, keeping only the most recent maxLogEntries entries.
func AppendExecutionLog(logsDir, toolName string, entry ExecutionLogEntry) error {
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return fmt.Errorf("failed to create logs directory: %w", err)
	}

	logPath := filepath.Join(logsDir, toolName+".jsonl")

	entries, err := readLogEntries(logPath)
	if err != nil {
		return err
	}

	entries = append(entries, entry)
	if len(entries) > maxLogEntries {
		entries = entries[len(entries)-maxLogEntries:]
	}

	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("failed to open execution log: %w", err)
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			return fmt.Errorf("failed to write execution log entry: %w", err)
		}
	}

	return nil
}

// ReadExecutionLogs returns up to `limit` most recent execution log entries for a tool, newest last.
// A missing log file returns an empty slice with no error.
func ReadExecutionLogs(logsDir, toolName string, limit int) ([]ExecutionLogEntry, error) {
	logPath := filepath.Join(logsDir, toolName+".jsonl")

	entries, err := readLogEntries(logPath)
	if err != nil {
		return nil, err
	}

	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	return entries, nil
}

func readLogEntries(logPath string) ([]ExecutionLogEntry, error) {
	f, err := os.Open(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []ExecutionLogEntry{}, nil
		}
		return nil, fmt.Errorf("failed to open execution log: %w", err)
	}
	defer f.Close()

	var entries []ExecutionLogEntry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e ExecutionLogEntry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		entries = append(entries, e)
	}

	return entries, nil
}
