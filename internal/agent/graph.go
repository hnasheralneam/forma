package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forma/internal/memory"
	"forma/internal/registry"
)

// Event is pushed to the client during step execution to enable real-time streaming of LLM and Tool actions
type Event struct {
	Type    string `json:"type"`    // "message", "tool_start", "tool_end", "error", "done"
	Content string `json:"content"` // text content or JSON-serialized payload
}

// ToolStartPayload contains info about which tool is starting and with what inputs
type ToolStartPayload struct {
	CallID   string         `json:"call_id"`
	ToolName string         `json:"tool_name"`
	Inputs   map[string]any `json:"inputs"`
}

// ToolEndPayload contains the result output of a tool execution
type ToolEndPayload struct {
	CallID   string `json:"call_id"`
	ToolName string `json:"tool_name"`
	Output   string `json:"output"`
}

func lowercaseSchemaTypes(val any) any {
	switch v := val.(type) {
	case map[string]any:
		newMap := make(map[string]any)
		for k, item := range v {
			if k == "type" {
				if str, ok := item.(string); ok {
					newMap[k] = strings.ToLower(str)
					continue
				}
			}
			newMap[k] = lowercaseSchemaTypes(item)
		}
		return newMap
	case []any:
		newSlice := make([]any, len(v))
		for i, item := range v {
			newSlice[i] = lowercaseSchemaTypes(item)
		}
		return newSlice
	default:
		return v
	}
}

func SanitizeHistory(history []Message) []Message {
	if len(history) == 0 {
		return history
	}

	// 1. Gather all tool response IDs
	toolResponseIDs := make(map[string]bool)
	for _, msg := range history {
		if msg.Role == "tool" && msg.ToolCallID != "" {
			toolResponseIDs[msg.ToolCallID] = true
		}
	}

	var systemContents []string
	var otherMessages []Message

	// Extract system messages and collect others
	for _, msg := range history {
		if msg.Role == "system" {
			if msg.Content != "" {
				systemContents = append(systemContents, msg.Content)
			}
		} else {
			// If it's an assistant message, ensure all its tool calls have corresponding results
			if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
				var validToolCalls []ToolCall
				for _, tc := range msg.ToolCalls {
					if toolResponseIDs[tc.ID] {
						validToolCalls = append(validToolCalls, tc)
					}
				}
				msg.ToolCalls = validToolCalls
				if len(msg.ToolCalls) == 0 {
					msg.ToolCalls = nil
				}
			}
			if msg.Role == "tool" && msg.Content == "" {
				msg.Content = "Tool execution completed successfully with no output."
			}
			otherMessages = append(otherMessages, msg)
		}
	}

	// 2. Rebuild history starting with a single system message if any existed
	var sanitized []Message
	if len(systemContents) > 0 {
		sanitized = append(sanitized, Message{
			Role:    "system",
			Content: strings.Join(systemContents, "\n\n"),
		})
	}

	// 3. Alternate remaining messages (merge consecutive user/assistant messages)
	for _, msg := range otherMessages {
		if len(sanitized) == 0 {
			sanitized = append(sanitized, msg)
			continue
		}

		lastIdx := len(sanitized) - 1
		lastMsg := sanitized[lastIdx]

		if msg.Role == lastMsg.Role && (msg.Role == "user" || msg.Role == "assistant") {
			if msg.Content != "" {
				if sanitized[lastIdx].Content != "" {
					sanitized[lastIdx].Content += "\n\n" + msg.Content
				} else {
					sanitized[lastIdx].Content = msg.Content
				}
			}
			if len(msg.ToolCalls) > 0 {
				sanitized[lastIdx].ToolCalls = append(sanitized[lastIdx].ToolCalls, msg.ToolCalls...)
			}
		} else {
			sanitized = append(sanitized, msg)
		}
	}

	return sanitized
}

