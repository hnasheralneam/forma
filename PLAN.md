***

# FORMA: System Architecture & Implementation Blueprint

## 1. System Philosophy & Aesthetic
*   **Core Philosophy:** Just-In-Time (JIT) software synthesis, UNIX principles ("Everything is a file", human-readable text as the Source of Truth), and strict avoidance of feature bloat.
*   **Design Aesthetic:** "Glass Schematic" (Blueprint grids, sharp 0px border-radius glassmorphism, deep cobalt/navy backgrounds, cyan/white monospaced UI elements).
*   **Primary Languages:** Go (Backend/Core Orchestrator), JS/TS/HTML/CSS (Frontend Shell & JIT UIs).

---

## 2. Component Architecture

### 2.1 The Core Orchestrator (Go)
The backend is a lightweight, high-performance Go daemon.
*   **Agent Framework (The "LangGraph" of Go):** Instead of bloated frameworks, the system uses a **Go Context/Channel-based DAG (Directed Acyclic Graph)**. State is passed through a struct, and nodes (routing, tool-calling, synthesizing) are executed as Goroutines. *Reference libraries:* `tmc/langchaingo` (for basic LLM wrapping), but the graph logic is custom to remain lightweight.
*   **MCP Server:** The Go daemon runs an embedded **Model Context Protocol (MCP)** server.
    *   *Transport:* It exposes two transports: `stdio` (for CLI/Agent-to-Agent usage) and `SSE (Server-Sent Events) over HTTP` on `localhost:4141` (for the Frontend UI).
    *   *Role:* It exposes the local filesystem, tool registry, and memory RAG to any connected client.

### 2.2 The Memory Subsystem (UNIX File System + RAG)
Data is decoupled into human-readable text (Source of Truth) and compiled binary caches (for speed/RAG).

**Readable by the User (Source of Truth):**
*   `~/.forma/config/*.toml`: System and user facts (semantic memory).
*   `~/.forma/sessions/*.jsonl`: Full, append-only chat histories and raw tool calls. Easily `grep`-able.
*   `~/.forma/docs/*.md`: Markdown files serving as the user's personal wiki/API references.
*   `~/.forma/tools/*`: Directories containing generated tool code.

**Compiled/Binary (Disposable Caches):**
*   `~/.forma/cache/memory.db`: An embedded SQLite database using `sqlite-vec` (or a Go-native vector store like `chromem-go`).
*   *How RAG Works:* A Go background worker (daemon) tails the `sessions/*.jsonl` and `docs/*.md` files. Whenever a new chat turn or document is saved, the worker chunks it, creates an embedding, and stores it in the vector DB. The agent queries this vector DB to recall past conversations or documentation context, but the user never interacts with the DB directly.

### 2.3 The Tool Registry
Tools are discrete directories representing an atomic capability.
*   **Location:** `~/.forma/tools/<tool_name>/`
*   **Structure:**
    *   `manifest.yaml`: The MCP tool definition. Defines `name`, `description`, `input_schema` (JSON Schema), and `execution_command`.
    *   `backend.go` or `backend.py` or `backend.sh`: The execution script.
    *   `ui.js` / `ui.html`: (Optional) The Sandpack/Web-Component code that renders the tool in the UI.
*   **Execution:** When the LLM decides to call a tool, the Go Orchestrator reads `manifest.yaml`, spawns a subprocess (e.g., `os/exec` in Go), runs the backend script, captures `stdout`/`stderr`, and returns it to the LLM.

### 2.4 The Interface Shell (JS/HTML/CSS)
A lightweight web wrapper (Next.js, Vite, or Tauri for desktop).
*   It connects to the Go backend via the MCP SSE HTTP transport.
*   It acts as an empty "Drafting Canvas."
*   When a tool returns UI code (`ui.js`/`ui.html`), the Shell injects it safely into an isolated `iframe` or a Sandpack container, rendering the tool's interface instantly for the user.

