package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FSManager handles workspace directories and file read/writes under ~/.forma/
type FSManager struct {
	RootDir     string
	ConfigDir   string
	SessionsDir string
	DocsDir     string
	ToolsDir    string
	CacheDir    string
	LogsDir     string

	sessionMu sync.Map // map[sessionID]*sync.Mutex
}

// NewFSManager initializes and returns an FSManager, creating required directories.
func NewFSManager() (*FSManager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	root := filepath.Join(home, ".forma")
	mgr := &FSManager{
		RootDir:     root,
		ConfigDir:   filepath.Join(root, "config"),
		SessionsDir: filepath.Join(root, "sessions"),
		DocsDir:     filepath.Join(root, "docs"),
		ToolsDir:    filepath.Join(root, "tools"),
		CacheDir:    filepath.Join(root, "cache"),
		LogsDir:     filepath.Join(root, "logs"),
	}

	// Create directories if they do not exist
	dirs := []string{mgr.RootDir, mgr.ConfigDir, mgr.SessionsDir, mgr.DocsDir, mgr.ToolsDir, mgr.CacheDir, mgr.LogsDir}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	return mgr, nil
}

// sessionLock returns (creating if needed) the per-session mutex.
func (fs *FSManager) sessionLock(sessionID string) *sync.Mutex {
	mu, _ := fs.sessionMu.LoadOrStore(sessionID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// WriteFile writes data to a specific file within the ~/.forma hierarchy
func (fs *FSManager) WriteFile(subDir, fileName string, data []byte) error {
	destDir := filepath.Join(fs.RootDir, subDir)
	// Ensure we only write to subdirectories inside .forma for basic path traversal safety
	cleanedPath := filepath.Clean(filepath.Join(destDir, fileName))
	if filepath.Dir(cleanedPath) != cleanedPath && !filepath.HasPrefix(cleanedPath, fs.RootDir) {
		return fmt.Errorf("path traversal attempt blocked: %s", cleanedPath)
	}

	return os.WriteFile(cleanedPath, data, 0644)
}

// ReadFile reads data from a specific file within the ~/.forma hierarchy
func (fs *FSManager) ReadFile(subDir, fileName string) ([]byte, error) {
	destDir := filepath.Join(fs.RootDir, subDir)
	cleanedPath := filepath.Clean(filepath.Join(destDir, fileName))
	if filepath.Dir(cleanedPath) != cleanedPath && !filepath.HasPrefix(cleanedPath, fs.RootDir) {
		return nil, fmt.Errorf("path traversal attempt blocked: %s", cleanedPath)
	}

	return os.ReadFile(cleanedPath)
}

// AppendSessionLog appends a single line of log data to a session file (concurrency-safe).
func (fs *FSManager) AppendSessionLog(sessionID string, line []byte) error {
	mu := fs.sessionLock(sessionID)
	mu.Lock()
	defer mu.Unlock()

	filePath := filepath.Join(fs.SessionsDir, sessionID+".jsonl")
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open session log: %w", err)
	}
	defer f.Close()

	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("failed to write to session log: %w", err)
	}
	return nil
}

// SessionInfo summarises a stored session for the session browser.
type SessionInfo struct {
	ID          string    `json:"id"`
	MessageCount int      `json:"message_count"`
	LastUpdated time.Time `json:"last_updated"`
	Preview     string    `json:"preview"` // first user message
}

// ListSessions returns metadata for all sessions on disk, newest first.
func (fs *FSManager) ListSessions() ([]SessionInfo, error) {
	entries, err := os.ReadDir(fs.SessionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var sessions []SessionInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}

		sessionID := strings.TrimSuffix(e.Name(), ".jsonl")
		filePath := filepath.Join(fs.SessionsDir, e.Name())

		info, statErr := e.Info()
		si := SessionInfo{
			ID: sessionID,
		}
		if statErr == nil {
			si.LastUpdated = info.ModTime()
		}

		data, readErr := os.ReadFile(filePath)
		if readErr == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			count := 0
			for _, line := range lines {
				if strings.TrimSpace(line) == "" {
					continue
				}
				count++
				// Find first user message for preview
				if si.Preview == "" {
					var msg struct {
						Role    string `json:"role"`
						Content string `json:"content"`
					}
					if json.Unmarshal([]byte(line), &msg) == nil && msg.Role == "user" {
						if len(msg.Content) > 80 {
							si.Preview = msg.Content[:80] + "..."
						} else {
							si.Preview = msg.Content
						}
					}
				}
			}
			si.MessageCount = count
		}

		sessions = append(sessions, si)
	}

	// Sort newest first
	for i := 0; i < len(sessions)-1; i++ {
		for j := i + 1; j < len(sessions); j++ {
			if sessions[j].LastUpdated.After(sessions[i].LastUpdated) {
				sessions[i], sessions[j] = sessions[j], sessions[i]
			}
		}
	}

	return sessions, nil
}

// Settings stores standard configurations for LLM endpoints and keys
type Settings struct {
	APIKey  string `json:"api_key"`
	APIBase string `json:"api_base"`
	Model   string `json:"model"`
}

// LoadSettings loads settings from ~/.forma/config/settings.json or creates a default one if absent
func (fs *FSManager) LoadSettings() (*Settings, error) {
	settingsPath := filepath.Join(fs.ConfigDir, "settings.json")

	if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
		defaultSettings := &Settings{
			APIKey:  "",
			APIBase: "https://api.openai.com/v1",
			Model:   "gpt-4o",
		}

		bytes, err := json.MarshalIndent(defaultSettings, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("failed to marshal default settings: %w", err)
		}

		if err := os.WriteFile(settingsPath, bytes, 0644); err != nil {
			return nil, fmt.Errorf("failed to write default settings: %w", err)
		}

		return defaultSettings, nil
	}

	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read settings file: %w", err)
	}

	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("failed to parse settings JSON: %w", err)
	}

	return &s, nil
}
