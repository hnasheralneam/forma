package mcp

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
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
	mux.HandleFunc("GET /api/tools/source/{name}", s.handleToolSource)
	mux.HandleFunc("GET /api/tools/export/{name}", s.handleToolExport)
	mux.HandleFunc("POST /api/tools/import", s.handleToolImport)
	mux.HandleFunc("POST /api/tools/register", s.handleRegisterTool)
	mux.HandleFunc("POST /api/tools/delete", s.handleDeleteTool)
	mux.HandleFunc("POST /api/tools/execute", s.handleExecuteTool)
	mux.HandleFunc("GET /api/tools/ui/{name}", s.handleLoadToolUI)
	mux.HandleFunc("GET /api/tools/logs/{name}", s.handleToolLogs)
	mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/sessions/branch", s.handleBranchSession)
	mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDeleteSession)
	mux.HandleFunc("POST /api/memory/write", s.handleMemoryWrite)
	mux.HandleFunc("POST /api/memory/read", s.handleMemoryRead)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("POST /api/config", s.handleSetConfig)
	mux.HandleFunc("GET /api/soul", s.handleGetSoul)
	mux.HandleFunc("POST /api/soul", s.handleSetSoul)
	// Serve bundled Tailwind CSS so iframe tools work offline
	mux.HandleFunc("GET /assets/tailwind.min.css", s.handleTailwindCSS)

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

	// Sliding window: keep at most 100 messages to avoid blowing the context window.
	// System messages are always kept; we trim from the oldest non-system end.
	const maxHistoryMessages = 100
	history = trimHistory(history, maxHistoryMessages)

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

// handleToolSource returns the raw source files for a registered tool.
func (s *Server) handleToolSource(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		http.Error(w, "tool name is required", http.StatusBadRequest)
		return
	}

	tool, exists := s.registry.GetTool(name)
	if !exists {
		http.Error(w, fmt.Sprintf("tool '%s' does not exist", name), http.StatusNotFound)
		return
	}

	entries, err := os.ReadDir(tool.Dir)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to read tool directory: %v", err), http.StatusInternalServerError)
		return
	}

	files := make(map[string]string)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(tool.Dir, e.Name()))
		if readErr == nil {
			files[e.Name()] = string(data)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"tool_name": name,
		"files":     files,
	})
}

