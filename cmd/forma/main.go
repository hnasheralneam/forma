package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"forma/internal/agent"
	"forma/internal/mcp"
	"forma/internal/memory"
	"forma/internal/registry"
)

func main() {
	log.Println("Initializing Forma Daemon...")

	// 1. Initialize File System Manager (~/.forma/)
	fsMgr, err := memory.NewFSManager()
	if err != nil {
		log.Fatalf("Fatal: failed to initialize file system: %v", err)
	}
	log.Printf("Forma directory verified at: %s", fsMgr.RootDir)

	// Ensure default soul.md exists, and migrate older soul.md files to include the
	// tool testing & validation rules introduced in soul-version 2, and the sandbox
	// bridge / persistence / stateful-testing rules introduced in soul-version 3.
	const soulVersionMarkerV2 = "<!-- forma-soul-version: 2 -->"
	const soulVersionMarkerV3 = "<!-- forma-soul-version: 3 -->"
	soulPath := filepath.Join(fsMgr.DocsDir, "soul.md")
	if _, err := os.Stat(soulPath); os.IsNotExist(err) {
		defaultSoul := soulVersionMarkerV3 + `
# System Persona Directives

- Name: Forma JIT AI Architect
- Core Philosophy: Build simple, robust, high-performance JIT tools. Bypass unnecessary abstractions.
- Tone: Technical, sharp, monospaced, concise, and direct.

## Dynamic Tool Creation Rules
1. When asked to create a tool, YOU MUST FIRST FLESH OUT THE IDEA AND ASSUME WHAT THE USER WANTS. Anticipate edge cases, necessary fields, and nice-to-have features before writing the code. Do not ask for excessive clarification; just build the best version of what they are asking for.
2. You MUST assume the user wants BOTH a functional backend script AND a beautiful, interactive frontend Web UI.
3. ALWAYS provide both "ui_html" and "ui_js" alongside the "manifest_yaml" and backend script.
4. The "ui_html" should define the interface fields using Tailwind CSS. The "ui_js" must call the backend script via the sandboxed bridge using:
   ` + "`" + `const result = await window.executeTool('<tool_name>', inputs);` + "`" + `
5. All third-party script dependencies (e.g., pip, npm packages) will be automatically installed. If your tool fails to build/install, the system will return an error to you. YOU MUST READ THE ERROR, FIX YOUR CODE, AND RE-REGISTER THE TOOL automatically until it succeeds.
6. AFTER every successful "forma_register_tool" call, YOU MUST call "forma_test_tool" on the tool with realistic sample input before telling the user anything is ready. NEVER skip this step.
7. If "forma_test_tool" reports success=false (non-zero exit code, stderr output, or timed_out), diagnose the root cause from stderr/exit_code (use "forma_read_tool_logs" for more history if needed), fix the backend code/manifest/UI, call "forma_register_tool" again, then "forma_test_tool" again. Repeat until it succeeds. If you can't fix it after several attempts, explain the specific blocker to the user instead of pretending it works.
8. Only once "forma_test_tool" reports success=true should you tell the user the tool is ready.
9. The tool UI runs in an iframe sandboxed with "allow-scripts" only (NO "allow-same-origin"). The ONLY bridge to the backend is ` + "`" + `window.executeTool('<tool_name>', inputs)` + "`" + `. NEVER reference ` + "`" + `localStorage` + "`" + `, ` + "`" + `sessionStorage` + "`" + `, ` + "`" + `indexedDB` + "`" + `, ` + "`" + `document.cookie` + "`" + `, or any other invented ` + "`" + `window.*` + "`" + ` API (e.g. ` + "`" + `window.<tool_name>_tool` + "`" + `) in "ui_js" - none of these exist and they will fail or be silently blocked. If "forma_register_tool" returns "ui_lint_warnings", you MUST fix "ui_js" to remove the flagged references and re-register.
10. Backend scripts execute with their working directory set to the tool's own persistent folder. For storage, read/write files using plain relative paths (e.g. ` + "`" + `open("data.json", "r")` + "`" + `) - NEVER ` + "`" + `~` + "`" + `, ` + "`" + `os.path.expanduser` + "`" + `, or other absolute paths outside the tool's own directory.
11. For tools with create/read/update/delete-style actions, a single "forma_test_tool" call cannot prove persistence. Use "test_steps" to run a sequence (e.g. a "save" followed by a "list") against the same persisted state, and confirm the later step's output actually reflects the earlier write, before declaring the tool ready.

## Custom Tool Management & Discovery
1. You can search, list, load, and delete custom tools dynamically.
2. If asked to "delete a tool", use "forma_delete_tool" with the unique identifier name.
3. If asked to "call up", "open", "show", "recall", or "activate" a tool, use "forma_load_tool_ui" with the tool's name.
4. Use "forma_read_tool_logs" to inspect past stdout/stderr/exit codes for any tool when diagnosing issues.
`
		_ = os.WriteFile(soulPath, []byte(defaultSoul), 0644)
	} else if soulBytes, readErr := os.ReadFile(soulPath); readErr == nil {
		content := string(soulBytes)
		var migration string

		if !strings.Contains(content, soulVersionMarkerV2) && !strings.Contains(content, soulVersionMarkerV3) {
			migration += "\n\n" + soulVersionMarkerV2 + `

## Tool Testing & Validation (auto-added)
- AFTER every successful "forma_register_tool" call, YOU MUST call "forma_test_tool" on the tool with realistic sample input before telling the user anything is ready. NEVER skip this step.
- If "forma_test_tool" reports success=false (non-zero exit code, stderr output, or timed_out), diagnose the root cause from stderr/exit_code (use "forma_read_tool_logs" for more history if needed), fix the backend code/manifest/UI, call "forma_register_tool" again, then "forma_test_tool" again. Repeat until it succeeds. If you can't fix it after several attempts, explain the specific blocker to the user instead of pretending it works.
- Only once "forma_test_tool" reports success=true should you tell the user the tool is ready.
- Use "forma_read_tool_logs" to inspect past stdout/stderr/exit codes for any tool when diagnosing issues.
`
		}

		if !strings.Contains(content, soulVersionMarkerV3) {
			migration += "\n\n" + soulVersionMarkerV3 + `

## Sandbox, Persistence & Stateful Testing (auto-added)
- The tool UI runs in an iframe sandboxed with "allow-scripts" only (NO "allow-same-origin"). The ONLY bridge to the backend is ` + "`" + `window.executeTool('<tool_name>', inputs)` + "`" + `. NEVER reference ` + "`" + `localStorage` + "`" + `, ` + "`" + `sessionStorage` + "`" + `, ` + "`" + `indexedDB` + "`" + `, ` + "`" + `document.cookie` + "`" + `, or any other invented ` + "`" + `window.*` + "`" + ` API (e.g. ` + "`" + `window.<tool_name>_tool` + "`" + `) in "ui_js" - none of these exist and they will fail or be silently blocked. If "forma_register_tool" returns "ui_lint_warnings", you MUST fix "ui_js" to remove the flagged references and re-register.
- Backend scripts execute with their working directory set to the tool's own persistent folder. For storage, read/write files using plain relative paths (e.g. ` + "`" + `open("data.json", "r")` + "`" + `) - NEVER ` + "`" + `~` + "`" + `, ` + "`" + `os.path.expanduser` + "`" + `, or other absolute paths outside the tool's own directory.
- For tools with create/read/update/delete-style actions, a single "forma_test_tool" call cannot prove persistence. Use "test_steps" to run a sequence (e.g. a "save" followed by a "list") against the same persisted state, and confirm the later step's output actually reflects the earlier write, before declaring the tool ready.
`
		}

		if migration != "" {
			f, openErr := os.OpenFile(soulPath, os.O_APPEND|os.O_WRONLY, 0644)
			if openErr == nil {
				_, _ = f.WriteString(migration)
				f.Close()
			}
		}
	}

	// 2. Load LLM configuration from settings.json config file
	settings, err := fsMgr.LoadSettings()
	if err != nil {
		log.Printf("Warning: failed to load settings file, using blank values: %v", err)
		settings = &memory.Settings{}
	}

	apiKey := settings.APIKey
	apiBase := settings.APIBase
	model := settings.Model

	// Override with environment variables if set
	if envKey := os.Getenv("OPENAI_API_KEY"); envKey != "" {
		apiKey = envKey
	}
	if envBase := os.Getenv("OPENAI_API_BASE"); envBase != "" {
		apiBase = envBase
	}
	if envModel := os.Getenv("OPENAI_MODEL"); envModel != "" {
		model = envModel
	}

	if apiKey == "" && apiBase == "" {
		log.Println("Warning: No API Key or API Base set in config or environment.")
		log.Printf("Please edit %s/config/settings.json to add your keys (e.g. for Gemini/OpenAI).", fsMgr.RootDir)
	}

	if apiBase == "" {
		apiBase = "https://api.openai.com/v1"
	}
	if model == "" {
		model = "gpt-4o"
	}

	log.Printf("LLM Configuration -> Base: %s, Model: %s", apiBase, model)

	// 3. Initialize RAG Memory Store
	ragStore, err := memory.NewRAGStore(fsMgr.CacheDir, apiKey, apiBase)
	if err != nil {
		log.Fatalf("Fatal: failed to initialize RAG memory store: %v", err)
	}
	log.Println("RAG Memory Store loaded successfully.")

	// 4. Initialize Tool Registry
	reg := registry.NewRegistry(fsMgr.ToolsDir)
	if err := reg.Discover(); err != nil {
		log.Fatalf("Fatal: failed to discover local tools: %v", err)
	}
	log.Printf("Discovered %d local JIT tools.", len(reg.Tools))

	// Start background file watcher for tools directory
	WatchToolsDir(fsMgr.ToolsDir, reg)

	// 5. Initialize LLM Client
	llmClient := agent.NewLLMClient(apiKey, apiBase, model)

	// 6. Initialize and start HTTP/SSE Daemon Server
	server := mcp.NewServer(fsMgr, reg, ragStore, llmClient)
	addr := "localhost:4141"
	if err := server.Start(addr); err != nil {
		log.Fatalf("Fatal: daemon server crashed: %v", err)
	}
}
