package mcp

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"forma/internal/agent"
	"forma/internal/memory"
	"forma/internal/registry"
)

type Server struct {
	fsMgr    *memory.FSManager
	registry *registry.Registry
	ragStore *memory.RAGStore
	llm      *agent.LLMClient
}

func NewServer(fsMgr *memory.FSManager, reg *registry.Registry, rag *memory.RAGStore, llm *agent.LLMClient) *Server {
	return &Server{
		fsMgr:    fsMgr,
		registry: reg,
		ragStore: rag,
		llm:      llm,
	}
}

func (s *Server) Start(addr string) error {
	mux := http.NewServeMux()

	mux.HandleFunc("OPTIONS /", s.handleCORS)
	mux.HandleFunc("POST /api/chat", s.handleChat)
	mux.HandleFunc("GET /api/tools", s.handleListTools)
	mux.HandleFunc("POST /api/tools/register", s.handleRegisterTool)
	mux.HandleFunc("POST /api/tools/delete", s.handleDeleteTool)
	mux.HandleFunc("POST /api/tools/execute", s.handleExecuteTool)
	mux.HandleFunc("GET /api/tools/ui/{name}", s.handleLoadToolUI)
	mux.HandleFunc("GET /api/tools/logs/{name}", s.handleToolLogs)
	mux.HandleFunc("POST /api/memory/write", s.handleMemoryWrite)
	mux.HandleFunc("POST /api/memory/read", s.handleMemoryRead)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("POST /api/config", s.handleSetConfig)
	mux.HandleFunc("GET /api/soul", s.handleGetSoul)
	mux.HandleFunc("POST /api/soul", s.handleSetSoul)

	// Wrap mux with a lightweight logger and CORS handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, PUT, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		mux.ServeHTTP(w, r)
	})

	log.Printf("Starting Go daemon on %s", addr)
	return http.ListenAndServe(addr, handler)
}

func (s *Server) handleCORS(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

type ChatRequest struct {
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt"`
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.SessionID == "" {
		req.SessionID = "default"
	}

	// 1. Read existing history from session JSONL
	history := make([]agent.Message, 0)
	sessionPath := filepath.Join(s.fsMgr.SessionsDir, req.SessionID+".jsonl")
	if data, err := os.ReadFile(sessionPath); err == nil && len(data) > 0 {
		lines := strings.Split(string(data), "\n")
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var msg agent.Message
			if err := json.Unmarshal([]byte(line), &msg); err == nil {
				history = append(history, msg)
			}
		}
	}

	// 2. Append the new user prompt to history and local log
	userMsg := agent.Message{Role: "user", Content: req.Prompt}
	history = append(history, userMsg)
	if userLine, err := json.Marshal(userMsg); err == nil {
		s.fsMgr.AppendSessionLog(req.SessionID, userLine)
	}

	// Setup SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	eventChan := make(chan agent.Event, 30)
	ctx := r.Context()

	// Run agent in a separate goroutine
	go func() {
		finalHistory, err := agent.RunAgentLoop(ctx, history, s.registry, s.llm, s.ragStore, s.fsMgr, eventChan)
		if err == nil {
			// Save new assistant outputs to session JSONL (only the new ones)
			newCount := len(finalHistory) - len(history)
			if newCount > 0 {
				for i := len(history); i < len(finalHistory); i++ {
					if line, err := json.Marshal(finalHistory[i]); err == nil {
						s.fsMgr.AppendSessionLog(req.SessionID, line)
					}
				}
			}
		}
	}()

	// Read events and stream them as SSE
	for event := range eventChan {
		data, err := json.Marshal(event)
		if err != nil {
			continue
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}
}

func (s *Server) handleListTools(w http.ResponseWriter, r *http.Request) {
	s.registry.Discover() // hot reload
	tools := make([]registry.Tool, 0, len(s.registry.Tools))
	for _, tool := range s.registry.Tools {
		tools = append(tools, tool)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tools)
}

type RegisterToolRequest struct {
	ToolName        string `json:"tool_name"`
	ManifestYAML    string `json:"manifest_yaml"`
	BackendCode     string `json:"backend_code"`
	BackendFileName string `json:"backend_file_name"`
	UIHTML          string `json:"ui_html"`
	UIJS            string `json:"ui_js"`
}

func (s *Server) handleRegisterTool(w http.ResponseWriter, r *http.Request) {
	var req RegisterToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.ToolName == "" || req.ManifestYAML == "" {
		http.Error(w, "tool_name and manifest_yaml are required", http.StatusBadRequest)
		return
	}

	toolDir := filepath.Join(s.fsMgr.ToolsDir, req.ToolName)
	if err := os.MkdirAll(toolDir, 0755); err != nil {
		http.Error(w, fmt.Sprintf("failed to create tool directory: %v", err), http.StatusInternalServerError)
		return
	}

	// Write manifest.yaml
	if err := os.WriteFile(filepath.Join(toolDir, "manifest.yaml"), []byte(req.ManifestYAML), 0644); err != nil {
		http.Error(w, fmt.Sprintf("failed to write manifest: %v", err), http.StatusInternalServerError)
		return
	}

	// Write backend logic if provided
	if req.BackendCode != "" && req.BackendFileName != "" {
		backendPath := filepath.Join(toolDir, req.BackendFileName)
		if err := os.WriteFile(backendPath, []byte(req.BackendCode), 0755); err != nil {
			http.Error(w, fmt.Sprintf("failed to write backend script: %v", err), http.StatusInternalServerError)
			return
		}
		// Install dependencies automatically
		if err := registry.InstallDependencies(toolDir, req.BackendFileName, req.BackendCode); err != nil {
			log.Printf("Warning: failed to install dependencies: %v", err)
		}
	}

	// Write UI files if provided
	if req.UIHTML != "" {
		if err := os.WriteFile(filepath.Join(toolDir, "ui.html"), []byte(req.UIHTML), 0644); err != nil {
			http.Error(w, fmt.Sprintf("failed to write ui.html: %v", err), http.StatusInternalServerError)
			return
		}
	}
	if req.UIJS != "" {
		if err := os.WriteFile(filepath.Join(toolDir, "ui.js"), []byte(req.UIJS), 0644); err != nil {
			http.Error(w, fmt.Sprintf("failed to write ui.js: %v", err), http.StatusInternalServerError)
			return
		}
	}

	// Hot-reload
	if err := s.registry.Discover(); err != nil {
		http.Error(w, fmt.Sprintf("failed to reload tools registry: %v", err), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"success"}`))
}

type MemoryWriteRequest struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Source string `json:"source"`
}

func (s *Server) handleMemoryWrite(w http.ResponseWriter, r *http.Request) {
	var req MemoryWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Text == "" {
		http.Error(w, "text is required", http.StatusBadRequest)
		return
	}

	if req.ID == "" {
		req.ID = fmt.Sprintf("mem_%d", time.Now().UnixNano())
	}

	if err := s.ragStore.AddDocument(r.Context(), req.ID, req.Text, req.Source); err != nil {
		http.Error(w, fmt.Sprintf("failed to write memory: %v", err), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"success","id":"` + req.ID + `"}`))
}

