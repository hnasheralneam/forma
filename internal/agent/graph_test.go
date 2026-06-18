package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"forma/internal/memory"
	"forma/internal/registry"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAgentLoop(t *testing.T) {
	// Create mock LLM server
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}

		var reqBody ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		callCount++

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		writeChunk := func(chunk ChatCompletionChunk) {
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\n", data)
			if flusher != nil {
				flusher.Flush()
			}
		}

		if callCount == 1 {
			// First call: Request the test_echo tool, streamed in pieces
			writeChunk(ChatCompletionChunk{Choices: []struct {
				Index        int        `json:"index"`
				Delta        ChunkDelta `json:"delta"`
				FinishReason *string    `json:"finish_reason"`
			}{{Index: 0, Delta: ChunkDelta{Role: "assistant", Content: "Let me check that using the echo tool."}}}})

			writeChunk(ChatCompletionChunk{Choices: []struct {
				Index        int        `json:"index"`
				Delta        ChunkDelta `json:"delta"`
				FinishReason *string    `json:"finish_reason"`
			}{{Index: 0, Delta: ChunkDelta{ToolCalls: []map[string]any{
				{
					"index": 0,
					"id":    "call_123",
					"type":  "function",
					"function": map[string]any{
						"name":      "test_echo",
						"arguments": `{"msg":"test message"}`,
					},
				},
			}}}}})

			finish := "tool_calls"
			writeChunk(ChatCompletionChunk{Choices: []struct {
				Index        int        `json:"index"`
				Delta        ChunkDelta `json:"delta"`
				FinishReason *string    `json:"finish_reason"`
			}{{Index: 0, FinishReason: &finish}}})
		} else {
			// Second call: Return final text answer verifying tool response
			lastMsg := reqBody.Messages[len(reqBody.Messages)-1]
			if lastMsg.Role != "tool" || lastMsg.ToolCallID != "call_123" {
				t.Errorf("Expected last message to be tool output from call_123, got role: %s, ID: %s", lastMsg.Role, lastMsg.ToolCallID)
			}

			writeChunk(ChatCompletionChunk{Choices: []struct {
				Index        int        `json:"index"`
				Delta        ChunkDelta `json:"delta"`
				FinishReason *string    `json:"finish_reason"`
			}{{Index: 0, Delta: ChunkDelta{Role: "assistant", Content: "The echo tool returned: " + lastMsg.Content}}}})

			finish := "stop"
			writeChunk(ChatCompletionChunk{Choices: []struct {
				Index        int        `json:"index"`
				Delta        ChunkDelta `json:"delta"`
				FinishReason *string    `json:"finish_reason"`
			}{{Index: 0, FinishReason: &finish}}})
		}

		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	// Set up temporary tools registry
	tmpDir, err := os.MkdirTemp("", "forma-agent-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	toolDir := filepath.Join(tmpDir, "test_echo")
	os.MkdirAll(toolDir, 0755)

	manifestContent := `
name: test_echo
description: "A test tool"
execution_command: "cat"
input_schema:
  type: object
`
	os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(manifestContent), 0644)

	reg := registry.NewRegistry(tmpDir)
	if err := reg.Discover(); err != nil {
		t.Fatalf("failed to discover tools: %v", err)
	}

	llm := NewLLMClient("mock-key", server.URL, "gpt-4o")

	fsMgr := &memory.FSManager{
		RootDir:     tmpDir,
		ConfigDir:   filepath.Join(tmpDir, "config"),
		SessionsDir: filepath.Join(tmpDir, "sessions"),
		DocsDir:     filepath.Join(tmpDir, "docs"),
		ToolsDir:    filepath.Join(tmpDir, "tools"),
		CacheDir:    filepath.Join(tmpDir, "cache"),
		LogsDir:     filepath.Join(tmpDir, "logs"),
	}
	os.MkdirAll(fsMgr.SessionsDir, 0755)
	os.MkdirAll(fsMgr.ToolsDir, 0755)
	os.MkdirAll(fsMgr.CacheDir, 0755)
	os.MkdirAll(fsMgr.LogsDir, 0755)

	ragStore, err := memory.NewRAGStore(fsMgr.CacheDir, "mock-key", server.URL)
	if err != nil {
		t.Fatalf("failed to create mock RAGStore: %v", err)
	}

	// Run agent loop
	ctx := context.Background()
	eventChan := make(chan Event, 10)
	history := []Message{{Role: "user", Content: "Hello"}}

	newHistory, err := RunAgentLoop(ctx, history, reg, llm, ragStore, fsMgr, eventChan)
	if err != nil {
		t.Fatalf("agent loop failed: %v", err)
	}

	// Verify events streamed
	var events []Event
	for ev := range eventChan {
		events = append(events, ev)
	}

	if len(events) < 5 {
		t.Fatalf("expected at least 5 events, got %d", len(events))
	}

	// Check event types
	hasStart := false
	hasEnd := false
	hasDone := false
	finalMsg := ""

	for _, ev := range events {
		switch ev.Type {
		case "tool_start":
			hasStart = true
			if !strings.Contains(ev.Content, "test_echo") {
				t.Errorf("expected tool_start payload to contain test_echo, got: %s", ev.Content)
			}
		case "tool_end":
			hasEnd = true
			if !strings.Contains(ev.Content, "test message") {
				t.Errorf("expected tool_end payload to contain 'test message', got: %s", ev.Content)
			}
		case "message":
			finalMsg = ev.Content
		case "done":
			hasDone = true
		}
	}

	if !hasStart || !hasEnd || !hasDone {
		t.Errorf("missing core events: start=%t, end=%t, done=%t", hasStart, hasEnd, hasDone)
	}

	if !strings.Contains(finalMsg, "test message") {
		t.Errorf("expected final message to contain 'test message', got: %s", finalMsg)
	}

	// Verify history updated
	if len(newHistory) != 4 { // User -> LLM(ToolCall) -> Tool(Result) -> LLM(Final)
		t.Errorf("expected history length 4, got %d", len(newHistory))
	}
}

