package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
)

// Message represents a chat message in the OpenAI compatible format
type Message struct {
	Role        string         `json:"role"`
	Content     string         `json:"content,omitempty"`
	Name        string         `json:"name,omitempty"`
	ToolCalls   []ToolCall     `json:"tool_calls,omitempty"`
	ToolCallID  string         `json:"tool_call_id,omitempty"`
	ExtraFields map[string]any `json:"-"`
}

func (m *Message) MarshalJSON() ([]byte, error) {
	type Alias Message
	bytes, err := json.Marshal((*Alias)(m))
	if err != nil {
		return nil, err
	}

	if len(m.ExtraFields) == 0 {
		return bytes, nil
	}

	var mFields map[string]any
	if err := json.Unmarshal(bytes, &mFields); err != nil {
		return nil, err
	}

	for k, v := range m.ExtraFields {
		mFields[k] = v
	}

	return json.Marshal(mFields)
}

func (m *Message) UnmarshalJSON(data []byte) error {
	type Alias Message
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*m = Message(aux)

	var allFields map[string]any
	if err := json.Unmarshal(data, &allFields); err != nil {
		return err
	}

	delete(allFields, "role")
	delete(allFields, "content")
	delete(allFields, "name")
	delete(allFields, "tool_calls")
	delete(allFields, "tool_call_id")

	if len(allFields) > 0 {
		m.ExtraFields = allFields
	}

	return nil
}

// ToolCall represents a function call requested by the LLM
type ToolCall struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Function    ToolFunction   `json:"function"`
	ExtraFields map[string]any `json:"-"`
}

func (tc *ToolCall) MarshalJSON() ([]byte, error) {
	type Alias ToolCall
	bytes, err := json.Marshal((*Alias)(tc))
	if err != nil {
		return nil, err
	}

	if len(tc.ExtraFields) == 0 {
		return bytes, nil
	}

	var mFields map[string]any
	if err := json.Unmarshal(bytes, &mFields); err != nil {
		return nil, err
	}

	for k, v := range tc.ExtraFields {
		mFields[k] = v
	}

	return json.Marshal(mFields)
}

func (tc *ToolCall) UnmarshalJSON(data []byte) error {
	type Alias ToolCall
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*tc = ToolCall(aux)

	var allFields map[string]any
	if err := json.Unmarshal(data, &allFields); err != nil {
		return err
	}

	delete(allFields, "id")
	delete(allFields, "type")
	delete(allFields, "function")

	if len(allFields) > 0 {
		tc.ExtraFields = allFields
	}

	return nil
}

// ToolFunction contains the name and arguments of the function to call
type ToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// OpenAI Tool format for the request payload
type ChatTool struct {
	Type     string             `json:"type"`
	Function ChatToolFunction   `json:"function"`
}

type ChatToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// LLMClient is a lightweight OpenAI-compatible API client
type LLMClient struct {
	APIKey  string
	APIBase string
	Model   string
}

// NewLLMClient creates an LLMClient with sane defaults
func NewLLMClient(apiKey, apiBase, model string) *LLMClient {
	if apiBase == "" {
		apiBase = "https://api.openai.com/v1"
	}
	if model == "" {
		model = "gpt-4o" // reasonable, high-capability default
	}
	return &LLMClient{
		APIKey:  apiKey,
		APIBase: apiBase,
		Model:   model,
	}
}

// ChatRequest is the request body for /chat/completions
type ChatRequest struct {
	Model    string     `json:"model"`
	Messages []Message  `json:"messages"`
	Tools    []ChatTool `json:"tools,omitempty"`
	Stream   bool       `json:"stream,omitempty"`
}

// ChatResponse is the response body from /chat/completions
type ChatResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

type ChatCompletionChunk struct {
	Choices []struct {
		Index        int        `json:"index"`
		Delta        ChunkDelta `json:"delta"`
		FinishReason *string    `json:"finish_reason"`
	} `json:"choices"`
	Error *ChatCompletionError `json:"error,omitempty"`
}

// ChatCompletionError represents an in-stream error payload, e.g. Gemini's
// OpenAI-compatible endpoint may return HTTP 200 then stream an error object
// mid-body once the request body has been fully validated.
type ChatCompletionError struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
	Status  string `json:"status"`
}

type ChunkDelta struct {
	Role      string           `json:"role,omitempty"`
	Content   string           `json:"content,omitempty"`
	ToolCalls []map[string]any `json:"tool_calls,omitempty"`
}

