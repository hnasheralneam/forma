package registry

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ToolManifest represents the metadata and execution model for a JIT tool
type ToolManifest struct {
	Name             string         `yaml:"name" json:"name"`
	Description      string         `yaml:"description" json:"description"`
	InputSchema      map[string]any `yaml:"input_schema" json:"input_schema"`
	ExecutionCommand string         `yaml:"execution_command" json:"execution_command"`
}

// Tool wraps the folder path and manifest info
type Tool struct {
	Dir      string       `json:"dir"`
	Manifest ToolManifest `json:"manifest"`
}

// Registry manages the collection of available tools
type Registry struct {
	ToolsDir string
	Tools    map[string]Tool
}

// NewRegistry creates a registry instance for a specific tools directory
func NewRegistry(toolsDir string) *Registry {
	return &Registry{
		ToolsDir: toolsDir,
		Tools:    make(map[string]Tool),
	}
}

// Discover scans the tools directory and updates the tool map
func (r *Registry) Discover() error {
	newTools := make(map[string]Tool)

	entries, err := os.ReadDir(r.ToolsDir)
	if err != nil {
		if os.IsNotExist(err) {
			r.Tools = newTools
			return nil
		}
		return fmt.Errorf("failed to read tools directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		toolDir := filepath.Join(r.ToolsDir, entry.Name())
		manifestPath := filepath.Join(toolDir, "manifest.yaml")

		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			continue
		}

		manifestData, err := os.ReadFile(manifestPath)
		if err != nil {
			// Log or skip, let's return error or skip. Skip to keep registry resilient.
			continue
		}

		var manifest ToolManifest
		if err := yaml.Unmarshal(manifestData, &manifest); err != nil {
			continue
		}

		// Ensure tool name matches manifest name
		if manifest.Name == "" {
			manifest.Name = entry.Name()
		}

		newTools[manifest.Name] = Tool{
			Dir:      toolDir,
			Manifest: manifest,
		}
	}

	r.Tools = newTools
	return nil
}

// GetTool retrieves a tool by name
func (r *Registry) GetTool(name string) (Tool, bool) {
	t, ok := r.Tools[name]
	return t, ok
}