func TestForma_TestToolAndReadLogs(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-test-tool")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	toolDir := filepath.Join(tmpDir, "tools", "echo_tool")
	os.MkdirAll(toolDir, 0755)

	manifestContent := `
name: echo_tool
description: "Echoes the 'msg' input back"
execution_command: "cat"
input_schema:
  type: object
  properties:
    msg:
      type: string
      description: message to echo
  required: [msg]
`
	os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(manifestContent), 0644)

	reg := registry.NewRegistry(filepath.Join(tmpDir, "tools"))
	if err := reg.Discover(); err != nil {
		t.Fatalf("failed to discover tools: %v", err)
	}

	fsMgr := &memory.FSManager{
		RootDir:  tmpDir,
		ToolsDir: filepath.Join(tmpDir, "tools"),
		LogsDir:  filepath.Join(tmpDir, "logs"),
	}
	os.MkdirAll(fsMgr.LogsDir, 0755)

	ctx := context.Background()

	// forma_test_tool with no explicit test_input should synthesize one from the schema
	output, err := handleNativeTool(ctx, "forma_test_tool", map[string]any{"tool_name": "echo_tool"}, reg, nil, fsMgr)
	if err != nil {
		t.Fatalf("forma_test_tool returned error: %v", err)
	}

	var entry registry.ExecutionLogEntry
	if err := json.Unmarshal([]byte(output), &entry); err != nil {
		t.Fatalf("failed to parse forma_test_tool output: %v", err)
	}

	if !entry.Success {
		t.Errorf("expected test execution to succeed, got entry: %+v", entry)
	}
	if entry.Input["msg"] != "test" {
		t.Errorf("expected synthesized msg input to be 'test', got %v", entry.Input)
	}
	if !strings.Contains(entry.Stdout, `"msg"`) {
		t.Errorf("expected stdout to echo back the input JSON, got: %s", entry.Stdout)
	}

	// forma_read_tool_logs should now return the entry we just wrote
	logsOutput, err := handleNativeTool(ctx, "forma_read_tool_logs", map[string]any{"tool_name": "echo_tool"}, reg, nil, fsMgr)
	if err != nil {
		t.Fatalf("forma_read_tool_logs returned error: %v", err)
	}

	var logsResp struct {
		ToolName string                       `json:"tool_name"`
		Logs     []registry.ExecutionLogEntry `json:"logs"`
	}
	if err := json.Unmarshal([]byte(logsOutput), &logsResp); err != nil {
		t.Fatalf("failed to parse forma_read_tool_logs output: %v", err)
	}

	if len(logsResp.Logs) != 1 {
		t.Fatalf("expected 1 log entry, got %d", len(logsResp.Logs))
	}
	if logsResp.Logs[0].Mode != "test" || !logsResp.Logs[0].Success {
		t.Errorf("unexpected log entry: %+v", logsResp.Logs[0])
	}
}

