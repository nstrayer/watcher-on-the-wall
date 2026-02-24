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

**Centralized multi-repo model**: A single daemon watches all registered repositories. Global config, registry, DB, PID file, and IPC socket live in `~/.config/watcher/` (see `internal/paths/`). Per-repo overrides can be placed in `.watcher/config.yml` within each repo.

**Daemon + IPC model**: The `start` command forks a background daemon that polls git for new commits across all registered repos. CLI/TUI clients connect to the daemon over a Unix domain socket (`~/.config/watcher/watcher.sock`). This decouples the long-running watcher from the interactive UI.

**Request flow**: Git poll loop (`watcher`) detects new commits -> `orchestrator` dispatches all agents in parallel -> `backend` invokes Claude Code CLI (`claude --print --output-format json`) with diff context -> results route back through orchestrator which applies `can_commit` policy (auto-commit, prompt user via TUI, or report-only). All events carry a `repo_path` to identify which repository they belong to.

### Key Packages

- **`cli/`** -- Cobra command definitions: `init`, `start`, `stop`, `status`, `scan`
- **`daemon/`** -- Process daemonization, PID file (`.watcher/daemon.pid`), signal handling
- **`watcher/`** -- Git HEAD polling loop (2s default interval) and throttling (debounce or every-commit strategies)
- **`orchestrator/`** -- Dispatches all agents in parallel with `errgroup`, applies commit policies
- **`backend/`** -- `Backend` interface with Claude Code CLI implementation; constructs prompts, parses JSON output
- **`permissions/`** -- Glob-based `can_edit` enforcement preventing agents from touching unauthorized files
- **`ipc/`** -- Unix socket server/client with broadcast messaging; message types for agent lifecycle, proposals, and user actions
- **`tui/`** -- BubbleTea terminal UI with three tab views: Dashboard, Review, Logs
- **`config/`** -- YAML config parsing, validation, and global+per-repo merge logic
- **`paths/`** -- Resolves all global file paths (`~/.config/watcher/`)
- **`registry/`** -- YAML registry of watched repo paths with enabled/disabled state
- **`store/`** -- SQLite persistence for branch state, agent runs, and proposals (schema v2 with `repo_path`)
- **`git/`** -- Git operations: HEAD reading, diffs, staging, commits

### Runtime Files

Global state lives in `~/.config/watcher/` (or `$XDG_CONFIG_HOME/watcher/`):
- `config.yml` -- Global agent configuration (created by `init` wizard)
- `registry.yml` -- Registered repo paths and enabled state
- `watcher.db` -- SQLite database (branch state, agent runs, proposals)
- `daemon.pid` -- Running daemon PID
- `watcher.sock` -- IPC Unix socket

Per-repo overrides (optional) live in `.watcher/config.yml` within each repo.

## Key Dependencies

- **`spf13/cobra`** -- CLI framework
- **`charmbracelet/bubbletea`** + **`bubbles`** + **`lipgloss`** -- Terminal UI
- **`bmatcuk/doublestar`** -- Glob pattern matching for `can_edit` rules
- **`golang.org/x/sync`** -- `errgroup` for parallel agent dispatch

## Agent Notes

Detailed architectural notes, protocol docs, and gotchas are maintained in
`thoughts/agent-notes/`. Consult these for deeper context on specific subsystems
(e.g., multi-repo architecture, DB schema migrations, IPC protocol, security conventions).
