# Multi-Repo Architecture

## Overview

As of the centralized multi-repo feature (commits 2f73ea6..4984321), the watcher
moved from a per-repo `.watcher/` model to a centralized global model. A single
daemon watches all registered repositories simultaneously.

## Global directory layout

All runtime state now lives in `~/.config/watcher/` (or `$XDG_CONFIG_HOME/watcher/`):

| File             | Purpose                                  |
|------------------|------------------------------------------|
| `config.yml`     | Global agent definitions (shared across repos) |
| `registry.yml`   | List of registered repo paths + enabled state  |
| `watcher.db`     | SQLite database (shared across all repos)      |
| `daemon.pid`     | Single daemon PID file                         |
| `watcher.sock`   | Single IPC Unix socket                         |

The `paths` package (`internal/paths/paths.go`) owns all path resolution.

## Per-repo overrides

Repos may still have `.watcher/config.yml` as a per-repo override. The merge
logic lives in `config.MergeConfigs()`:

- Per-repo agents with the same name **replace** global agents.
- Per-repo agents with new names are **added**.
- Agents with `enabled: false` are **removed** from the merged result.
- The `Agent.Enabled` field is `*bool` (nil = enabled by default).

### Init wizard per-repo override flow

`offerRepoOverride()` in `internal/cli/init.go` uses an **opt-in** model:
global agents are shown in a `MultiSelect` with none pre-selected. Only agents
the user selects are enabled; all unselected agents get `enabled: false`
entries in the override file. A follow-up confirm offers to add a custom
repo-specific agent. The override file is always written (even if empty) so
the repo is marked as configured.

Loading order: `config.LoadGlobal()` -> `config.LoadRepoOverride(repoPath)` ->
`config.MergeConfigs(global, override)` -> `Validate()`. The convenience wrapper
`config.LoadMerged(repoPath)` does all of these steps.

## Registry

`internal/registry/registry.go` manages the YAML registry of repos.

- `registry.Load()` / `registry.Save()` -- atomic save via temp file + rename.
- `RepoEntry` has `Path` (absolute) and `Enabled` (bool).
- `Contains()`, `Add()`, `Remove()` all return `(bool, error)` -- they resolve
  paths to absolute before comparing.

## Daemon startup flow

1. `paths.EnsureDir()` creates `~/.config/watcher/` with 0o700.
2. `daemon.New()` resolves PID path from `paths.PIDPath()` (no repo root arg).
3. `ipc.NewServer()` / `ipc.NewClient()` resolve socket from `paths.SocketPath()`.
4. Opens shared SQLite DB at `paths.DBPath()`.
5. Loads `registry.Load()` and starts a `repoRunner` per enabled repo.
6. Each `repoRunner` holds its own `git.Repo`, `watcher.Watcher`, `orchestrator.Orchestrator`,
   and `context.CancelFunc`.
7. Runners are stored in `map[string]*repoRunner` keyed by repo path, protected by `sync.Mutex`.

## Hot-reloading repos

When `init` registers a new repo, it sends `MsgRegistryReload` over IPC.
The daemon's `handleIPCMessage` re-reads the registry, starts runners for new repos,
and stops runners for removed/disabled repos. It then broadcasts `MsgRegistryUpdated`.

## Install script daemon restart

`install.sh` auto-restarts the daemon after installing a new binary. It checks
`$XDG_CONFIG_HOME/watcher/daemon.pid` (or `~/.config/watcher/daemon.pid`) and
uses `kill -0` to verify the process is alive, then runs `watcher stop` /
`watcher start`. This means running `install.sh` on a live system is safe --
the daemon will pick up the new binary without manual intervention.

## Legacy migration

- The `init` command detects `.watcher/config.yml` with full agent configs (has prompts)
  and offers to merge agents into the global config.
- `store.RepoTracker` wraps a `Store` scoped to a specific repo path. On `GetBranchSHA`,
  it falls back to legacy rows with `repo_path=''` and atomically migrates them
  via `MigrateLegacyBranchSHA` (single transaction: insert scoped row + delete legacy row).
