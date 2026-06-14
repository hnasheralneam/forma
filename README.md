# Forma

I was inspired by a combination of Hermes' focus on simplicity, taking it further to make a simple polished surface, and teej_dv's video on Just-in-time software, which seems to be where high-level software is going: code built personally for each person, and ideally, on their system with local ai.

Forma is a pro-tier, highly capable Just-In-Time (JIT) software synthesis framework. It marries a high-performance, Go-based daemon orchestrator with a beautiful monospaced "Glass Schematic" React frontend.

---

## Technical Architecture

```text
               +----------------------------------------+
               |        Forma Frontend UI (React)       |
               +-------------------+--------------------+
                                   |
                     POST /api/chat | SSE Streams
                                   v
               +-------------------+--------------------+
               |         Go Daemon Orchestrator         |
               +---+-----------------+--------------+---+
                   |                 |              |
                   v (Pure Go)       v (Secure)     v (FS Load/Save)
           +-------+-------+  +------+------+  +----+----+
           |  Memory Store |  | Tool Runner |  | UNIX FS |
           | (In-Memory    |  | (os/exec    |  |  Cache  |
           |  Vector RAG)  |  |  direct)    |  | (~/.f)  |
           +---------------+  +-------------+  +---------+
```

*   **Go Daemon Core:** A lightweight local daemon listening on `localhost:4141`. Coordinates chat streaming, memory loading/saving, tool discovery, and secure subprocess tool execution.
*   **Pure-Go Vector Memory (RAG):** Thread-safe cosine similarity vector search over raw text logs, with background loading/saving to `~/.forma/cache/embeddings.json`. No dynamic CGO compiler requirements.
*   **Secure Subprocess Executor:** Bypasses shell parsing wholly, executing local JIT binaries directly with strict `stdin`/`stdout` JSON piping to completely prevent shell injections.
*   **Glass Schematic Interface:** Monospaced, technical layout featuring sharp CAD corners (`0px` borders), backdrop glassmorphism, and a sandboxed dynamic `iframe` JIT execution shell.

---

## System Requirements

*   **Go** (1.22+ recommended)
*   **Node.js** (v18+ recommended) & **npm**

---

## Installation & Setup

### 1. Simple Curl Installer

You can install, build, and initialize Forma using our unified setup script:

```bash
curl -fsSL https://raw.githubusercontent.com/username/forma/main/setup.sh | bash
```

*(Alternatively, run `./setup.sh` directly if cloned locally).*

---

## Manual Quickstart

### 1. Compile the Go Daemon
```bash
# Build the binary
go build -o dist/forma ./cmd/forma/main.go

# Export your LLM details
export OPENAI_API_KEY="your-api-key"
# Optional: export OPENAI_API_BASE="http://localhost:11434/v1" (if using Ollama)

# Start the daemon
./dist/forma
```

### 2. Run the React Web Shell
In a separate terminal:
```bash
cd web
npm install
npm run dev
```
Open `http://localhost:5173` in your browser.

---

## Model Configuration (settings.json)

Forma creates a default settings file at `~/.forma/config/settings.json` on its first run. You can edit this file to configure your preferred AI provider, base URL, API key, and model model:

```json
{
  "api_key": "your_api_key_here",
  "api_base": "https://api.openai.com/v1",
  "model": "gpt-4o"
}
```

### Examples

#### 1. Gemini (via OpenAI Compatibility Endpoint)
To use Google Gemini models, you can configure your settings as follows:
```json
{
  "api_key": "YOUR_GEMINI_API_KEY",
  "api_base": "https://generativelanguage.googleapis.com/v1beta/openai",
  "model": "gemini-1.5-pro"
}
```

#### 2. Local AI Models (via Ollama)
To run fully local AI:
```json
{
  "api_key": "",
  "api_base": "http://localhost:11434/v1",
  "model": "llama3"
}
```

*Note: Environment variables (`OPENAI_API_KEY`, `OPENAI_API_BASE`, `OPENAI_MODEL`) will always override settings defined in `settings.json` if they are set.*

---

## File System & UNIX Philosophy

All Forma directories adhere to human-readable paths under `~/.forma/`:
*   `~/.forma/config/` — System-wide facts and customization properties.
*   `~/.forma/sessions/` — Append-only JSONL files of full conversational turns, easily searchable with standard tools like `grep`.
*   `~/.forma/docs/` — Human-readable documentation, logs, and technical references.
*   `~/.forma/tools/` — Atomic subfolders containing YAML definitions, execution scripts, and JIT visual mockup assets.
