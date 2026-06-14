# Forma

Just-In-Time (JIT) software synthesis system: a Go daemon that orchestrates an LLM agent capable of generating, registering, and running custom local tools on demand, paired with a React "Glass Schematic" frontend.

See `DESIGN.md` for the visual design language and `PLAN.md` for the architecture blueprint and directory layout.

## Architecture

- **Go daemon** (`cmd/forma/main.go`): entrypoint, initializes the filesystem manager, settings, agent graph, MCP server, and tool registry.
- **Agent** (`internal/agent/`): Go Context/Channel-based DAG (custom, no LangChain-style framework). `graph.go` holds node/edge logic and streams `Event`s (message/tool_start/tool_end/error/done) to the client; `llm.go` wraps the OpenAI-compatible API.
- **Memory** (`internal/memory/`): `fs.go` manages `~/.forma/` (config, sessions, docs, tools); `rag.go` does chunking + in-memory vector search (cosine similarity) over session/doc text, cached to `~/.forma/cache/embeddings.json`.
- **Registry** (`internal/registry/`): discovers tools from `~/.forma/tools/<tool_name>/manifest.yaml`, runs them as subprocesses via `os/exec` with strict JSON stdin/stdout piping (no shell parsing — avoids injection).
- **MCP server** (`internal/mcp/server.go`): exposes registry/memory over SSE on `localhost:4141` for the frontend, plus stdio transport.
- **Frontend** (`web/`): Vite + React 19 + Tailwind 4. `App.tsx` is the main chat/canvas shell; dynamic JIT tool UIs render in sandboxed iframes.

## Build & Run

```bash
# Go daemon
go build -o dist/forma ./cmd/forma/
export OPENAI_API_KEY="..."   # or set via ~/.forma/config/settings.json
./dist/forma

# Frontend (separate terminal)
cd web && npm install && npm run dev   # http://localhost:5173
```

## Tests & Lint

```bash
go test ./...
cd web && npm run lint
cd web && npm run build   # tsc -b && vite build
```

## Conventions

- LLM config (api_key/api_base/model) loads from `~/.forma/config/settings.json`, overridable by `OPENAI_API_KEY`/`OPENAI_API_BASE`/`OPENAI_MODEL` env vars (env wins).
- Tool execution must go through `os/exec` directly — never shell out via `sh -c` — to keep subprocess execution injection-free.
- `~/.forma/` follows UNIX philosophy: human-readable text (TOML/JSONL/Markdown/YAML) is the source of truth; SQLite/vector caches under `~/.forma/cache/` are disposable and rebuildable.
- Design language is "Glass Schematic": 0px border-radius, deep cobalt/navy backgrounds, cyan (`#00E5FF`) accents, heavy backdrop blur, monospaced fonts (JetBrains Mono/Fira Code for code, Space Grotesk/Inter for headers). Follow `DESIGN.md` for any UI work.

## Development Tips

- **A dev daemon is often already running on `localhost:4141`.** Before starting `./dist/forma` or a test instance yourself, check for an existing process (`lsof -i:4141`) — don't kill it blindly, it may be the user's active session with a real LLM configured. If you need to run your own instance, point it at a different port/`HOME` (e.g. `HOME=/tmp/formahome ./dist/forma`) or use a scratch dir for `~/.forma/`.
- **`GenerateChatCompletion` (`internal/agent/llm.go`) always sends `stream: true`** and parses the response as SSE (`data: {...}\n\n` chunks, terminated by `data: [DONE]`), accumulating `delta.content` and `delta.tool_calls` into a final `Message`. Any mock/test LLM server **must** respond in this chunked SSE format (see `internal/agent/graph_test.go` for a reference mock) — a plain JSON `ChatResponse` body will be silently ignored and produce zero events.
- `message` events are now streamed live token-by-token from inside `GenerateChatCompletion` via the `eventChan` passed through `RunAgentLoop`. Don't re-emit the final assistant content again after the LLM call returns — that would duplicate it.
- The "ASSEMBLING CAPABILITY" / JIT-compiler loading animation in `App.tsx` is driven by `buildingToolName`, which is set/cleared based on `tool_start`/`tool_end` events where `tool_name === 'forma_register_tool'`. If you touch the tool-call event flow in `graph.go`, make sure `tool_start`/`tool_end` are still emitted for every tool call (native and non-native) so this animation and the `executions` panel keep working.
- Run `go build ./... && go vet ./... && go test ./...` after backend changes, and `cd web && npx tsc -b` after frontend changes, to catch regressions quickly.
- `web` has 5 pre-existing `@typescript-eslint/no-explicit-any` lint errors in `App.tsx` (unrelated `any` usages in type defs) — don't treat these as regressions you introduced unless you touched those lines.
