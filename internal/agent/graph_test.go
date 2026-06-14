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
	}
	os.MkdirAll(fsMgr.SessionsDir, 0755)
	os.MkdirAll(fsMgr.ToolsDir, 0755)
	os.MkdirAll(fsMgr.CacheDir, 0755)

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