type MemoryReadRequest struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
}

func (s *Server) handleMemoryRead(w http.ResponseWriter, r *http.Request) {
	var req MemoryReadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Query == "" {
		http.Error(w, "query is required", http.StatusBadRequest)
		return
	}

	if req.TopK <= 0 {
		req.TopK = 5
	}

	results, err := s.ragStore.Search(r.Context(), req.Query, req.TopK)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to search memory: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	settings, err := s.fsMgr.LoadSettings()
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to load settings: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(settings)
}

func (s *Server) handleSetConfig(w http.ResponseWriter, r *http.Request) {
	var req memory.Settings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid settings payload", http.StatusBadRequest)
		return
	}

	// Save settings to ~/.forma/config/settings.json
	settingsPath := filepath.Join(s.fsMgr.ConfigDir, "settings.json")
	bytes, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to marshal settings: %v", err), http.StatusInternalServerError)
		return
	}

	if err := os.WriteFile(settingsPath, bytes, 0644); err != nil {
		http.Error(w, fmt.Sprintf("failed to write settings: %v", err), http.StatusInternalServerError)
		return
	}

	// Hot swap credentials in memory
	s.llm.APIKey = req.APIKey
	s.llm.APIBase = req.APIBase
	s.llm.Model = req.Model
	s.ragStore.UpdateConfig(req.APIKey, req.APIBase)

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success"}`))
}

func (s *Server) handleGetSoul(w http.ResponseWriter, r *http.Request) {
	soulPath := filepath.Join(s.fsMgr.DocsDir, "soul.md")
	content, err := os.ReadFile(soulPath)
	if err != nil {
		if os.IsNotExist(err) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"content":""}`))
			return
		}
		http.Error(w, fmt.Sprintf("failed to read soul: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	resp := map[string]string{"content": string(content)}
	json.NewEncoder(w).Encode(resp)
}

type SetSoulRequest struct {
	Content string `json:"content"`
}

func (s *Server) handleSetSoul(w http.ResponseWriter, r *http.Request) {
	var req SetSoulRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid soul payload", http.StatusBadRequest)
		return
	}

	soulPath := filepath.Join(s.fsMgr.DocsDir, "soul.md")
	if err := os.WriteFile(soulPath, []byte(req.Content), 0644); err != nil {
		http.Error(w, fmt.Sprintf("failed to write soul: %v", err), http.StatusInternalServerError)
		return
	}

	// Also index soul.md in RAG memory!
	err := s.ragStore.AddDocument(r.Context(), "soul_md", req.Content, "soul")
	if err != nil {
		log.Printf("Warning: failed to index soul.md into RAG: %v", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success"}`))
}