// MapTools converts the registry's discovered tools into OpenAI ChatTool format
func MapTools(reg *registry.Registry) []ChatTool {
	var chatTools []ChatTool
	for _, t := range reg.Tools {
		var sanitizedSchema map[string]any
		if t.Manifest.InputSchema != nil {
			if sanitized, ok := lowercaseSchemaTypes(t.Manifest.InputSchema).(map[string]any); ok {
				sanitizedSchema = sanitized
			} else {
				sanitizedSchema = t.Manifest.InputSchema
			}
		}

		chatTools = append(chatTools, ChatTool{
			Type: "function",
			Function: ChatToolFunction{
				Name:        t.Manifest.Name,
				Description: t.Manifest.Description,
				Parameters:  sanitizedSchema,
			},
		})
	}

	// Inject Native core tools
	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_list_tools",
			Description: "Lists all discovered just-in-time and built-in tools currently in the system.",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_read_memory",
			Description: "Searches the user's semantic memory database (RAG) for past conversation details or developer documentation context.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Semantic query to find matching context in memory.",
					},
					"top_k": map[string]any{
						"type":        "integer",
						"description": "Optional maximum number of relevant results to return (default is 5).",
					},
				},
				"required": []any{"query"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_write_memory",
			Description: "Appends a new document, wiki page, or critical fact into the user's semantic memory database (RAG). Useful for persisting new developer schemas, configuration keys, or session summaries.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"content": map[string]any{
						"type":        "string",
						"description": "Full text content of the document or fact to be remembered.",
					},
					"source": map[string]any{
						"type":        "string",
						"description": "Optional label tracking the source of this memory, e.g. 'wiki_api_endpoint' or 'session_log'.",
					},
				},
				"required": []any{"content"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_register_tool",
			Description: "Dynamically constructs and registers a brand new just-in-time tool on the local system, instantly making it available for execution.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_name": map[string]any{
						"type":        "string",
						"description": "Unique identifier slug for the tool, lowercase with underscores, e.g., 'generate_svg_icon'.",
					},
					"manifest_yaml": map[string]any{
						"type":        "string",
						"description": "Full manifest.yaml defining name, description, input_schema, and execution_command.",
					},
					"backend_code": map[string]any{
						"type":        "string",
						"description": "Full backend execution code for the tool's script.",
					},
					"backend_file_name": map[string]any{
						"type":        "string",
						"description": "Filename of the backend execution script, e.g. 'main.go', 'script.py', 'runner.sh'.",
					},
					"ui_html": map[string]any{
						"type":        "string",
						"description": "Optional HTML mockup to represent the tool's frontend visualization UI.",
					},
					"ui_js": map[string]any{
						"type":        "string",
						"description": "Optional JS interactivity logic to run alongside ui.html.",
					},
				},
				"required": []any{"tool_name", "manifest_yaml"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_delete_tool",
			Description: "Deletes a custom just-in-time tool from the local system by name.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_name": map[string]any{
						"type":        "string",
						"description": "Unique identifier slug of the tool to delete, e.g. 'aes_crypt'.",
					},
				},
				"required": []any{"tool_name"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_load_tool_ui",
			Description: "Loads and activates the user interface of an existing custom tool on the workspace drafting canvas.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_name": map[string]any{
						"type":        "string",
						"description": "The name of the tool to load, e.g. 'aes_crypt'.",
					},
				},
				"required": []any{"tool_name"},
			},
		},
	})

	return chatTools
}