func TestForma_RegisterToolUILintWarnings(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-register-lint-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	fsMgr := &memory.FSManager{
		RootDir:  tmpDir,
		ToolsDir: filepath.Join(tmpDir, "tools"),
		LogsDir:  filepath.Join(tmpDir, "logs"),
	}
	os.MkdirAll(fsMgr.ToolsDir, 0755)
	os.MkdirAll(fsMgr.LogsDir, 0755)

	reg := registry.NewRegistry(fsMgr.ToolsDir)
	if err := reg.Discover(); err != nil {
		t.Fatalf("failed to discover tools: %v", err)
	}

	manifestYAML := `
name: quick_notes
description: "A simple notes tool"
execution_command: "cat"
input_schema:
  type: object
`
	uiJS := `async function loadNotes() {
  const result = await window.quick_notes_tool.list();
  localStorage.setItem('cache', JSON.stringify(result));
}`

	ctx := context.Background()
	output, err := handleNativeTool(ctx, "forma_register_tool", map[string]any{
		"tool_name":     "quick_notes",
		"manifest_yaml": manifestYAML,
		"ui_html":       "<div></div>",
		"ui_js":         uiJS,
	}, reg, nil, fsMgr)
	if err != nil {
		t.Fatalf("forma_register_tool returned error: %v", err)
	}

	var resp struct {
		Status         string   `json:"status"`
		RegisteredTool string   `json:"registered_tool"`
		UILintWarnings []string `json:"ui_lint_warnings"`
	}
	if err := json.Unmarshal([]byte(output), &resp); err != nil {
		t.Fatalf("failed to parse forma_register_tool output: %v", err)
	}

	if resp.Status != "success" || resp.RegisteredTool != "quick_notes" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if len(resp.UILintWarnings) != 2 {
		t.Errorf("expected 2 ui_lint_warnings (hallucinated window API + localStorage), got %d: %v", len(resp.UILintWarnings), resp.UILintWarnings)
	}
}

