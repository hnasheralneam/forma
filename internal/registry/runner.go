package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultExecutionTimeout bounds how long a tool subprocess may run before being killed.
const DefaultExecutionTimeout = 30 * time.Second

// RunResult captures the full outcome of a tool execution for logging and diagnostics.
type RunResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
	TimedOut   bool   `json:"timed_out"`
}

// RunToolWithResult executes a discovered tool securely with a bounded timeout, returning a
// detailed RunResult regardless of whether the underlying command succeeded. The returned error
// is non-nil only for request-setup failures (e.g. empty execution command, bad input encoding) -
// a non-zero exit code or timeout is reported via RunResult, not as an error.
func RunToolWithResult(ctx context.Context, tool Tool, input map[string]any, timeout time.Duration) (RunResult, error) {
	cmdStr := strings.TrimSpace(tool.Manifest.ExecutionCommand)
	if cmdStr == "" {
		return RunResult{}, fmt.Errorf("tool '%s' execution command is empty", tool.Manifest.Name)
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

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, binary, baseArgs...)
	cmd.Dir = tool.Dir // Set the working directory to the tool's directory

	// Pass input arguments via standard input in JSON format to prevent shell-escapes/command injections
	var stdinBuf bytes.Buffer
	if err := json.NewEncoder(&stdinBuf).Encode(input); err != nil {
		return RunResult{}, fmt.Errorf("failed to encode tool inputs: %w", err)
	}
	cmd.Stdin = &stdinBuf

	// Capture stdout and stderr
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	start := time.Now()
	err := cmd.Run()
	duration := time.Since(start)

	result := RunResult{
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrBuf.String(),
		DurationMs: duration.Milliseconds(),
	}

	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			result.TimedOut = true
			result.ExitCode = -1
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = -1
		}
	}

	return result, nil
}

// RunTool executes a discovered tool securely by running its executable with strict stdin JSON pipe,
// using the DefaultExecutionTimeout. Returns the raw stdout on success, or a formatted error
// including stderr (and timeout status) on failure.
func RunTool(ctx context.Context, tool Tool, input map[string]any) (string, error) {
	result, err := RunToolWithResult(ctx, tool, input, DefaultExecutionTimeout)
	if err != nil {
		return "", err
	}

	if result.TimedOut {
		return "", fmt.Errorf("tool execution timed out after %s (stderr: %s)", DefaultExecutionTimeout, strings.TrimSpace(result.Stderr))
	}

	if result.ExitCode != 0 {
		return "", fmt.Errorf("tool execution failed: exit status %d (stderr: %s)", result.ExitCode, strings.TrimSpace(result.Stderr))
	}

	return result.Stdout, nil
}
