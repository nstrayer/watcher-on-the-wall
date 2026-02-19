# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Watcher on the Wall is a Go CLI tool that runs LLM agents automatically on each git commit. It watches a repository for new commits, dispatches configured agents (e.g., docs-sync, changelog, security-review) against diffs, and either auto-commits results or surfaces proposals for user approval via a terminal UI.

## Build & Run

```bash
# Build binary
go build -o watcher ./cmd/watcher

# Run directly
go run ./cmd/watcher

# Run specific subcommand
go run ./cmd/watcher init
go run ./cmd/watcher start --foreground
go run ./cmd/watcher stop
go run ./cmd/watcher status
go run ./cmd/watcher scan
```

There is no Makefile, task runner, linter config, or CI pipeline yet. No tests exist.

## Architecture

The binary entry point is `cmd/watcher/main.go`. All packages live under `internal/`.

**Daemon + IPC model**: The `start` command forks a background daemon that polls git for new commits. CLI/TUI clients connect to the daemon over a Unix domain socket (`.watcher/watcher.sock`). This decouples the long-running watcher from the interactive UI.

**Request flow**: Git poll loop (`watcher`) detects new commits -> `orchestrator` dispatches all agents in parallel -> `backend` invokes Claude Code CLI (`claude --print --output-format json`) with diff context -> results route back through orchestrator which applies `can_commit` policy (auto-commit, prompt user via TUI, or report-only).

### Key Packages

- **`cli/`** -- Cobra command definitions: `init`, `start`, `stop`, `status`, `scan`
- **`daemon/`** -- Process daemonization, PID file (`.watcher/daemon.pid`), signal handling
- **`watcher/`** -- Git HEAD polling loop (2s default interval) and throttling (debounce or every-commit strategies)
- **`orchestrator/`** -- Dispatches all agents in parallel with `errgroup`, applies commit policies
- **`backend/`** -- `Backend` interface with Claude Code CLI implementation; constructs prompts, parses JSON output
- **`permissions/`** -- Glob-based `can_edit` enforcement preventing agents from touching unauthorized files
- **`ipc/`** -- Unix socket server/client with broadcast messaging; message types for agent lifecycle, proposals, and user actions
- **`tui/`** -- BubbleTea terminal UI with three tab views: Dashboard, Review, Logs
- **`config/`** -- YAML config parsing and validation (`.watcher/config.yml`)
- **`state/`** -- JSON state persistence (`.watcher/state.json`) for tracking processed commits
- **`git/`** -- Git operations: HEAD reading, diffs, staging, commits

### Runtime Files

All runtime state lives in `.watcher/` at the repo root:
- `config.yml` -- Agent configuration (created by `init` wizard)
- `state.json` -- Processed commit tracking
- `daemon.pid` -- Running daemon PID
- `watcher.sock` -- IPC Unix socket

## Key Dependencies

- **`spf13/cobra`** -- CLI framework
- **`charmbracelet/bubbletea`** + **`bubbles`** + **`lipgloss`** -- Terminal UI
- **`bmatcuk/doublestar`** -- Glob pattern matching for `can_edit` rules
- **`golang.org/x/sync`** -- `errgroup` for parallel agent dispatch