// RunAgentLoop drives the main agent state machine (equivalent to a DAG state loop)
func RunAgentLoop(ctx context.Context, history []Message, reg *registry.Registry, llm *LLMClient, ragStore *memory.RAGStore, fsMgr *memory.FSManager, eventChan chan<- Event) ([]Message, error) {
	defer close(eventChan)

	const maxIterations = 8
	currentHistory := append([]Message{}, history...)

	// Prepend soul.md if it exists as system message
	soulPath := filepath.Join(fsMgr.DocsDir, "soul.md")
	if soulBytes, err := os.ReadFile(soulPath); err == nil && len(soulBytes) > 0 {
		systemMsg := Message{
			Role:    "system",
			Content: string(soulBytes),
		}
		currentHistory = append([]Message{systemMsg}, currentHistory...)
	}

	for iter := 0; iter < maxIterations; iter++ {
		// Map current active tools from registry
		chatTools := MapTools(reg)

		// Sanitize current history to adhere to strict LLM requirements
		sanitizedHistory := SanitizeHistory(currentHistory)

		// Call the LLM with sanitized conversation history and tools
		msg, err := llm.GenerateChatCompletion(ctx, sanitizedHistory, chatTools)
		if err != nil {
			log.Printf("LLM Error: %v. Attempting friendly fallback...", err)

			// Fallback: Call LLM without tools to explain the error to the user
			fallbackHistory := append([]Message{}, sanitizedHistory...)
			fallbackHistory = append(fallbackHistory, Message{
				Role:    "system",
				Content: fmt.Sprintf("SYSTEM NOTICE: The system encountered an error while trying to process the user's request with tools. Please explain this error politely and helpfully to the user in natural language, and suggest clear actions they can take. Avoid technical system trace jargon where possible. Error details: %v", err),
			})

			fallbackMsg, fallbackErr := llm.GenerateChatCompletion(ctx, fallbackHistory, nil)
			if fallbackErr == nil && fallbackMsg != nil && fallbackMsg.Content != "" {
				eventChan <- Event{Type: "message", Content: fallbackMsg.Content}
				eventChan <- Event{Type: "done", Content: "complete"}
				// Append the friendly explanation to the history so it's preserved
				currentHistory = append(currentHistory, *fallbackMsg)
				return currentHistory, nil
			}

			// If even fallback fails, stream a clean user-friendly message
			friendlyMsg := fmt.Sprintf("I apologize, but I encountered an unexpected error while communicating with the LLM API (%v).\n\nHere are some actions you can take:\n1. Verify your API connection and settings in the Sliders menu.\n2. Simplify your prompt or try a different request.\n3. Reload the registry if you recently added or modified tools.", err)
			eventChan <- Event{Type: "message", Content: friendlyMsg}
			eventChan <- Event{Type: "done", Content: "complete"}
			currentHistory = append(currentHistory, Message{Role: "assistant", Content: friendlyMsg})
			return currentHistory, nil
		}

		// Add assistant message to history
		currentHistory = append(currentHistory, *msg)

		// If no tool calls were requested, stream the response text and finish
		if len(msg.ToolCalls) == 0 {
			if msg.Content != "" {
				isDuplicate := false
				for i := len(currentHistory) - 2; i >= 0; i-- {
					if currentHistory[i].Role == "assistant" {
						if currentHistory[i].Content == msg.Content {
							isDuplicate = true
						}
						break
					}
				}
				if !isDuplicate {
					eventChan <- Event{Type: "message", Content: msg.Content}
				}
			}
			eventChan <- Event{Type: "done", Content: "complete"}
			return currentHistory, nil
		}

		// Otherwise, we have tool calls to execute
		// First stream the assistant's message container with tool calls if not duplicate
		if msg.Content != "" {
			isDuplicate := false
			for i := len(currentHistory) - 2; i >= 0; i-- {
				if currentHistory[i].Role == "assistant" {
					if currentHistory[i].Content == msg.Content {
						isDuplicate = true
					}
					break
				}
			}
			if !isDuplicate {
				eventChan <- Event{Type: "message", Content: msg.Content}
			}
		}

		for _, tc := range msg.ToolCalls {
			var output string
			var err error
			isNative := strings.HasPrefix(tc.Function.Name, "forma_")

			// Parse tool inputs
			var inputs map[string]any
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &inputs); err != nil {
				inputs = make(map[string]any)
			}

			// Stream tool start event
			startBytes, _ := json.Marshal(ToolStartPayload{
				CallID:   tc.ID,
				ToolName: tc.Function.Name,
				Inputs:   inputs,
			})
			eventChan <- Event{Type: "tool_start", Content: string(startBytes)}

			if isNative {
				output, err = handleNativeTool(ctx, tc.Function.Name, inputs, reg, ragStore, fsMgr)
			} else {
				tool, exists := reg.GetTool(tc.Function.Name)
				if !exists {
					output = fmt.Sprintf("Error: tool %s does not exist", tc.Function.Name)
				} else {
					output, err = registry.RunTool(ctx, tool, inputs)
				}
			}

			if err != nil && isNative {
				output = fmt.Sprintf("Native Tool Execution Error: %v", err)
			} else if err != nil {
				output = fmt.Sprintf("Tool Execution Error: %v", err)
			}

			// Stream tool end event
			endBytes, _ := json.Marshal(ToolEndPayload{
				CallID:   tc.ID,
				ToolName: tc.Function.Name,
				Output:   output,
			})
			eventChan <- Event{Type: "tool_end", Content: string(endBytes)}

			// Robustness guard: Ensure output is never empty to prevent API 400 Bad Request
			if output == "" {
				output = "Tool execution completed successfully with no output."
			}

			// Add tool result to the history
			currentHistory = append(currentHistory, Message{
				Role:       "tool",
				Name:       tc.Function.Name,
				ToolCallID: tc.ID,
				Content:    output,
			})
		}

		// Continue the loop; the LLM will see the tool outputs and reply
	}

	eventChan <- Event{Type: "error", Content: "exceeded maximum agent iterations"}
	return currentHistory, fmt.Errorf("exceeded maximum agent iterations")
}

