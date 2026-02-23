# PRD: Centralized Multi-Repo Configuration

**Status:** Draft
**Created:** 2026-02-23

## Problem Statement

Watcher on the Wall currently operates on a one-daemon-per-repo model. Every command resolves context from the current working directory, and all runtime artifacts (config, database, PID, socket) live in `<repo>/.watcher/`. This creates compounding friction that actively limits adoption:

1. **Daemon sprawl**: Each watched repo requires its own daemon process to be started and stopped independently.
2. **Config duplication**: The same agent configurations (docs-sync, changelog, security-review) must be recreated in every repo.
3. **No unified view**: There is no way to see agent activity across repos -- you must `cd` into each repo and check status individually.
4. **`.gitignore` pollution**: Every repo needs `.watcher/` added to `.gitignore`, which is especially undesirable in public repositories.

The result: the tool is only used in 1-2 repos despite being designed for broad adoption across all active projects.

## Target Users

Individual developers who work across multiple repositories and want LLM agents (docs, changelog, security review) running automatically on every commit across all their projects. These users want the overhead of setup and management to be near zero -- the tool should feel like a system service, not a per-project dependency.

## Current Alternatives

- **Manual per-repo setup**: Run `watcher init` in each repo, add `.watcher/` to each `.gitignore`, start a daemon in each repo, manage each one independently. This works but the ceremony is high enough that adoption stalls at 1-2 repos.
- **Wrapper scripts**: A user could write shell scripts to iterate over repos and start/stop daemons, but this is fragile and still doesn't solve config duplication or unified visibility.

## Proposed Solution

Move all watcher state and configuration to a centralized directory (`~/.config/watcher/` or `~/.watcher/`) and run a single daemon that watches all registered repositories.

### Global Directory Structure

```
~/.config/watcher/
  config.yml        # Global/default agent configs
  registry.yml      # List of watched repositories
  watcher.db        # Single SQLite DB (with repo column on all tables)
  daemon.pid        # One PID file
  watcher.sock      # One IPC socket
```

### Registry

`registry.yml` tracks all registered repositories:

```yaml
repos:
  - path: /Users/me/dev/project-a
    enabled: true
  - path: /Users/me/dev/project-b
    enabled: true
  - path: /Users/me/dev/project-c
    enabled: false   # temporarily disabled
```

### Config Resolution (Global + Per-Repo Overrides)

1. **Global config** (`~/.config/watcher/config.yml`): Defines default agents applied to all repos.
2. **Per-repo override** (`<repo>/.watcher/config.yml`): Optional. Can add repo-specific agents, disable global agents, or override agent settings.

```yaml
# ~/.config/watcher/config.yml (global)
agents:
  - name: docs-sync
    prompt: "Update documentation to reflect changes..."
    can_commit: auto
  - name: security-review
    prompt: "Review for security vulnerabilities..."
    can_commit: report_only

# <repo>/.watcher/config.yml (per-repo override, optional)
agents:
  - name: docs-sync
    enabled: false          # disable the global docs-sync for this repo
  - name: api-changelog
    prompt: "This is an API library. Update CHANGELOG.md..."
    can_commit: propose
```

Merge strategy: per-repo agents with the same name override global agents. Per-repo agents with new names are added. Setting `enabled: false` disables a global agent for that repo.

### Key Behavioral Changes

#### `watcher init`
- When run inside a repo, adds the repo path to `~/.config/watcher/registry.yml`.
- If a global config does not exist yet, runs the agent setup wizard and writes to `~/.config/watcher/config.yml`.
- If a global config already exists, asks whether to use global defaults or create per-repo overrides.
- Creates nothing in the repo directory by default (no `.watcher/`, no `.gitignore` changes).
- If a running daemon is detected, notifies it to pick up the new repo via IPC (hot reload).

#### `watcher start`
- Starts a single daemon regardless of current working directory.
- Daemon reads the registry, starts a watcher goroutine per registered repo.
- All watchers share one IPC socket and one SQLite database.
- If an existing per-repo `.watcher/` setup is detected in any registered repo, offers to migrate it.

#### `watcher stop`
- Stops the single global daemon (no need to be in a specific repo directory).

