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

// dummyThoughtSignature is Google's documented escape hatch for Gemini 3's
// mandatory thought_signature requirement on the first function call of each
// step (see https://ai.google.dev/gemini-api/docs/thought-signatures). When a
// turn's first tool call has none - e.g. a cold-start turn with no prior
// reasoning trace to sign - sending it back unsigned gets the *next* request
// rejected with a 400. Setting this dummy value tells Gemini to skip
// validation for that call instead.
const dummyThoughtSignature = "skip_thought_signature_validator"

func toolCallThoughtSignature(tc ToolCall) string {
	extraContent, ok := tc.ExtraFields["extra_content"].(map[string]any)
	if !ok {
		return ""
	}
	google, ok := extraContent["google"].(map[string]any)
	if !ok {
		return ""
	}
	sig, _ := google["thought_signature"].(string)
	return sig
}

func withDummyThoughtSignature(tc ToolCall) ToolCall {
	newExtra := make(map[string]any, len(tc.ExtraFields)+1)
	for k, v := range tc.ExtraFields {
		newExtra[k] = v
	}
	newExtra["extra_content"] = map[string]any{"google": map[string]any{"thought_signature": dummyThoughtSignature}}
	tc.ExtraFields = newExtra
	return tc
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
				} else if toolCallThoughtSignature(msg.ToolCalls[0]) == "" {
					msg.ToolCalls[0] = withDummyThoughtSignature(msg.ToolCalls[0])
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
						"type": "string",
						"description": `Optional HTML body content for the tool's frontend UI. ` +
							`Style guide — "Glass Schematic" design system: ` +
							`CSS variables --gs-bg (background), --gs-panel (card bg), --gs-ink (text), --gs-blueprint (accent color), --gs-border (border), --gs-muted (subtle fill) ` +
							`are injected by the host iframe and automatically adapt to the active light/dark theme. ` +
							`Rules: (1) 0px border-radius everywhere — host CSS enforces * { border-radius:0 !important }; ` +
							`(2) labels: uppercase, 10px, letter-spacing:0.1em, color:var(--gs-blueprint); ` +
							`(3) inputs/selects/textareas: background:var(--gs-bg), border:1px solid var(--gs-border), color:var(--gs-ink), focus outline via border-color:var(--gs-blueprint); ` +
							`(4) primary buttons: background:var(--gs-blueprint), color:#ffffff, uppercase tracked text, no border; ` +
							`(5) panels/cards: background:var(--gs-panel) with var(--gs-border) border; ` +
							`(6) Tailwind CDN is loaded — use layout utilities freely but use --gs-* inline styles for all colors, not hardcoded hex; ` +
							`(7) technical minimal aesthetic, no rounded/bubbly consumer UI. ` +
							`window.executeTool(toolName, inputs) is available for calling the backend.`,
					},
					"ui_js": map[string]any{
						"type":        "string",
						"description": "Optional JS interactivity logic to run alongside ui.html. The window.executeTool(toolName, inputs) async function is available to invoke the tool's backend.",
					},
				},
				"required": []any{"tool_name", "manifest_yaml"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_test_tool",
			Description: "Executes a registered just-in-time tool with sample input to verify it works end-to-end. Captures stdout, stderr, exit code, and duration, and persists the result to the tool's execution log so failures can be diagnosed later. Use this immediately after registering or modifying a tool, before telling the user it is ready.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_name": map[string]any{
						"type":        "string",
						"description": "Name of the registered tool to test.",
					},
					"test_input": map[string]any{
						"type":        "object",
						"description": "Optional representative input matching the tool's input_schema. If omitted, Forma will auto-generate plausible sample values from the schema.",
					},
					"test_steps": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "object"},
						"description": "Optional sequence of inputs to run against the tool one after another, in order, against the same persisted state. Use this for stateful/CRUD tools to verify that a write (e.g. 'save') is actually reflected by a later read (e.g. 'list') - a single test_input call cannot prove persistence. If provided, test_input is ignored.",
					},
				},
				"required": []any{"tool_name"},
			},
		},
	})

	chatTools = append(chatTools, ChatTool{
		Type: "function",
		Function: ChatToolFunction{
			Name:        "forma_read_tool_logs",
			Description: "Reads recent execution logs (test runs and real invocations) for a custom tool, including stdout, stderr, exit codes, and errors. Use this to diagnose why a tool test or execution failed.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_name": map[string]any{
						"type":        "string",
						"description": "Name of the tool whose logs to read.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum number of most-recent log entries to return (default 5).",
					},
				},
				"required": []any{"tool_name"},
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

	// maxIterations is generous enough to allow several register -> test -> fix cycles
	// (each cycle is roughly 2 LLM round-trips: forma_register_tool, then forma_test_tool).
	const maxIterations = 20
	// maxFixAttemptsPerTool caps how many times a single tool may be re-registered in one
	// loop before we nudge the LLM to stop iterating and report the blocker to the user.
	const maxFixAttemptsPerTool = 4
	registerAttempts := make(map[string]int)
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
		// Respect client disconnects between iterations
		select {
		case <-ctx.Done():
			eventChan <- Event{Type: "error", Content: "request cancelled"}
			return currentHistory, ctx.Err()
		default:
		}

		// Map current active tools from registry
		chatTools := MapTools(reg)

		// Sanitize current history to adhere to strict LLM requirements
		sanitizedHistory := SanitizeHistory(currentHistory)

		// Call the LLM with sanitized conversation history and tools
		msg, err := llm.GenerateChatCompletion(ctx, sanitizedHistory, chatTools, eventChan)

		// Defense in depth: some providers (e.g. Gemini's OpenAI-compat endpoint)
		// can return HTTP 200 with a stream that yields no content and no tool
		// calls at all (e.g. an in-stream error we failed to detect). Treat that
		// the same as a hard error so the user gets a visible response instead
		// of silent "done" with an empty assistant message.
		if err == nil && msg.Content == "" && len(msg.ToolCalls) == 0 {
			err = fmt.Errorf("LLM returned an empty response")
		}

		if err != nil {
			log.Printf("LLM Error: %v. Attempting friendly fallback...", err)

			// Fallback: Call LLM without tools to explain the error to the user
			fallbackHistory := append([]Message{}, sanitizedHistory...)
			fallbackHistory = append(fallbackHistory, Message{
				Role:    "system",
				Content: fmt.Sprintf("SYSTEM NOTICE: The system encountered an error while trying to process the user's request with tools. Please explain this error politely and helpfully to the user in natural language, and suggest clear actions they can take. Avoid technical system trace jargon where possible. Error details: %v", err),
			})

			fallbackMsg, fallbackErr := llm.GenerateChatCompletion(ctx, fallbackHistory, nil, eventChan)
			if fallbackErr == nil && fallbackMsg != nil && fallbackMsg.Content != "" {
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
			eventChan <- Event{Type: "done", Content: "complete"}
			return currentHistory, nil
		}

		// Otherwise, we have tool calls to execute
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

				if tc.Function.Name == "forma_register_tool" {
					if tn, _ := inputs["tool_name"].(string); tn != "" {
						registerAttempts[tn]++
						if registerAttempts[tn] > maxFixAttemptsPerTool {
							output += fmt.Sprintf("\n\nSYSTEM NOTICE: '%s' has been registered %d times in this session. Stop iterating on this tool now and explain the remaining blocker to the user instead of re-registering again.", tn, registerAttempts[tn])
						}
					}
				}
			} else {
				tool, exists := reg.GetTool(tc.Function.Name)
				if !exists {
					output = fmt.Sprintf("Error: tool %s does not exist", tc.Function.Name)
				} else {
					var res registry.RunResult
					res, err = registry.RunToolWithResult(ctx, tool, inputs, registry.DefaultExecutionTimeout)

					entry := registry.ExecutionLogEntry{
						Timestamp:  time.Now(),
						ToolName:   tc.Function.Name,
						Mode:       "invocation",
						Input:      inputs,
						Stdout:     res.Stdout,
						Stderr:     res.Stderr,
						ExitCode:   res.ExitCode,
						DurationMs: res.DurationMs,
						TimedOut:   res.TimedOut,
						Success:    err == nil && res.ExitCode == 0 && !res.TimedOut,
					}
					if err == nil && res.TimedOut {
						entry.Error = fmt.Sprintf("execution timed out after %s", registry.DefaultExecutionTimeout)
					}
					_ = registry.AppendExecutionLog(fsMgr.LogsDir, tc.Function.Name, entry)

					if err == nil {
						if res.TimedOut {
							err = fmt.Errorf("tool execution timed out after %s (stderr: %s)", registry.DefaultExecutionTimeout, strings.TrimSpace(res.Stderr))
						} else if res.ExitCode != 0 {
							err = fmt.Errorf("tool execution failed: exit status %d (stderr: %s)", res.ExitCode, strings.TrimSpace(res.Stderr))
						} else {
							output = res.Stdout
						}
					}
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

		// Backup existing tool directory before overwriting
		if _, statErr := os.Stat(toolDir); statErr == nil {
			backupDir := toolDir + ".bak"
			_ = os.RemoveAll(backupDir)
			if copyErr := copyDir(toolDir, backupDir); copyErr != nil {
				log.Printf("Warning: failed to backup tool %s: %v", toolName, copyErr)
			}
		}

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

		lintWarnings := registry.LintUIJS(toolName, uiJS)
		response := map[string]any{
			"status":          "success",
			"registered_tool": toolName,
		}
		if len(lintWarnings) > 0 {
			response["ui_lint_warnings"] = lintWarnings
		}
		responseBytes, err := json.Marshal(response)
		return string(responseBytes), err

	case "forma_test_tool":
		toolName, _ := inputs["tool_name"].(string)
		if toolName == "" {
			return "", fmt.Errorf("tool_name is required")
		}

		_ = reg.Discover() // ensure freshly-registered tool is visible
		tool, exists := reg.GetTool(toolName)
		if !exists {
			return "", fmt.Errorf("tool '%s' does not exist", toolName)
		}

		var testSteps []map[string]any
		if rawSteps, ok := inputs["test_steps"].([]any); ok {
			for _, raw := range rawSteps {
				if step, ok := raw.(map[string]any); ok {
					testSteps = append(testSteps, step)
				}
			}
		}

		if len(testSteps) == 0 {
			testInput, _ := inputs["test_input"].(map[string]any)
			if testInput == nil {
				testInput = registry.SynthesizeTestInput(tool.Manifest)
			}
			testSteps = []map[string]any{testInput}
		}

		entries := make([]registry.ExecutionLogEntry, 0, len(testSteps))
		for i, stepInput := range testSteps {
			res, runErr := registry.RunToolWithResult(ctx, tool, stepInput, registry.DefaultExecutionTimeout)

			entry := registry.ExecutionLogEntry{
				Timestamp:  time.Now(),
				ToolName:   toolName,
				Mode:       "test",
				Input:      stepInput,
				Stdout:     res.Stdout,
				Stderr:     res.Stderr,
				ExitCode:   res.ExitCode,
				DurationMs: res.DurationMs,
				TimedOut:   res.TimedOut,
				Success:    runErr == nil && res.ExitCode == 0 && !res.TimedOut,
				Step:       i,
			}
			if runErr != nil {
				entry.Error = runErr.Error()
			} else if res.TimedOut {
				entry.Error = fmt.Sprintf("execution timed out after %s", registry.DefaultExecutionTimeout)
			}
			_ = registry.AppendExecutionLog(fsMgr.LogsDir, toolName, entry)
			entries = append(entries, entry)
		}

		if len(entries) == 1 {
			resultBytes, err := json.Marshal(entries[0])
			return string(resultBytes), err
		}
		resultBytes, err := json.Marshal(entries)
		return string(resultBytes), err

	case "forma_read_tool_logs":
		toolName, _ := inputs["tool_name"].(string)
		if toolName == "" {
			return "", fmt.Errorf("tool_name is required")
		}

		limit := 5
		if lf, ok := inputs["limit"].(float64); ok && lf > 0 {
			limit = int(lf)
		}

		logs, err := registry.ReadExecutionLogs(fsMgr.LogsDir, toolName, limit)
		if err != nil {
			return "", err
		}

		resultBytes, err := json.Marshal(map[string]any{"tool_name": toolName, "logs": logs})
		return string(resultBytes), err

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

// copyDir recursively copies src into dst.
func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}
