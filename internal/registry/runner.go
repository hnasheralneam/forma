package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// RunTool executes a discovered tool securely by running its executable with strict stdin JSON pipe
func RunTool(ctx context.Context, tool Tool, input map[string]any) (string, error) {
	cmdStr := strings.TrimSpace(tool.Manifest.ExecutionCommand)
	if cmdStr == "" {
		return "", fmt.Errorf("tool '%s' execution command is empty", tool.Manifest.Name)
	}

	// Split execution command securely to extract binary and base arguments
	parts := strings.Fields(cmdStr)
	binary := parts[0]
	baseArgs := parts[1:]

	// If binary is relative (e.g. ./backend.sh), resolve it against the tool's actual directory
	if strings.HasPrefix(binary, "./") || !filepath.IsAbs(binary) {
		// First check if it exists inside the tool directory
		localPath := filepath.Join(tool.Dir, binary)
		if _, err := exec.LookPath(localPath); err == nil {
			binary = localPath
		}
	}

	cmd := exec.CommandContext(ctx, binary, baseArgs...)
	cmd.Dir = tool.Dir // Set the working directory to the tool's directory

	// Pass input arguments via standard input in JSON format to prevent shell-escapes/command injections
	var stdinBuf bytes.Buffer
	if err := json.NewEncoder(&stdinBuf).Encode(input); err != nil {
		return "", fmt.Errorf("failed to encode tool inputs: %w", err)
	}
	cmd.Stdin = &stdinBuf

	// Capture stdout and stderr
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("tool execution failed: %w (stderr: %s)", err, strings.TrimSpace(stderrBuf.String()))
	}

	return stdoutBuf.String(), nil
}
