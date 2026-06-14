package main

import (
	"log"
	"os"
	"path/filepath"

	"forma/internal/agent"
	"forma/internal/memory"
	"forma/internal/mcp"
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

	// Ensure default soul.md exists
	soulPath := filepath.Join(fsMgr.DocsDir, "soul.md")
	if _, err := os.Stat(soulPath); os.IsNotExist(err) {
		defaultSoul := `# System Persona Directives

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
6. Once successfully registered without errors, let the user know it is ready.

## Custom Tool Management & Discovery
1. You can search, list, load, and delete custom tools dynamically.
2. If asked to "delete a tool", use "forma_delete_tool" with the unique identifier name.
3. If asked to "call up", "open", "show", "recall", or "activate" a tool, use "forma_load_tool_ui" with the tool's name.
`
		_ = os.WriteFile(soulPath, []byte(defaultSoul), 0644)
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
