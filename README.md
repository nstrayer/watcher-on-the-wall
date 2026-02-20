# Watcher on the Wall

A CLI tool that runs LLM agents automatically on each git commit. It watches a repository for new commits, dispatches configured agents (docs-sync, changelog, security-review, or custom) against diffs, and either auto-commits results or surfaces proposals for user approval via a terminal UI.

## Prerequisites

- [Claude Code CLI](https://docs.anthropic.com/claude-code) installed and available on `$PATH`

## Install

### Download a binary

Grab the latest release from the [GitHub Releases](https://github.com/nstrayer/watcher-on-the-wall/releases) page:

```bash
# Example for macOS (Apple Silicon)
curl -Lo watcher.tar.gz https://github.com/nstrayer/watcher-on-the-wall/releases/latest/download/watcher_darwin_arm64.tar.gz
tar xzf watcher.tar.gz
sudo mv watcher /usr/local/bin/
```

### `go install`

```bash
go install github.com/nstrayer/watcher-on-the-wall/cmd/watcher@latest
```

### Build from source

Requires Go 1.24+.

```bash
git clone https://github.com/nstrayer/watcher-on-the-wall.git
cd watcher-on-the-wall
./install.sh
```

This builds the binary and installs it to `/usr/local/bin`. Set `INSTALL_DIR` to change the destination:

```bash
INSTALL_DIR=~/.local/bin ./install.sh
```

## Quick start

```bash
watcher init           # interactive setup wizard
watcher start          # start the background daemon
watcher dashboard      # open the terminal UI
```

## Usage on another repo

`watcher` works from any git repository. If the binary is on your `$PATH` (via the download, `go install`, or `sudo mv` steps above), just `cd` into any repo and run the commands directly. Otherwise, use the full path to the binary:

```bash
cd /path/to/your-project
/path/to/watcher init
/path/to/watcher start
/path/to/watcher dashboard
```

## Commands

| Command | Description |
|---------|-------------|
| `watcher init` | Interactive setup wizard. Creates `.watcher/config.yml` with preset or custom agents. |
| `watcher start` | Start the background daemon that watches for commits. Use `--foreground` to run in the foreground. |
| `watcher stop` | Gracefully stop the running daemon. |
| `watcher status` | Show daemon status and configured agents. |
| `watcher scan` | Run agents with a `scan_prompt` against the full repo (no commit needed). Use `--agent <name>` to run a single agent. |
| `watcher dashboard` | Open the interactive terminal UI (requires a running daemon). |

All commands accept `--config <path>` to use a config file other than the default `.watcher/config.yml`.

## Configuration

The `init` wizard writes `.watcher/config.yml`. Here is the full structure:

```yaml
agents:
  - name: docs-sync                # unique agent name
    prompt: |                      # prompt sent to the LLM on each commit diff
      Check if code changes affect any documented behavior.
      If docs are stale, update them to match the new code.
    scan_prompt: |                 # (optional) prompt used by `watcher scan` -- runs against the full repo
      Audit all documentation against the current codebase.
    backend: claude-code           # LLM backend (currently only claude-code)
    can_edit:                      # glob patterns for files the agent may modify
      - "docs/**"
      - "*.md"
    can_commit: prompt             # commit policy (see below)
    throttle:                      # how to handle rapid commits
      strategy: debounce           # debounce (default) or every-commit
      wait: 30s                    # debounce wait duration (default 30s)
```

### `can_commit` policies

| Value | Behavior |
|-------|----------|
| `true` | Agent commits changes automatically. |
| `prompt` | Changes appear as proposals in the TUI dashboard for user approval. |
| `false` | Agent reports findings only -- no file modifications. |

### Throttle strategies

| Strategy | Behavior |
|----------|----------|
| `debounce` | Waits for `wait` duration of inactivity before running. Collapses rapid commits into a single run. |
| `every-commit` | Runs on every commit regardless of frequency. |

## Preset agents

The `init` wizard offers three built-in presets:

- **docs-sync** -- Keeps documentation in sync with code changes. Edits `docs/**` and `*.md`. Uses `can_commit: prompt`.
- **changelog** -- Adds entries to `CHANGELOG.md` for features and bug fixes. Uses `can_commit: true`.
- **security-review** -- Reviews diffs for SQL injection, XSS, hardcoded secrets, etc. Read-only (`can_commit: false`).

## TUI dashboard

The dashboard (`watcher dashboard`) has three tabs, switchable with `Tab` or number keys `1`/`2`/`3`:

| Tab | Contents |
|-----|----------|
| **Dashboard** | Live agent status per commit -- shows running, completed, and failed agents. |
| **Review** | Pending proposals from `can_commit: prompt` agents. Approve or reject each proposal. |
| **Logs** | Scrollable event log of all agent activity. |

Key bindings:

| Key | Action |
|-----|--------|
| `Tab` | Cycle through tabs |
| `1` / `2` / `3` | Jump to Dashboard / Review / Logs |
| `q` / `Ctrl+C` | Quit |

## Architecture

The `start` command forks a background daemon that polls git for new commits (2s interval). CLI and TUI clients connect to the daemon over a Unix socket (`.watcher/watcher.sock`). When a new commit is detected, the orchestrator dispatches all configured agents in parallel. Each agent invokes the Claude Code CLI with the commit diff, and results route back through the orchestrator which applies the `can_commit` policy.

Key packages under `internal/`:

| Package | Role |
|---------|------|
| `cli` | Cobra command definitions |
| `daemon` | Process daemonization, PID file, signal handling |
| `watcher` | Git HEAD polling loop and throttling |
| `orchestrator` | Parallel agent dispatch and commit policy enforcement |
| `backend` | LLM backend interface (Claude Code CLI implementation) |
| `permissions` | Glob-based `can_edit` enforcement |
| `ipc` | Unix socket server/client with broadcast messaging |
| `tui` | BubbleTea terminal UI |
| `config` | YAML config parsing and validation |
| `store` | SQLite persistence for agent runs and proposals |
| `git` | Git operations (HEAD, diffs, staging, commits) |

Runtime state lives in `.watcher/` at the repo root (`config.yml`, `watcher.db`, `daemon.pid`, `watcher.sock`).
