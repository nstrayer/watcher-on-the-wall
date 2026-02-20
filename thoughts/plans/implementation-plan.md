# Watcher on the Wall -- Implementation Plan

**Status:** Approved
**Created:** 2026-02-19

## Context

We're building a Go CLI tool that watches a local git repo for new commits and runs user-configured LLM agents (via Claude Code) to catch quality issues like stale docs, missing changelog entries, and security problems. The PRD is at `thoughts/prds/watcher-on-the-wall.md`. This is a greenfield project -- no code exists yet.

### Key decisions
- **Go** with cobra (CLI) + bubbletea (TUI)
- **Poll git log** to detect commits on the current branch
- **Claude Code CLI subprocess** as the backend (spawn `claude` command)
- **Parallel** agent execution with file-conflict serialization
- **Config** lives at `.watcher/config.yml`
- **Full TUI** from the start for reviewing proposals
- **Daemon** with Unix domain socket IPC to the TUI

---

## Project Structure

```
watcher-on-the-wall/
  cmd/
    watcher/
      main.go              # Entry point
  internal/
    cli/
      root.go              # Cobra root command
      init.go              # watcher init
      start.go             # watcher start (daemonize)
      stop.go              # watcher stop
      scan.go              # watcher scan
      status.go            # watcher status
    config/
      config.go            # YAML config structs + loading
    git/
      git.go               # Git operations (log, diff, commit, current branch)
    watcher/
      watcher.go           # Core polling loop + commit detection
      throttle.go          # Debounce / every-commit logic
    orchestrator/
      orchestrator.go      # Matches commits to agents, dispatches, enforces permissions
    backend/
      backend.go           # Backend interface
      claudecode/
        claudecode.go      # Claude Code subprocess wrapper
    permissions/
      permissions.go       # Glob-based file permission checking
    daemon/
      daemon.go            # Daemonization, PID file, signal handling
    ipc/
      ipc.go               # Unix domain socket server/client for daemon<->TUI
      messages.go          # IPC message types
    tui/
      tui.go               # Bubbletea main model
      views/
        dashboard.go       # Agent status dashboard
        review.go          # Diff review + approve/reject
        logs.go            # Log viewer
    state/
      state.go             # Persist last-seen SHA, pending proposals to .watcher/state.json
  go.mod
  go.sum
```

## Key Interfaces

```go
// backend/backend.go
type Result struct {
    Reasoning    string            // Agent's explanation of what it found
    FileChanges  map[string]string // filepath -> new content (files the agent modified)
    Error        error
}

type Backend interface {
    Run(ctx context.Context, req Request) (*Result, error)
}

type Request struct {
    AgentName   string
    Prompt      string
    Diff        string   // Git diff to analyze
    RepoPath    string
    AllowedEdit []string // Glob patterns the agent may write to
}
```

```go
// orchestrator -- core dispatch logic
// 1. Get diff for new commit(s)
// 2. For each agent, check if watch globs match any changed files
// 3. Apply throttle logic (debounce: accumulate diffs; every-commit: run immediately)
// 4. Dispatch matched agents in parallel via Backend.Run()
// 5. For each result:
//    - Validate file changes against can_edit globs (reject unauthorized changes)
//    - can_commit:true  -> git commit directly with [watcher][name] prefix
//    - can_commit:prompt -> send proposal to TUI via IPC
//    - can_commit:false  -> send report to TUI via IPC
```

## Implementation Phases

### Phase 1: Project scaffold + config loading
- Initialize Go module, install dependencies (cobra, viper/yaml, bubbletea, lipgloss)
- Implement config parsing (`config/config.go`) with YAML structs
- Wire up cobra CLI skeleton with all subcommands (stubs)
- Add `.gitignore`

### Phase 2: Git operations + commit detection
- `git/git.go`: Shell out to `git` for log, diff, rev-parse, commit, current branch
- `watcher/watcher.go`: Polling loop -- check current branch HEAD every 2s, detect when SHA changes
- `state/state.go`: Persist last-seen SHA to `.watcher/state.json`, load on startup

### Phase 3: Backend interface + Claude Code wrapper
- `backend/backend.go`: Define the `Backend` interface
- `backend/claudecode/claudecode.go`: Spawn `claude` CLI subprocess with:
  - `--print` flag for non-interactive mode
  - Prompt constructed from agent prompt + diff context
  - `--allowedTools` to restrict file writes
  - Parse output for reasoning and file changes
- `permissions/permissions.go`: Validate file changes against `can_edit` globs using `filepath.Match` / `doublestar`

### Phase 4: Orchestrator + throttle
- `orchestrator/orchestrator.go`: Wire commit detection -> agent matching -> backend dispatch -> permission check -> action
- `watcher/throttle.go`: Debounce logic (accumulate commits for configurable quiet period) and every-commit mode
- Parallel dispatch with `errgroup`, serialize agents with overlapping `can_edit` globs
- Direct commits for `can_commit: true` agents

### Phase 5: Daemon + IPC
- `daemon/daemon.go`: Fork to background, write PID to `.watcher/daemon.pid`, handle SIGTERM/SIGINT for clean shutdown
- `ipc/ipc.go`: Unix domain socket at `.watcher/watcher.sock`
  - Daemon is the server: accepts connections, pushes events (agent started, completed, proposal ready, report ready)
  - TUI is a client: connects, receives events, sends approvals/rejections
- `cli/start.go`: Daemonize and start the watcher loop
- `cli/stop.go`: Read PID file, send SIGTERM
- `cli/status.go`: Connect via IPC, query daemon state

### Phase 6: TUI
- `tui/tui.go`: Bubbletea app that connects to daemon via IPC
- `tui/views/dashboard.go`: Shows configured agents, their status, recent activity
- `tui/views/review.go`: Shows agent reasoning + diff for `can_commit: prompt` proposals, keybindings for approve (a), reject (r), skip (s)
- `tui/views/logs.go`: Scrollable, filterable log of all agent runs
- TUI launches automatically with `watcher start` in the foreground while daemon runs in background

### Phase 7: Init wizard + scan
- `cli/init.go`: Interactive prompts (using bubbletea or promptui) to generate `.watcher/config.yml`
  - Preset options: docs sync, changelog, security review, custom
  - Validate Claude Code is available (`claude --version`)
- `cli/scan.go`: Run all agents with `scan_prompt` against current repo state (no diff, full repo context)

## Verification

After each phase, verify with these checks:

- **Phase 1:** `go build ./...` succeeds, `watcher --help` shows all subcommands
- **Phase 2:** Run `watcher start` in a test repo, make a commit, see it detected in logs
- **Phase 3:** Manually invoke the Claude Code backend with a test prompt and diff, verify it returns structured results
- **Phase 4:** End-to-end: commit in a test repo -> agent triggered -> Claude Code runs -> result with file changes -> auto-commit (for `can_commit: true`)
- **Phase 5:** `watcher start` daemonizes, `watcher stop` kills it, `watcher status` reports state
- **Phase 6:** TUI shows proposals, approve/reject works, logs are viewable
- **Phase 7:** `watcher init` generates valid config, `watcher scan` produces useful output

## Dependencies

- `github.com/spf13/cobra` -- CLI framework
- `gopkg.in/yaml.v3` -- YAML config parsing
- `github.com/charmbracelet/bubbletea` -- TUI framework
- `github.com/charmbracelet/lipgloss` -- TUI styling
- `github.com/charmbracelet/bubbles` -- TUI components (viewport, textinput, list)
- `github.com/bmatcuk/doublestar/v4` -- Glob matching with `**` support