#### `watcher status`
- Shows status across all registered repos.
- When run inside a registered repo, highlights that repo but still shows the full picture.

#### `watcher dashboard` (TUI)
- Shows all repos with agents and activity.
- Can filter/focus on a single repo.
- Proposals and reviews are tagged with their source repo.

#### `watcher scan`
- When run inside a repo, scans that repo.
- When run with `--all`, scans all registered repos.

### Data Model Changes

The SQLite database needs a repo identifier on every table:

```sql
-- branch_state: add repo_path
CREATE TABLE branch_state (
    repo_path TEXT NOT NULL,
    branch    TEXT NOT NULL,
    sha       TEXT NOT NULL,
    PRIMARY KEY (repo_path, branch)
);

-- agent_runs: add repo_path
CREATE TABLE agent_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    repo_path  TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    ...
);

-- proposals: add repo_path
CREATE TABLE proposals (
    id         TEXT PRIMARY KEY,
    repo_path  TEXT NOT NULL,
    ...
);
```

### IPC Message Changes

All IPC message payloads gain a `RepoPath` field so the TUI and other clients can attribute events to specific repos:

```go
type CommitDetectedPayload struct {
    RepoPath string `json:"repo_path"`
    Branch   string `json:"branch"`
    SHA      string `json:"sha"`
}
```

### Watcher Architecture

The daemon runs one `Watcher` goroutine per registered repo. Each watcher polls its repo independently. All watchers emit `CommitEvent` values (now tagged with repo path) onto a shared channel consumed by a multiplexing orchestrator.

```
                    +-- Watcher(repo-a) --+
                    |                      |
daemon --> registry +-- Watcher(repo-b) --+--> shared channel --> orchestrator
                    |                      |
                    +-- Watcher(repo-c) --+
```

### Migration Path

For existing users with per-repo `.watcher/` setups:
- `watcher init` detects existing `.watcher/config.yml` in the current repo and offers to migrate agents to global config.
- `watcher start` checks all registered repos for legacy `.watcher/` state and offers migration.
- After migration, the per-repo `.watcher/` directory can be deleted and removed from `.gitignore`.

### Config Directory Location

Use `$XDG_CONFIG_HOME/watcher/` (defaulting to `~/.config/watcher/`) for config and registry. Use `$XDG_STATE_HOME/watcher/` (defaulting to `~/.local/state/watcher/`) for runtime files (DB, PID, socket). This follows XDG Base Directory conventions and avoids cluttering `$HOME`.

Fallback for non-XDG systems: `~/.watcher/` as a single flat directory.

## Success Criteria

1. **Zero per-repo ceremony**: `watcher init` in a new repo takes one command, creates no files in the repo, and the repo is immediately watched by the running daemon.
2. **Single process**: One daemon handles 10+ repos without resource issues or user-visible complexity.
3. **Unified visibility**: `watcher status` and the TUI dashboard show activity across all repos in one view.
4. **No `.gitignore` needed**: Repos have no `.watcher/` directory by default, eliminating the gitignore problem entirely.

## Non-Goals

- **Remote/team config sync**: No mechanism for sharing configs across machines or with teammates (e.g., via git or a hosted service).
- **Web UI / dashboard**: No web-based interface for multi-repo visibility. TUI only.
- **Agent marketplace/sharing**: No registry for publishing or installing shared agent definitions.

## Open Questions

1. **Concurrency limits**: When watching 10+ repos, should there be a global limit on concurrent agent invocations to avoid overwhelming the machine? (e.g., max 3 Claude CLI processes at once across all repos)
2. **Hot reload granularity**: When a repo's local override config changes on disk, should the daemon detect and reload it automatically, or require a `watcher reload` command?
3. **Repo removal UX**: What happens when `watcher init --remove` is run (or equivalent)? Should the daemon immediately stop watching, or wait for the current agent runs to finish?
4. **Database size**: With many repos feeding into one SQLite DB, should there be a retention policy (e.g., prune agent runs older than 30 days)?
5. **Per-repo backend config**: Should repos be able to override the backend (e.g., use a different model or API key for certain repos)?
6. **Install script integration**: The existing `install.sh` should set up the global directory structure. Does it also register the current repo?