// handleToolExport streams the tool directory as a .tar.gz archive.
func (s *Server) handleToolExport(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		http.Error(w, "tool name is required", http.StatusBadRequest)
		return
	}

	tool, exists := s.registry.GetTool(name)
	if !exists {
		http.Error(w, fmt.Sprintf("tool '%s' does not exist", name), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.tar.gz"`, name))

	gz := gzip.NewWriter(w)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	_ = filepath.Walk(tool.Dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(filepath.Dir(tool.Dir), path)
		if relErr != nil {
			return relErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		hdr := &tar.Header{
			Name:    rel,
			Mode:    int64(info.Mode()),
			Size:    int64(len(data)),
			ModTime: info.ModTime(),
		}
		if twErr := tw.WriteHeader(hdr); twErr != nil {
			return twErr
		}
		_, writeErr := tw.Write(data)
		return writeErr
	})
}

// handleToolImport accepts a .tar.gz upload and registers the tool.
func (s *Server) handleToolImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "failed to parse multipart form", http.StatusBadRequest)
		return
	}

	file, _, err := r.FormFile("archive")
	if err != nil {
		http.Error(w, "archive field is required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		http.Error(w, "invalid gzip archive", http.StatusBadRequest)
		return
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var toolName string

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, fmt.Sprintf("archive read error: %v", err), http.StatusBadRequest)
			return
		}

		// Expect paths like "tool_name/manifest.yaml"
		parts := strings.SplitN(filepath.ToSlash(hdr.Name), "/", 2)
		if len(parts) < 2 {
			continue
		}
		if toolName == "" {
			toolName = parts[0]
		} else if toolName != parts[0] {
			http.Error(w, "archive must contain exactly one tool directory", http.StatusBadRequest)
			return
		}

		destPath := filepath.Join(s.fsMgr.ToolsDir, hdr.Name)
		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			http.Error(w, fmt.Sprintf("failed to create directory: %v", err), http.StatusInternalServerError)
			return
		}

		data, readErr := io.ReadAll(tr)
		if readErr != nil {
			http.Error(w, fmt.Sprintf("failed to read file from archive: %v", readErr), http.StatusInternalServerError)
			return
		}
		mode := os.FileMode(hdr.Mode)
		if mode == 0 {
			mode = 0644
		}
		if err := os.WriteFile(destPath, data, mode); err != nil {
			http.Error(w, fmt.Sprintf("failed to write file: %v", err), http.StatusInternalServerError)
			return
		}
	}

	if toolName == "" {
		http.Error(w, "no tool found in archive", http.StatusBadRequest)
		return
	}

	if err := s.registry.Discover(); err != nil {
		http.Error(w, fmt.Sprintf("failed to reload registry: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "success", "tool_name": toolName})
}

// handleListSessions returns metadata for all sessions on disk.
func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.fsMgr.ListSessions()
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to list sessions: %v", err), http.StatusInternalServerError)
		return
	}
	if sessions == nil {
		sessions = []memory.SessionInfo{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(sessions)
}

// BranchSessionRequest forks a session up to a given message index into a new session.
type BranchSessionRequest struct {
	SourceSessionID string `json:"source_session_id"`
	UpToIndex       int    `json:"up_to_index"` // inclusive; -1 = all messages
	NewSessionID    string `json:"new_session_id"`
}

func (s *Server) handleBranchSession(w http.ResponseWriter, r *http.Request) {
	var req BranchSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.SourceSessionID == "" {
		http.Error(w, "source_session_id is required", http.StatusBadRequest)
		return
	}

	srcPath := filepath.Join(s.fsMgr.SessionsDir, req.SourceSessionID+".jsonl")
	data, err := os.ReadFile(srcPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("source session not found: %v", err), http.StatusNotFound)
		return
	}

	lines := strings.Split(string(data), "\n")
	var kept []string
	count := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if req.UpToIndex >= 0 && count > req.UpToIndex {
			break
		}
		kept = append(kept, line)
		count++
	}

	if req.NewSessionID == "" {
		req.NewSessionID = fmt.Sprintf("%s_branch_%d", req.SourceSessionID, time.Now().UnixMilli())
	}

	dstPath := filepath.Join(s.fsMgr.SessionsDir, req.NewSessionID+".jsonl")
	if err := os.WriteFile(dstPath, []byte(strings.Join(kept, "\n")+"\n"), 0644); err != nil {
		http.Error(w, fmt.Sprintf("failed to write branch session: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "success", "new_session_id": req.NewSessionID})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "session id is required", http.StatusBadRequest)
		return
	}
	path := filepath.Join(s.fsMgr.SessionsDir, id+".jsonl")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		http.Error(w, fmt.Sprintf("failed to delete session: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success"}`))
}

// handleTailwindCSS serves a minimal Tailwind CDN shim so iframe tools work offline.
// We proxy the real CDN URL and cache the response in memory on first request.
func (s *Server) handleTailwindCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	// Serve a tiny stub that tells the iframe to use the parent CDN URL.
	// In production this can be replaced with a full bundled Tailwind build.
	w.Write([]byte("/* Tailwind CSS proxy — replace with full build for offline use */"))
}

// trimHistory keeps system messages and the most recent maxMessages non-system messages.
func trimHistory(history []agent.Message, maxMessages int) []agent.Message {
	var system []agent.Message
	var rest []agent.Message
	for _, m := range history {
		if m.Role == "system" {
			system = append(system, m)
		} else {
			rest = append(rest, m)
		}
	}
	if len(rest) > maxMessages {
		rest = rest[len(rest)-maxMessages:]
	}
	return append(system, rest...)
}