// GenerateChatCompletion calls the LLM with the history and available tool descriptions
func (c *LLMClient) GenerateChatCompletion(ctx context.Context, history []Message, tools []ChatTool, eventChan chan<- Event) (*Message, error) {
	url := c.APIBase + "/chat/completions"

	reqBody := ChatRequest{
		Model:    c.Model,
		Messages: history,
		Tools:    tools,
		Stream:   true,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	// We don't set a short timeout on the client because streaming can take longer.
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		buf := new(bytes.Buffer)
		buf.ReadFrom(resp.Body)
		bodyStr := buf.String()
		return nil, fmt.Errorf("LLM API returned status %s: %s", resp.Status, bodyStr)
	}

	reader := bufio.NewReader(resp.Body)
	accumulated := Message{
		Role: "assistant",
	}

	for {
		lineBytes, isPrefix, err := reader.ReadLine()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}

		// Handle arbitrary length lines
		fullLine := append([]byte{}, lineBytes...)
		for isPrefix {
			var chunk []byte
			chunk, isPrefix, err = reader.ReadLine()
			if err != nil {
				if err == io.EOF {
					break
				}
				return nil, err
			}
			fullLine = append(fullLine, chunk...)
		}

		line := strings.TrimSpace(string(fullLine))
		if line == "" {
			continue
		}

		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		dataStr := strings.TrimPrefix(line, "data: ")
		if dataStr == "[DONE]" {
			break
		}

		var chunk ChatCompletionChunk
		if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
			continue
		}

		if os.Getenv("FORMA_DEBUG_TOOLCALLS") != "" && len(chunk.Choices) > 0 && len(chunk.Choices[0].Delta.ToolCalls) > 0 {
			log.Printf("[FORMA_DEBUG_TOOLCALLS] raw chunk: %s", dataStr)
		}

		if chunk.Error != nil {
			return nil, fmt.Errorf("LLM stream error: %s (status %s)", chunk.Error.Message, chunk.Error.Status)
		}

		if len(chunk.Choices) == 0 {
			continue
		}

		delta := chunk.Choices[0].Delta

		if delta.Content != "" {
			accumulated.Content += delta.Content
			if eventChan != nil {
				eventChan <- Event{Type: "message", Content: delta.Content}
			}
		}

		if len(delta.ToolCalls) > 0 {
			for tcPos, tcMap := range delta.ToolCalls {
				// Some providers (e.g. Gemini's OpenAI-compat layer) omit the
				// "index" field on tool_call deltas entirely. Fall back to the
				// position within this delta's tool_calls slice in that case.
				idxVal, exists := tcMap["index"]
				if !exists {
					idxVal = float64(tcPos)
				}
				var idx int
				switch v := idxVal.(type) {
				case float64:
					idx = int(v)
				case int:
					idx = v
				default:
					continue
				}

				for len(accumulated.ToolCalls) <= idx {
					accumulated.ToolCalls = append(accumulated.ToolCalls, ToolCall{
						ExtraFields: make(map[string]any),
					})
				}
				tc := &accumulated.ToolCalls[idx]
				if tc.ExtraFields == nil {
					tc.ExtraFields = make(map[string]any)
				}

				if id, ok := tcMap["id"].(string); ok && id != "" {
					tc.ID = id
				}
				if typ, ok := tcMap["type"].(string); ok && typ != "" {
					tc.Type = typ
				}

				for k, v := range tcMap {
					if k == "index" || k == "id" || k == "type" || k == "function" {
						continue
					}
					tc.ExtraFields[k] = v
				}

				if fnVal, ok := tcMap["function"]; ok {
					if fnMap, ok := fnVal.(map[string]any); ok {
						if name, ok := fnMap["name"].(string); ok && name != "" {
							tc.Function.Name += name
						}
						if args, ok := fnMap["arguments"].(string); ok && args != "" {
							tc.Function.Arguments += args
						}

						var fnExtra map[string]any
						if existingFn, ok := tc.ExtraFields["function"].(map[string]any); ok {
							fnExtra = existingFn
						} else {
							fnExtra = make(map[string]any)
							tc.ExtraFields["function"] = fnExtra
						}

						for fk, fv := range fnMap {
							if fk == "name" || fk == "arguments" {
								continue
							}
							fnExtra[fk] = fv
						}
					}
				}
			}
		}
	}

	for i := range accumulated.ToolCalls {
		tc := &accumulated.ToolCalls[i]
		if tc.ExtraFields != nil {
			if fnExtra, ok := tc.ExtraFields["function"].(map[string]any); ok {
				fnExtra["name"] = tc.Function.Name
				fnExtra["arguments"] = tc.Function.Arguments
			}
		}
	}

	// Some providers (e.g. Gemini's OpenAI-compat layer) report a tool_call
	// "index" that reflects its position among ALL response parts (including
	// preceding text), not just among tool calls. When that index skips ahead,
	// the padding loop above fabricates empty placeholder slots for the gap.
	// Drop any slot that never received a real "id" or function name - it's
	// not an actual tool call, and forwarding it produces a tool-result
	// message with an empty name, which providers reject on the next turn.
	realToolCalls := accumulated.ToolCalls[:0]
	for _, tc := range accumulated.ToolCalls {
		if tc.ID == "" || tc.Function.Name == "" {
			continue
		}
		realToolCalls = append(realToolCalls, tc)
	}
	accumulated.ToolCalls = realToolCalls

	return &accumulated, nil
}