func TestForma_TestToolMultiStep(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "forma-test-tool-multistep")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	toolDir := filepath.Join(tmpDir, "tools", "counter_tool")
	os.MkdirAll(toolDir, 0755)

	// A tiny stateful backend: "add" appends `value` to count.txt (default 1),
	// "list" prints the current total. Both run with cwd = toolDir.
	scriptContent := `#!/bin/sh
input=$(cat)
action=$(echo "$input" | grep -o '"action":"[^"]*"' | head -1 | cut -d'"' -f4)
if [ "$action" = "add" ]; then
  value=$(echo "$input" | grep -o '"value":[0-9]*' | head -1 | cut -d: -f2)
  [ -z "$value" ] && value=1
  current=0
  [ -f count.txt ] && current=$(cat count.txt)
  echo $((current + value)) > count.txt
  echo "{\"status\":\"ok\",\"total\":$((current + value))}"
else
  total=0
  [ -f count.txt ] && total=$(cat count.txt)
  echo "{\"status\":\"ok\",\"total\":$total}"
fi
`
	if err := os.WriteFile(filepath.Join(toolDir, "backend.sh"), []byte(scriptContent), 0755); err != nil {
		t.Fatalf("failed to write backend script: %v", err)
	}

	manifestContent := `
name: counter_tool
description: "Tracks a running total"
execution_command: "sh backend.sh"
input_schema:
  type: object
`
	os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(manifestContent), 0644)

	reg := registry.NewRegistry(filepath.Join(tmpDir, "tools"))
	if err := reg.Discover(); err != nil {
		t.Fatalf("failed to discover tools: %v", err)
	}

	fsMgr := &memory.FSManager{
		RootDir:  tmpDir,
		ToolsDir: filepath.Join(tmpDir, "tools"),
		LogsDir:  filepath.Join(tmpDir, "logs"),
	}
	os.MkdirAll(fsMgr.LogsDir, 0755)

	ctx := context.Background()

	output, err := handleNativeTool(ctx, "forma_test_tool", map[string]any{
		"tool_name": "counter_tool",
		"test_steps": []any{
			map[string]any{"action": "add", "value": float64(5)},
			map[string]any{"action": "list"},
		},
	}, reg, nil, fsMgr)
	if err != nil {
		t.Fatalf("forma_test_tool returned error: %v", err)
	}

	var entries []registry.ExecutionLogEntry
	if err := json.Unmarshal([]byte(output), &entries); err != nil {
		t.Fatalf("failed to parse forma_test_tool output: %v", err)
	}

	if len(entries) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(entries))
	}
	if entries[0].Step != 0 || entries[1].Step != 1 {
		t.Errorf("expected steps 0 and 1, got %d and %d", entries[0].Step, entries[1].Step)
	}
	if !entries[0].Success || !entries[1].Success {
		t.Errorf("expected both steps to succeed, got: %+v / %+v", entries[0], entries[1])
	}
	if !strings.Contains(entries[1].Stdout, `"total":5`) {
		t.Errorf("expected second step to reflect the persisted write from the first step, got stdout: %s", entries[1].Stdout)
	}

	// forma_read_tool_logs should now contain both step entries
	logsOutput, err := handleNativeTool(ctx, "forma_read_tool_logs", map[string]any{"tool_name": "counter_tool"}, reg, nil, fsMgr)
	if err != nil {
		t.Fatalf("forma_read_tool_logs returned error: %v", err)
	}

	var logsResp struct {
		Logs []registry.ExecutionLogEntry `json:"logs"`
	}
	if err := json.Unmarshal([]byte(logsOutput), &logsResp); err != nil {
		t.Fatalf("failed to parse forma_read_tool_logs output: %v", err)
	}
	if len(logsResp.Logs) != 2 {
		t.Fatalf("expected 2 persisted log entries, got %d", len(logsResp.Logs))
	}
}

func TestSanitizeHistory(t *testing.T) {
	history := []Message{
		{Role: "user", Content: "Hello"},
		{Role: "user", Content: "World"},
		{Role: "system", Content: "First system directive"},
		{
			Role:    "assistant",
			Content: "Thinking...",
			ToolCalls: []ToolCall{
				{
					ID:   "call_abc",
					Type: "function",
					Function: ToolFunction{
						Name:      "test_tool",
						Arguments: "{}",
					},
				},
				{
					ID:   "call_xyz",
					Type: "function",
					Function: ToolFunction{
						Name:      "test_tool_2",
						Arguments: "{}",
					},
				},
			},
		},
		{Role: "tool", ToolCallID: "call_abc", Name: "test_tool", Content: "Success"},
		{Role: "system", Content: "Second system directive"},
	}

	sanitized := SanitizeHistory(history)

	// Expected results:
	// 1. One system message at the beginning merging both system contents
	// 2. One user message merging "Hello" and "World"
	// 3. One assistant message where "call_xyz" was stripped because it has no tool response, but "call_abc" is kept
	// 4. One tool message with "call_abc"

	if len(sanitized) != 4 {
		t.Fatalf("expected sanitized history to have length 4, got %d", len(sanitized))
	}

	if sanitized[0].Role != "system" || sanitized[0].Content != "First system directive\n\nSecond system directive" {
		t.Errorf("unexpected first system message: %+v", sanitized[0])
	}

	if sanitized[1].Role != "user" || sanitized[1].Content != "Hello\n\nWorld" {
		t.Errorf("unexpected user message: %+v", sanitized[1])
	}

	if sanitized[2].Role != "assistant" || len(sanitized[2].ToolCalls) != 1 || sanitized[2].ToolCalls[0].ID != "call_abc" {
		t.Errorf("unexpected assistant message: %+v", sanitized[2])
	}

	if sanitized[3].Role != "tool" || sanitized[3].ToolCallID != "call_abc" {
		t.Errorf("unexpected tool message: %+v", sanitized[3])
	}
}