---

## 3. Directory Structure (Codebase)

```text
forma/
├── cmd/
│   └── forma/                 # Main Go application entrypoint
│       └── main.go            # Initializes daemon, MCP server, and RAG worker
├── internal/
│   ├── agent/                 # The DAG-based State Machine (LangGraph equivalent)
│   │   ├── graph.go           # DAG logic (Nodes and Edges)
│   │   └── llm.go             # OpenAI/Anthropic API wrapper
│   ├── mcp/                   # MCP Server implementation
│   │   ├── server.go          # HTTP/SSE transport setup
│   │   └── handlers.go        # Handles tool/resource requests
│   ├── memory/                # File System and RAG operations
│   │   ├── fs.go              # Read/Write JSONL and TOML
│   │   └── rag.go             # Chunking and Vector DB ingestion
│   └── registry/              # Tool Discovery and Execution
│       ├── discover.go        # Scans ~/.forma/tools for manifest.yaml
│       └── runner.go          # Subprocess execution logic
├── web/                       # The Frontend App Shell
│   ├── package.json
│   ├── src/
│   │   ├── App.tsx            # Main Chat & Canvas interface
│   │   ├── McpClient.ts       # Connects to Go localhost:4141
│   │   └── components/
│   │       └── DynamicTool.tsx # Sandpack/iframe renderer for JIT tools
└── scripts/                   # Build and install scripts
```

---

## 4. Core System Tools (Exposed via MCP)

The Go backend must natively implement these core tools to allow the Agent to build and manage the system.

1.  **`forma_read_memory`**
    *   *Input:* `query` (string), `type` (enum: "semantic", "episodic", "docs").
    *   *Action:* Performs a vector similarity search on the SQLite vector cache or a literal text search on the JSONL/TOML files.
2.  **`forma_write_memory`**
    *   *Input:* `content` (string), `destination` (string path).
    *   *Action:* Appends to a `.jsonl` session file or writes a new `.md` fact to the docs folder. Triggers the async RAG indexer.
3.  **`forma_register_tool`**
    *   *Input:* `tool_name` (string), `manifest_yaml` (string), `backend_code` (string), `ui_code` (string).
    *   *Action:* Creates the `~/.forma/tools/<tool_name>/` directory, writes the files, and hot-reloads the local MCP server so the tool is instantly available.
4.  **`forma_list_tools`**
    *   *Input:* None.
    *   *Action:* Reads all `manifest.yaml` files and returns the available capabilities to the LLM.

---

## 5. Agent Bootstrapping Instructions (For the AI building this)

**Phase 1: The Go Daemon & Registry (Backend)**
1.  Initialize a Go module.
2.  Build the `internal/registry` package. It must be able to read a dummy `manifest.yaml` and execute a simple bash script via `os/exec`.
3.  Implement the MCP Server (`internal/mcp`) using an SSE HTTP transport exposing the registry.

**Phase 2: The Agent Graph & Memory (Backend)**
1.  Implement the File System memory (`internal/memory/fs.go`) to log all inputs to `~/.forma/sessions/timestamp.jsonl`.
2.  Build the State DAG (`internal/agent`). It should receive a prompt, check the Tool Registry, format the prompt, call the LLM, and loop if the LLM requests a tool execution.

**Phase 3: The Frontend Shell (Web)**
1.  Initialize a React/Vite project in `/web`.
2.  Implement the MCP Client to connect to the Go daemon.
3.  Build the "Glass Schematic" UI using Tailwind CSS (Deep blue, 1px cyan grids, 0px border-radius, backdrop blur).
4.  Implement a dynamic component renderer to display the HTML/JS outputted by JIT tools.

**Phase 4: RAG Integration**
1.  Add `sqlite-vec` or a lightweight Go vector DB.
2.  Create the background Goroutine that tails the file system and updates embeddings asynchronously, preventing UI blocking.