func handleNativeTool(ctx context.Context, name string, inputs map[string]any, reg *registry.Registry, ragStore *memory.RAGStore, fsMgr *memory.FSManager) (string, error) {
	switch name {
	case "forma_list_tools":
		reg.Discover() // hot reload
		toolsList := make([]registry.Tool, 0)
		for _, t := range reg.Tools {
			toolsList = append(toolsList, t)
		}
		bytes, err := json.Marshal(toolsList)
		return string(bytes), err

	case "forma_read_memory":
		query, _ := inputs["query"].(string)
		topKFloat, ok := inputs["top_k"].(float64)
		topK := 5
		if ok {
			topK = int(topKFloat)
		}
		if query == "" {
			return "", fmt.Errorf("query parameter is required")
		}
		results, err := ragStore.Search(ctx, query, topK)
		if err != nil {
			return "", err
		}
		bytes, err := json.Marshal(results)
		return string(bytes), err

	case "forma_write_memory":
		content, _ := inputs["content"].(string)
		source, _ := inputs["source"].(string)
		if content == "" {
			return "", fmt.Errorf("content parameter is required")
		}
		if source == "" {
			source = "agent_write_memory"
		}
		id := fmt.Sprintf("mem_%d", time.Now().UnixNano())
		err := ragStore.AddDocument(ctx, id, content, source)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf(`{"status":"success","id":"%s"}`, id), nil

	case "forma_register_tool":
		toolName, _ := inputs["tool_name"].(string)
		manifestYAML, _ := inputs["manifest_yaml"].(string)
		backendCode, _ := inputs["backend_code"].(string)
		backendFileName, _ := inputs["backend_file_name"].(string)
		uiHTML, _ := inputs["ui_html"].(string)
		uiJS, _ := inputs["ui_js"].(string)

		if toolName == "" || manifestYAML == "" {
			return "", fmt.Errorf("tool_name and manifest_yaml are required")
		}

		toolDir := filepath.Join(fsMgr.ToolsDir, toolName)
		if err := os.MkdirAll(toolDir, 0755); err != nil {
			return "", err
		}

		if err := os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(manifestYAML), 0644); err != nil {
			return "", err
		}

		if backendCode != "" && backendFileName != "" {
			if err := os.WriteFile(filepath.Join(toolDir, backendFileName), []byte(backendCode), 0755); err != nil {
				return "", err
			}
			// Automatically install dependencies
			if err := registry.InstallDependencies(toolDir, backendFileName, backendCode); err != nil {
				// We MUST return the error here so the LLM gets the feedback in the loop
				// It failed to install dependencies, so the tool is effectively broken
				return "", fmt.Errorf("tool saved, but failed to install dependencies: %v", err)
			}
		}

		if uiHTML != "" {
			if err := os.WriteFile(filepath.Join(toolDir, "ui.html"), []byte(uiHTML), 0644); err != nil {
				return "", err
			}
		}

		if uiJS != "" {
			if err := os.WriteFile(filepath.Join(toolDir, "ui.js"), []byte(uiJS), 0644); err != nil {
				return "", err
			}
		}

		err := reg.Discover()
		if err != nil {
			return "", err
		}

		return fmt.Sprintf(`{"status":"success","registered_tool":"%s"}`, toolName), nil

	case "forma_delete_tool":
		toolName, _ := inputs["tool_name"].(string)
		if toolName == "" {
			return "", fmt.Errorf("tool_name is required")
		}

		toolDir := filepath.Join(fsMgr.ToolsDir, toolName)
		if err := os.RemoveAll(toolDir); err != nil {
			return "", fmt.Errorf("failed to delete tool directory: %v", err)
		}

		err := reg.Discover()
		if err != nil {
			return "", err
		}

		return fmt.Sprintf(`{"status":"success","message":"Tool %s successfully deleted"}`, toolName), nil

	case "forma_load_tool_ui":
		toolName, _ := inputs["tool_name"].(string)
		if toolName == "" {
			return "", fmt.Errorf("tool_name is required")
		}

		tool, exists := reg.GetTool(toolName)
		if !exists {
			// Try Discover to see if it was recently added
			_ = reg.Discover()
			tool, exists = reg.GetTool(toolName)
			if !exists {
				return "", fmt.Errorf("tool '%s' does not exist", toolName)
			}
		}

		uiHTMLBytes, _ := os.ReadFile(filepath.Join(tool.Dir, "ui.html"))
		uiJSBytes, _ := os.ReadFile(filepath.Join(tool.Dir, "ui.js"))

		uiHTML := string(uiHTMLBytes)
		uiJS := string(uiJSBytes)

		// If ui.html is empty, generate an automatic UI based on the input schema!
		if uiHTML == "" {
			uiHTML, uiJS = registry.GenerateAutoUI(tool.Manifest)
		}

		resp := map[string]string{
			"status":    "success",
			"tool_name": toolName,
			"ui_html":   uiHTML,
			"ui_js":     uiJS,
		}

		bytes, err := json.Marshal(resp)
		if err != nil {
			return "", err
		}
		return string(bytes), nil

	default:
		return "", fmt.Errorf("unknown native tool: %s", name)
	}
}