// TestSanitizeHistory_InjectsThoughtSignature covers Gemini 3's requirement
// that the first function call in each step carry a thought_signature. When
// replaying history where the model's first tool call never received one
// (e.g. a cold-start turn), SanitizeHistory must inject Google's documented
// dummy value so the next request isn't rejected with a 400.
func TestSanitizeHistory_InjectsThoughtSignature(t *testing.T) {
	history := []Message{
		{Role: "user", Content: "do something"},
		{
			Role: "assistant",
			ToolCalls: []ToolCall{
				{ID: "call_1", Type: "function", Function: ToolFunction{Name: "forma_write_memory", Arguments: "{}"}},
				{ID: "call_2", Type: "function", Function: ToolFunction{Name: "forma_list_tools", Arguments: "{}"}},
			},
		},
		{Role: "tool", ToolCallID: "call_1", Name: "forma_write_memory", Content: "ok"},
		{Role: "tool", ToolCallID: "call_2", Name: "forma_list_tools", Content: "ok"},
	}

	sanitized := SanitizeHistory(history)

	var assistantMsg *Message
	for i := range sanitized {
		if sanitized[i].Role == "assistant" {
			assistantMsg = &sanitized[i]
		}
	}
	if assistantMsg == nil || len(assistantMsg.ToolCalls) != 2 {
		t.Fatalf("expected assistant message with 2 tool calls, got %+v", sanitized)
	}

	if sig := toolCallThoughtSignature(assistantMsg.ToolCalls[0]); sig != dummyThoughtSignature {
		t.Errorf("expected first tool call to get dummy thought_signature %q, got %q", dummyThoughtSignature, sig)
	}
	// Parallel calls after the first don't need one per Gemini's docs - we shouldn't fabricate it.
	if sig := toolCallThoughtSignature(assistantMsg.ToolCalls[1]); sig != "" {
		t.Errorf("expected second tool call to be left untouched, got signature %q", sig)
	}

	// A real signature already present must never be overwritten.
	historyWithRealSig := []Message{
		{Role: "user", Content: "do something"},
		{
			Role: "assistant",
			ToolCalls: []ToolCall{
				{
					ID: "call_3", Type: "function", Function: ToolFunction{Name: "forma_write_memory", Arguments: "{}"},
					ExtraFields: map[string]any{"extra_content": map[string]any{"google": map[string]any{"thought_signature": "real_signature_value"}}},
				},
			},
		},
		{Role: "tool", ToolCallID: "call_3", Name: "forma_write_memory", Content: "ok"},
	}

	sanitized2 := SanitizeHistory(historyWithRealSig)
	for i := range sanitized2 {
		if sanitized2[i].Role == "assistant" {
			if sig := toolCallThoughtSignature(sanitized2[i].ToolCalls[0]); sig != "real_signature_value" {
				t.Errorf("expected real thought_signature to be preserved, got %q", sig)
			}
		}
	}

	// Original input slice must not be mutated (no shared-map aliasing).
	if toolCallThoughtSignature(history[1].ToolCalls[0]) != "" {
		t.Errorf("SanitizeHistory must not mutate the caller's original history in place")
	}
}

