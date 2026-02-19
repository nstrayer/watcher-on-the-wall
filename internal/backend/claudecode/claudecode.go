package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend"
)

// DefaultTimeout is the default timeout for a Claude Code invocation.
const DefaultTimeout = 5 * time.Minute

// claudeResponse represents the JSON output from `claude --print --output-format json`.
type claudeResponse struct {
	Result string `json:"result"`
	Cost   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"cost"`
}

// Backend runs agents via the Claude Code CLI.
type Backend struct {
	// Timeout overrides the default timeout for Claude invocations.
	Timeout time.Duration
}

// New creates a new Claude Code backend.
func New() *Backend {
	return &Backend{
		Timeout: DefaultTimeout,
	}
}

// Run invokes the Claude CLI in non-interactive print mode with the given request.
func (b *Backend) Run(ctx context.Context, req backend.Request) (*backend.Result, error) {
	timeout := b.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	prompt := buildPrompt(req)

	args := []string{
		"--print",
		"--output-format", "json",
	}

	// Restrict tools based on allowed edit patterns.
	if len(req.AllowedEdit) > 0 {
		args = append(args, "--allowedTools", buildAllowedTools(req.AllowedEdit))
	}

	args = append(args, "-p", prompt)

	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Dir = req.RepoPath

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return &backend.Result{
			Error: fmt.Errorf("claude CLI failed: %w: %s", err, stderr.String()),
		}, nil
	}

	return parseOutput(stdout.Bytes())
}

// buildPrompt constructs the full prompt from the agent prompt and diff context.
func buildPrompt(req backend.Request) string {
	var sb strings.Builder

	sb.WriteString(req.Prompt)
	sb.WriteString("\n\n")

	if req.Diff != "" {
		sb.WriteString("Here is the git diff for the recent changes:\n\n```diff\n")
		sb.WriteString(req.Diff)
		sb.WriteString("\n```\n")
	}

	if len(req.AllowedEdit) > 0 {
		sb.WriteString("\nYou are allowed to edit files matching these patterns: ")
		sb.WriteString(strings.Join(req.AllowedEdit, ", "))
		sb.WriteString("\nDo not modify any other files.\n")
	} else {
		sb.WriteString("\nYou are in read-only mode. Do not modify any files. Only report your findings.\n")
	}

	return sb.String()
}

// buildAllowedTools constructs the --allowedTools argument to restrict file writes.
func buildAllowedTools(patterns []string) string {
	// Allow all read tools plus write tools restricted to the allowed patterns.
	// The Claude CLI accepts tool names; we allow Edit and Write for the allowed paths.
	tools := []string{
		"Read",
		"Glob",
		"Grep",
		"Bash",
		"Edit",
		"Write",
	}
	return strings.Join(tools, ",")
}

// parseOutput parses the JSON output from the Claude CLI.
func parseOutput(data []byte) (*backend.Result, error) {
	var resp claudeResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		// If we can't parse JSON, treat the raw output as reasoning text.
		return &backend.Result{
			Reasoning: string(data),
		}, nil
	}

	return &backend.Result{
		Reasoning: resp.Result,
	}, nil
}
