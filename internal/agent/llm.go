package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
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
}

// ChatResponse is the response body from /chat/completions
type ChatResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

// GenerateChatCompletion calls the LLM with the history and available tool descriptions
func (c *LLMClient) GenerateChatCompletion(ctx context.Context, history []Message, tools []ChatTool) (*Message, error) {
	url := c.APIBase + "/chat/completions"

	reqBody := ChatRequest{
		Model:    c.Model,
		Messages: history,
		Tools:    tools,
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

	client := &http.Client{Timeout: 60 * time.Second}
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

	var chatResp ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return nil, err
	}

	if len(chatResp.Choices) == 0 {
		return nil, fmt.Errorf("no response choices returned by LLM")
	}

	return &chatResp.Choices[0].Message, nil
}