func TestMessageExtraFieldsMarshal(t *testing.T) {
	rawJSON := []byte(`{
		"role": "assistant",
		"content": "Let me save this to memory.",
		"thought_signature": "signature_123_abc",
		"tool_calls": [
			{
				"id": "call_1",
				"type": "function",
				"function": {
					"name": "forma_write_memory",
					"arguments": "{\"content\":\"test\"}"
				},
				"thought_signature": "sub_sig_456"
			}
		]
	}`)

	var msg Message
	if err := json.Unmarshal(rawJSON, &msg); err != nil {
		t.Fatalf("failed to unmarshal JSON: %v", err)
	}

	// Verify standard fields are correct
	if msg.Role != "assistant" || msg.Content != "Let me save this to memory." {
		t.Errorf("unmarshal error on standard fields: %+v", msg)
	}

	// Verify extra fields captured
	if msg.ExtraFields == nil || msg.ExtraFields["thought_signature"] != "signature_123_abc" {
		t.Errorf("failed to capture message extra field 'thought_signature': %+v", msg.ExtraFields)
	}

	if len(msg.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(msg.ToolCalls))
	}

	tc := msg.ToolCalls[0]
	if tc.ExtraFields == nil || tc.ExtraFields["thought_signature"] != "sub_sig_456" {
		t.Errorf("failed to capture tool_call extra field 'thought_signature': %+v", tc.ExtraFields)
	}

	// Marshal back to JSON and verify it matches the raw properties
	marshalled, err := json.Marshal(&msg)
	if err != nil {
		t.Fatalf("failed to marshal msg: %v", err)
	}

	var roundTripMap map[string]any
	if err := json.Unmarshal(marshalled, &roundTripMap); err != nil {
		t.Fatalf("failed to unmarshal roundtrip: %v", err)
	}

	if roundTripMap["thought_signature"] != "signature_123_abc" {
		t.Errorf("lost 'thought_signature' in roundtrip: %s", string(marshalled))
	}

	toolCalls, ok := roundTripMap["tool_calls"].([]any)
	if !ok || len(toolCalls) != 1 {
		t.Fatalf("lost or invalid 'tool_calls' in roundtrip")
	}

	toolCallMap, ok := toolCalls[0].(map[string]any)
	if !ok || toolCallMap["thought_signature"] != "sub_sig_456" {
		t.Errorf("lost tool_call level 'thought_signature' in roundtrip: %s", string(marshalled))
	}
}

// TestGenerateChatCompletion_ToolCallIndexGap reproduces a Gemini OpenAI-compat
// quirk where the streamed tool_call "index" reflects its position among ALL
// response parts (e.g. preceding text counts as part 0), so the first tool
// call arrives tagged with index 1 and index 0 is never sent. Without
// filtering, the accumulator's gap-padding fabricates an empty placeholder
// tool call at index 0, which later gets forwarded as a function_response
// with an empty name and gets rejected by the provider on the next turn.
func TestGenerateChatCompletion_ToolCallIndexGap(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		writeChunk := func(chunk ChatCompletionChunk) {
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\n", data)
			if flusher != nil {
				flusher.Flush()
			}
		}

		writeChunk(ChatCompletionChunk{Choices: []struct {
			Index        int        `json:"index"`
			Delta        ChunkDelta `json:"delta"`
			FinishReason *string    `json:"finish_reason"`
		}{{Index: 0, Delta: ChunkDelta{ToolCalls: []map[string]any{
			{
				"index": 1,
				"id":    "call_456",
				"type":  "function",
				"function": map[string]any{
					"name":      "test_echo",
					"arguments": `{"msg":"hi"}`,
				},
			},
		}}}}})

		finish := "tool_calls"
		writeChunk(ChatCompletionChunk{Choices: []struct {
			Index        int        `json:"index"`
			Delta        ChunkDelta `json:"delta"`
			FinishReason *string    `json:"finish_reason"`
		}{{Index: 0, FinishReason: &finish}}})

		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer server.Close()

	client := NewLLMClient("", server.URL, "test-model")
	msg, err := client.GenerateChatCompletion(context.Background(), nil, nil, nil)
	if err != nil {
		t.Fatalf("GenerateChatCompletion returned error: %v", err)
	}

	if len(msg.ToolCalls) != 1 {
		t.Fatalf("expected the empty placeholder slot to be dropped, leaving 1 tool call, got %d: %+v", len(msg.ToolCalls), msg.ToolCalls)
	}
	if msg.ToolCalls[0].ID != "call_456" || msg.ToolCalls[0].Function.Name != "test_echo" {
		t.Errorf("unexpected surviving tool call: %+v", msg.ToolCalls[0])
	}
}