type DeleteToolRequest struct {
	ToolName string `json:"tool_name"`
}

func (s *Server) handleDeleteTool(w http.ResponseWriter, r *http.Request) {
	var req DeleteToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.ToolName == "" {
		http.Error(w, "tool_name is required", http.StatusBadRequest)
		return
	}

	toolDir := filepath.Join(s.fsMgr.ToolsDir, req.ToolName)
	if err := os.RemoveAll(toolDir); err != nil {
		http.Error(w, fmt.Sprintf("failed to delete tool directory: %v", err), http.StatusInternalServerError)
		return
	}

	if err := s.registry.Discover(); err != nil {
		http.Error(w, fmt.Sprintf("failed to reload tools registry: %v", err), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"success"}`))
}

type ExecuteToolRequest struct {
	ToolName string         `json:"tool_name"`
	Inputs   map[string]any `json:"inputs"`
}

func (s *Server) handleExecuteTool(w http.ResponseWriter, r *http.Request) {
	var req ExecuteToolRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.ToolName == "" {
		http.Error(w, "tool_name is required", http.StatusBadRequest)
		return
	}

	tool, exists := s.registry.GetTool(req.ToolName)
	if !exists {
		http.Error(w, fmt.Sprintf("tool '%s' does not exist", req.ToolName), http.StatusNotFound)
		return
	}

	res, err := registry.RunToolWithResult(r.Context(), tool, req.Inputs, registry.DefaultExecutionTimeout)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to execute tool: %v", err), http.StatusInternalServerError)
		return
	}

	entry := registry.ExecutionLogEntry{
		Timestamp:  time.Now(),
		ToolName:   req.ToolName,
		Mode:       "ui_invocation",
		Input:      req.Inputs,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		ExitCode:   res.ExitCode,
		DurationMs: res.DurationMs,
		TimedOut:   res.TimedOut,
		Success:    res.ExitCode == 0 && !res.TimedOut,
	}
	if res.TimedOut {
		entry.Error = fmt.Sprintf("execution timed out after %s", registry.DefaultExecutionTimeout)
	}
	_ = registry.AppendExecutionLog(s.fsMgr.LogsDir, req.ToolName, entry)

	if res.TimedOut {
		http.Error(w, fmt.Sprintf("tool execution timed out after %s (stderr: %s)", registry.DefaultExecutionTimeout, strings.TrimSpace(res.Stderr)), http.StatusInternalServerError)
		return
	}
	if res.ExitCode != 0 {
		http.Error(w, fmt.Sprintf("tool execution failed: exit status %d (stderr: %s)", res.ExitCode, strings.TrimSpace(res.Stderr)), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	resp := map[string]string{
		"status": "success",
		"output": res.Stdout,
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleToolLogs(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		http.Error(w, "tool name is required", http.StatusBadRequest)
		return
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	logs, err := registry.ReadExecutionLogs(s.fsMgr.LogsDir, name, limit)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to read tool logs: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	resp := map[string]any{
		"tool_name": name,
		"logs":      logs,
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleLoadToolUI(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		name = r.URL.Query().Get("name")
	}

	if name == "" {
		http.Error(w, "tool name is required", http.StatusBadRequest)
		return
	}

	tool, exists := s.registry.GetTool(name)
	if !exists {
		http.Error(w, fmt.Sprintf("tool '%s' does not exist", name), http.StatusNotFound)
		return
	}

	uiHTMLBytes, _ := os.ReadFile(filepath.Join(tool.Dir, "ui.html"))
	uiJSBytes, _ := os.ReadFile(filepath.Join(tool.Dir, "ui.js"))

	uiHTML := string(uiHTMLBytes)
	uiJS := string(uiJSBytes)

	// If ui.html is empty, generate automatic UI
	if uiHTML == "" {
		uiHTML, uiJS = registry.GenerateAutoUI(tool.Manifest)
	}

	w.Header().Set("Content-Type", "application/json")
	resp := map[string]string{
		"status":    "success",
		"tool_name": name,
		"ui_html":   uiHTML,
		"ui_js":     uiJS,
	}
	json.NewEncoder(w).Encode(resp)
}
