---
type: implementation-plan
title: "Centralized Multi-Repo Configuration"
created: 2026-02-23
status: draft
prd: thoughts/prds/centralized-multi-repo.md
---

# Centralized Multi-Repo Configuration -- Implementation Plan

## Overview

Replace the one-daemon-per-repo model with a centralized system where a single daemon watches all registered repositories. All configuration, state, and runtime files move to `~/.config/watcher/`. Running `watcher init` in a repo registers it globally and creates nothing locally. Per-repo `.watcher/config.yml` files are optional overrides.

## Current State Analysis

Every component resolves repo identity from `os.Getwd()`. That single path flows through the entire system: config loads from `<cwd>/.watcher/config.yml`, PID at `<cwd>/.watcher/daemon.pid`, socket at `<cwd>/.watcher/watcher.sock`, DB at `<cwd>/.watcher/watcher.db`. No component has "repo identity" as a first-class concept.

### Key Discoveries:
- Config struct has no repo identifier (`config/config.go:79-82`)
- `CommitEvent` has no repo field (`watcher/watcher.go:15-21`)
- `BranchTracker` keys on branch name only -- `main` would collide across repos (`store/store.go:67-89`)
- DB schema has no `repo_path` column on any table (`store/schema.go:13-50`)
- All IPC payloads lack repo identifier (`ipc/messages.go`)
- Daemon struct holds exactly one `repoRoot` (`daemon/daemon.go:16-20`)
- Every CLI command derives context from `os.Getwd()` (`cli/init.go:91`, `cli/start.go:41`, etc.)
- Store uses `modernc.org/sqlite` (pure Go) with WAL mode (`store/store.go:45`)

## Desired End State

1. `~/.config/watcher/` contains: `config.yml` (global agents), `registry.yml` (repo list), `watcher.db`, `daemon.pid`, `watcher.sock`
2. `watcher init` (inside any repo) adds the repo to `registry.yml`, creates nothing in-repo
3. `watcher start` (from anywhere) starts one daemon watching all registered repos
4. `watcher stop` / `watcher status` work from any directory
5. `watcher dashboard` TUI shows all repos with agent activity, filterable by repo
6. Per-repo `.watcher/config.yml` optionally overrides global agents
7. DB, IPC, and TUI all carry repo identity on every record and message

### Verification:
- `watcher init` in a repo: verify `~/.config/watcher/registry.yml` contains the repo path, no `.watcher/` dir created in repo
- `watcher start` from a non-repo directory: verify daemon starts, PID file at `~/.config/watcher/daemon.pid`
- `watcher status` from any directory: verify shows all registered repos and their agents
- Commit in repo A: verify daemon detects it, runs agents, attributes to repo A in DB and TUI
- Commit in repo B: verify same daemon handles it independently with correct config
- Per-repo override: add `.watcher/config.yml` in repo A, verify agents merged correctly

## What We're NOT Doing

- Remote/team config sync
- Web UI / dashboard (TUI only)
- Agent marketplace or shared agent definitions
- Global concurrency limits for agent invocations (defer to future)
- Database retention policy (defer to future)
- Per-repo backend configuration
- Install script changes
- Automatic config file watching / hot reload (IPC-based reload only)

## Implementation Approach

The strategy is bottom-up: build new foundational packages first, then update the data layer, then rewire the daemon/CLI, then update the UI. Each phase produces working (though possibly unused) code that the next phase integrates.

Key architectural decisions:
- **Per-repo orchestrator**: Each repo gets its own `Orchestrator` instance with its own merged config and throttle state. This keeps the orchestrator simple (no multi-repo awareness needed internally).
- **Repo-scoped BranchTracker wrapper**: Instead of changing the `BranchTracker` interface, create a thin wrapper that binds a `repo_path` and delegates to the store. The `Watcher` type stays unchanged.
- **Single shared DB**: All repos share one SQLite database, with `repo_path` as a discriminator column on every table.
- **IPC hot reload**: When `watcher init` registers a new repo and a daemon is running, it sends an IPC message to the daemon to pick up the new repo without restart.

---

## Phase 1: Foundation -- Global Paths and Registry

### Overview
Create two new packages that establish the global directory structure and repo registry. Pure additions with no changes to existing code.

### Changes Required:

#### 1. New package: `internal/paths/`
**File**: `internal/paths/paths.go`
**Purpose**: Resolve the global watcher directory, respecting `$XDG_CONFIG_HOME` with fallback.

```go
package paths

import (
    "os"
    "path/filepath"
)

const dirName = "watcher"

// GlobalDir returns the path to the global watcher directory.
// Uses $XDG_CONFIG_HOME/watcher/ if set, otherwise ~/.config/watcher/.
func GlobalDir() (string, error) {
    if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
        return filepath.Join(xdg, dirName), nil
    }
    home, err := os.UserHomeDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(home, ".config", dirName), nil
}

// ConfigPath returns the path to the global config file.
func ConfigPath() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(dir, "config.yml"), nil
}

// RegistryPath returns the path to the registry file.
func RegistryPath() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(dir, "registry.yml"), nil
}

// DBPath returns the path to the SQLite database.
func DBPath() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(dir, "watcher.db"), nil
}

// PIDPath returns the path to the daemon PID file.
func PIDPath() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(dir, "daemon.pid"), nil
}

// SocketPath returns the path to the IPC Unix socket.
func SocketPath() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return filepath.Join(dir, "watcher.sock"), nil
}

// EnsureDir creates the global directory if it does not exist.
func EnsureDir() (string, error) {
    dir, err := GlobalDir()
    if err != nil {
        return "", err
    }
    return dir, os.MkdirAll(dir, 0o755)
}
```

#### 2. New package: `internal/registry/`
**File**: `internal/registry/registry.go`
**Purpose**: Manage the YAML registry of watched repositories.

```go
package registry

import (
    "fmt"
    "os"
    "path/filepath"

    "gopkg.in/yaml.v3"

    "github.com/anthropics/watcher/internal/paths"
)

type RepoEntry struct {
    Path    string `yaml:"path"`
    Enabled bool   `yaml:"enabled"`
}

type Registry struct {
    Repos []RepoEntry `yaml:"repos"`
}

// Load reads the registry from disk. Returns an empty registry if the file
// does not exist.
func Load() (*Registry, error) {
    path, err := paths.RegistryPath()
    if err != nil {
        return nil, err
    }
    data, err := os.ReadFile(path)
    if os.IsNotExist(err) {
        return &Registry{}, nil
    }
    if err != nil {
        return nil, err
    }
    var reg Registry
    if err := yaml.Unmarshal(data, &reg); err != nil {
        return nil, fmt.Errorf("invalid registry: %w", err)
    }
    return &reg, nil
}

// Save writes the registry to disk.
func (r *Registry) Save() error {
    path, err := paths.RegistryPath()
    if err != nil {
        return err
    }
    if _, err := paths.EnsureDir(); err != nil {
        return err
    }
    data, err := yaml.Marshal(r)
    if err != nil {
        return err
    }
    return os.WriteFile(path, data, 0o644)
}

// Add registers a repo path. Returns false if already registered.
// The path is cleaned and made absolute before storing.
func (r *Registry) Add(repoPath string) (bool, error) {
    abs, err := filepath.Abs(repoPath)
    if err != nil {
        return false, err
    }
    for _, entry := range r.Repos {
        if entry.Path == abs {
            return false, nil
        }
    }
    r.Repos = append(r.Repos, RepoEntry{Path: abs, Enabled: true})
    return true, nil
}

// Remove unregisters a repo path. Returns false if not found.
func (r *Registry) Remove(repoPath string) bool {
    abs, _ := filepath.Abs(repoPath)
    for i, entry := range r.Repos {
        if entry.Path == abs {
            r.Repos = append(r.Repos[:i], r.Repos[i+1:]...)
            return true
        }
    }
    return false
}

// EnabledRepos returns only repos with Enabled: true.
func (r *Registry) EnabledRepos() []RepoEntry {
    var out []RepoEntry
    for _, e := range r.Repos {
        if e.Enabled {
            out = append(out, e)
        }
    }
    return out
}

// Contains checks if a repo path is registered.
func (r *Registry) Contains(repoPath string) bool {
    abs, _ := filepath.Abs(repoPath)
    for _, entry := range r.Repos {
        if entry.Path == abs {
            return true
        }
    }
    return false
}
```

### Success Criteria:

#### Automated Verification:
- [ ] Build succeeds: `go build ./...`
- [ ] New packages compile with no errors
- [ ] `paths.GlobalDir()` returns `~/.config/watcher/` when `$XDG_CONFIG_HOME` is unset
- [ ] `paths.GlobalDir()` respects `$XDG_CONFIG_HOME` when set
- [ ] Registry `Add` deduplicates by absolute path
- [ ] Registry `Load` returns empty registry when file missing
- [ ] Registry `Save` creates directory if needed

#### Manual Verification:
- [ ] Inspect `~/.config/watcher/` directory creation
- [ ] Verify registry YAML format is human-readable

**Implementation Note**: After completing this phase and all automated verification passes, pause here for manual confirmation before proceeding to Phase 2.

---

## Phase 2: Data Model Updates

### Overview
Add `repo_path` to the database schema, store methods, `CommitEvent`, and IPC payloads. Add config merge logic and `Enabled` field to Agent. These changes are backward-compatible -- existing code continues to work, new fields are simply unused until Phase 3 wires them in.

### Changes Required:

#### 1. Config: Add `Enabled` field and merge logic
**File**: `internal/config/config.go`

Add `Enabled` field to `Agent` struct (after line 76):
```go
type Agent struct {
    Name       string       `yaml:"name"`
    Prompt     string       `yaml:"prompt"`
    ScanPrompt string       `yaml:"scan_prompt"`
    Backend    string       `yaml:"backend"`
    CanEdit    []string     `yaml:"can_edit"`
    CanCommit  CommitPolicy `yaml:"can_commit"`
    Throttle   Throttle     `yaml:"throttle"`
    Enabled    *bool        `yaml:"enabled,omitempty"` // nil = true (default enabled)
}
```

Use `*bool` so we can distinguish "not set" (nil, meaning enabled) from "explicitly disabled" (`false`). Update `Validate()` to skip disabled agents.

Add new function `LoadGlobal()` and `MergeConfigs()`:

```go
// LoadGlobal loads the global config from ~/.config/watcher/config.yml.
func LoadGlobal() (*Config, error) {
    cfgPath, err := paths.ConfigPath()
    if err != nil {
        return nil, err
    }
    data, err := os.ReadFile(cfgPath)
    if os.IsNotExist(err) {
        return nil, fmt.Errorf("global config not found at %s; run 'watcher init' first", cfgPath)
    }
    if err != nil {
        return nil, err
    }
    var cfg Config
    if err := yaml.Unmarshal(data, &cfg); err != nil {
        return nil, fmt.Errorf("invalid global config: %w", err)
    }
    return &cfg, nil
}

// LoadRepoOverride loads a per-repo override config if it exists.
// Returns nil, nil if no override file exists.
func LoadRepoOverride(repoRoot string) (*Config, error) {
    cfgPath := filepath.Join(repoRoot, DefaultConfigPath)
    data, err := os.ReadFile(cfgPath)
    if os.IsNotExist(err) {
        return nil, nil
    }
    if err != nil {
        return nil, err
    }
    var cfg Config
    if err := yaml.Unmarshal(data, &cfg); err != nil {
        return nil, fmt.Errorf("invalid repo config at %s: %w", cfgPath, err)
    }
    return &cfg, nil
}

// MergeConfigs merges a global config with an optional per-repo override.
// Per-repo agents with the same name replace global agents.
// Per-repo agents with new names are added.
// Agents with Enabled explicitly set to false are removed.
func MergeConfigs(global *Config, override *Config) *Config {
    if override == nil {
        return global
    }

    // Build a map of global agents by name
    agentMap := make(map[string]Agent, len(global.Agents))
    var order []string
    for _, a := range global.Agents {
        agentMap[a.Name] = a
        order = append(order, a.Name)
    }

    // Apply overrides
    for _, a := range override.Agents {
        if a.Enabled != nil && !*a.Enabled {
            // Disable this agent
            delete(agentMap, a.Name)
            continue
        }
        if _, exists := agentMap[a.Name]; exists {
            // Override existing agent
            agentMap[a.Name] = a
        } else {
            // Add new agent
            agentMap[a.Name] = a
            order = append(order, a.Name)
        }
    }

    // Rebuild agent slice in stable order
    var agents []Agent
    for _, name := range order {
        if a, ok := agentMap[name]; ok {
            agents = append(agents, a)
        }
    }

    merged := &Config{
        Agents: agents,
        Bell:   global.Bell,
    }
    if override.Bell {
        merged.Bell = true
    }
    return merged
}

// LoadMerged loads the global config, optionally merges with a per-repo
// override, validates, and returns the result.
func LoadMerged(repoRoot string) (*Config, error) {
    global, err := LoadGlobal()
    if err != nil {
        return nil, err
    }
    override, err := LoadRepoOverride(repoRoot)
    if err != nil {
        return nil, err
    }
    merged := MergeConfigs(global, override)
    if err := merged.Validate(); err != nil {
        return nil, fmt.Errorf("merged config for %s: %w", repoRoot, err)
    }
    return merged, nil
}
```

#### 2. Database schema migration v2
**File**: `internal/store/schema.go`

Update `schemaVersion` from `1` to `2` and add migration 2:

```go
const schemaVersion = 2

var migrations = map[int]string{
    1: `CREATE TABLE IF NOT EXISTS branch_state ( ... );
        CREATE TABLE IF NOT EXISTS agent_runs ( ... );
        CREATE TABLE IF NOT EXISTS proposals ( ... );
        CREATE INDEX IF NOT EXISTS idx_agent_runs_agent_name ...;
        CREATE INDEX IF NOT EXISTS idx_agent_runs_status ...;
        CREATE INDEX IF NOT EXISTS idx_proposals_status ...;`,
    2: `ALTER TABLE branch_state ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
        -- Recreate primary key: drop old table, create new one, copy data
        CREATE TABLE branch_state_new (
            repo_path TEXT NOT NULL,
            branch    TEXT NOT NULL,
            sha       TEXT NOT NULL,
            PRIMARY KEY (repo_path, branch)
        );
        INSERT INTO branch_state_new (repo_path, branch, sha)
            SELECT repo_path, branch, sha FROM branch_state;
        DROP TABLE branch_state;
        ALTER TABLE branch_state_new RENAME TO branch_state;

        ALTER TABLE agent_runs ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
        CREATE INDEX IF NOT EXISTS idx_agent_runs_repo_path ON agent_runs(repo_path);

        ALTER TABLE proposals ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
        CREATE INDEX IF NOT EXISTS idx_proposals_repo_path ON proposals(repo_path);`,
}
```

The `DEFAULT ''` ensures the migration succeeds on existing data (empty string for legacy single-repo data).

#### 3. Update Store methods for repo_path
**File**: `internal/store/store.go`

Every method gains a `repoPath` parameter. Update `GetBranchSHA`, `SetBranchSHA`, `InsertAgentRun`, `UpdateAgentRun`, `ListAgentRuns`, `InsertProposal`, `UpdateProposalStatus`, `GetProposal`, `ListPendingProposals`.

Example for `GetBranchSHA` / `SetBranchSHA`:

```go
func (s *Store) GetBranchSHA(ctx context.Context, repoPath, branch string) (string, error) {
    var sha string
    err := s.db.QueryRowContext(ctx,
        `SELECT sha FROM branch_state WHERE repo_path = ? AND branch = ?`,
        repoPath, branch).Scan(&sha)
    if err == sql.ErrNoRows {
        return "", nil
    }
    return sha, err
}

func (s *Store) SetBranchSHA(ctx context.Context, repoPath, branch, sha string) error {
    _, err := s.db.ExecContext(ctx,
        `INSERT INTO branch_state (repo_path, branch, sha) VALUES (?, ?, ?)
         ON CONFLICT(repo_path, branch) DO UPDATE SET sha = excluded.sha`,
        repoPath, branch, sha)
    return err
}
```

Similarly update `InsertAgentRun` to include `repo_path` in the INSERT, `ListAgentRuns` to accept an optional `repoPath` filter (empty string = all repos), and all proposal methods to include `repo_path`.

Add a `RepoPath` field to the `AgentRun` and `Proposal` structs in `store.go`.

#### 4. Repo-scoped BranchTracker wrapper
**File**: `internal/store/tracker.go` (new file)

```go
package store

import "context"

// RepoTracker wraps a Store to provide a BranchTracker scoped to a
// specific repository path.
type RepoTracker struct {
    Store    *Store
    RepoPath string
}

func (t *RepoTracker) GetBranchSHA(ctx context.Context, branch string) (string, error) {
    return t.Store.GetBranchSHA(ctx, t.RepoPath, branch)
}

func (t *RepoTracker) SetBranchSHA(ctx context.Context, branch, sha string) error {
    return t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha)
}
```

This preserves the existing `BranchTracker` interface -- `Watcher` does not need to change.

#### 5. Add RepoPath to CommitEvent
**File**: `internal/watcher/watcher.go`

```go
type CommitEvent struct {
    RepoPath string   // identifies which repo produced this event
    Branch   string
    OldSHA   string
    NewSHA   string
    Diff     string
    Files    []string
}
```

Update `Watcher` to accept and stamp the repo path:

```go
type Watcher struct {
    repo     *git.Repo
    repoPath string // stored separately for stamping events
    tracker  BranchTracker
    interval time.Duration
}

func New(repo *git.Repo, tracker BranchTracker, interval time.Duration) *Watcher {
    if interval == 0 {
        interval = DefaultPollInterval
    }
    return &Watcher{
        repo:     repo,
        repoPath: repo.Path,
        tracker:  tracker,
        interval: interval,
    }
}
```

In `poll()`, stamp the event:
```go
event := CommitEvent{
    RepoPath: w.repoPath,
    Branch:   branch,
    OldSHA:   lastSHA,
    NewSHA:   head,
    Diff:     diff,
    Files:    files,
}
```

#### 6. Add RepoPath to IPC payloads
**File**: `internal/ipc/messages.go`

Add `RepoPath string` field to every payload struct and summary struct:

```go
type CommitDetectedPayload struct {
    RepoPath   string    `json:"repo_path"`
    Branch     string    `json:"branch"`
    CommitSHA  string    `json:"commit_sha"`
    DetectedAt time.Time `json:"detected_at"`
}

type AgentStartedPayload struct {
    RepoPath  string    `json:"repo_path"`
    AgentName string    `json:"agent_name"`
    CommitSHA string    `json:"commit_sha"`
    StartedAt time.Time `json:"started_at"`
}

type AgentCompletedPayload struct {
    RepoPath  string    `json:"repo_path"`
    AgentName string    `json:"agent_name"`
    CommitSHA string    `json:"commit_sha"`
    Reasoning string    `json:"reasoning"`
    Success   bool      `json:"success"`
    Error     string    `json:"error,omitempty"`
    EndedAt   time.Time `json:"ended_at"`
}

type ProposalReadyPayload struct {
    RepoPath  string    `json:"repo_path"`
    ID        string    `json:"id"`
    AgentName string    `json:"agent_name"`
    CommitSHA string    `json:"commit_sha"`
    Reasoning string    `json:"reasoning"`
    Diff      string    `json:"diff"`
    CreatedAt time.Time `json:"created_at"`
}

type ReportReadyPayload struct {
    RepoPath  string    `json:"repo_path"`
    AgentName string    `json:"agent_name"`
    CommitSHA string    `json:"commit_sha"`
    Reasoning string    `json:"reasoning"`
    CreatedAt time.Time `json:"created_at"`
}
```

Also add `RepoPath` to `AgentRunSummary`, `ProposalSummary`, and `StatusResponsePayload`. For `StatusResponsePayload`, replace the single-repo status with a per-repo breakdown:

```go
type RepoStatus struct {
    RepoPath   string `json:"repo_path"`
    AgentCount int    `json:"agent_count"`
    Branch     string `json:"branch"`
}

type StatusResponsePayload struct {
    Running  bool         `json:"running"`
    PID      int          `json:"pid"`
    Repos    []RepoStatus `json:"repos"`
}
```

#### 7. Add new IPC message type for registry reload
**File**: `internal/ipc/messages.go`

Add new message types:
```go
MsgRegistryReload  MessageType = "registry_reload"   // TUI/CLI -> Daemon
MsgRegistryUpdated MessageType = "registry_updated"   // Daemon -> TUI/CLI (confirmation)
```

`MsgRegistryReload` has no payload -- it just tells the daemon to re-read the registry. `MsgRegistryUpdated` confirms the reload with the new repo count.

Update `UnmarshalJSON` switch to handle the new types.

#### 8. Update Orchestrator ResultHandler for repo_path
**File**: `internal/orchestrator/orchestrator.go`

Update the `ResultHandler` interface to pass `repoPath`:

```go
type ResultHandler interface {
    HandleCommitDetected(repoPath, branch, commitSHA string)
    HandleAgentStart(repoPath string, agent config.Agent, commitSHA string) int64
    HandleAgentEnd(repoPath string, runID int64, agent config.Agent, commitSHA string, result *backend.Result, err error)
    HandleProposal(repoPath string, runID int64, agent config.Agent, result *backend.Result)
    HandleReport(repoPath string, agent config.Agent, result *backend.Result)
}
```

Update all call sites in `orchestrator.go` to pass `o.repo.Path` as `repoPath`. The orchestrator itself remains single-repo -- the multi-repo multiplexing happens at the daemon level by creating multiple orchestrators.

### Success Criteria:

#### Automated Verification:
- [ ] Build succeeds: `go build ./...`
- [ ] DB migration v2 applies cleanly on a fresh database
- [ ] DB migration v2 applies cleanly on an existing v1 database (with legacy data)
- [ ] `MergeConfigs` correctly: overrides agents by name, adds new agents, removes disabled agents
- [ ] `LoadMerged` loads global + per-repo override and validates
- [ ] `RepoTracker` satisfies the `BranchTracker` interface
- [ ] `CommitEvent.RepoPath` is populated by Watcher

#### Manual Verification:
- [ ] Inspect migrated DB: all tables have `repo_path` column with empty string default
- [ ] Verify config merge produces expected agent list for a test case

**Implementation Note**: After completing this phase and all automated verification passes, pause here for manual confirmation before proceeding to Phase 3.

---

## Phase 3: Multi-Repo Daemon Core

### Overview
Rewire the daemon to read the registry, create per-repo watcher/orchestrator pairs, move PID/socket to global paths, and update all CLI commands for global operation.

### Changes Required:

#### 1. Update Daemon to use global paths
**File**: `internal/daemon/daemon.go`

Replace per-repo path construction with global paths:

```go
// Remove DefaultPIDPath constant
// Remove repoRoot field from Daemon struct

type Daemon struct {
    pidPath string
    cleanup []func()
}

// New creates a Daemon using the global PID path.
func New() (*Daemon, error) {
    pidPath, err := paths.PIDPath()
    if err != nil {
        return nil, err
    }
    return &Daemon{pidPath: pidPath}, nil
}
```

Update `Daemonize()` -- it no longer needs to inherit the working directory since the daemon reads the registry instead:

```go
func Daemonize() (isParent bool, err error) {
    if os.Getenv("WATCHER_DAEMON") == "1" {
        return false, nil
    }
    exe, err := os.Executable()
    if err != nil {
        return false, err
    }
    env := append(os.Environ(), "WATCHER_DAEMON=1")
    attr := &os.ProcAttr{
        Env:   env,
        Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
    }
    proc, err := os.StartProcess(exe, os.Args, attr)
    if err != nil {
        return false, err
    }
    _ = proc.Release()
    return true, nil
}
```

#### 2. Update IPC Server/Client to use global socket
**File**: `internal/ipc/ipc.go`

Replace `NewServer(repoRoot string)` with `NewServer()`:

```go
func NewServer() (*Server, error) {
    sockPath, err := paths.SocketPath()
    if err != nil {
        return nil, err
    }
    dir := filepath.Dir(sockPath)
    if err := os.MkdirAll(dir, 0o755); err != nil {
        return nil, err
    }
    _ = os.Remove(sockPath) // remove stale socket
    ln, err := net.Listen("unix", sockPath)
    if err != nil {
        return nil, err
    }
    return &Server{
        listener: ln,
        path:     sockPath,
        clients:  make(map[net.Conn]struct{}),
        incoming: make(chan Message, 64),
    }, nil
}

func NewClient() (*Client, error) {
    sockPath, err := paths.SocketPath()
    if err != nil {
        return nil, err
    }
    conn, err := net.Dial("unix", sockPath)
    if err != nil {
        return nil, err
    }
    c := &Client{
        conn:     conn,
        incoming: make(chan Message, 64),
    }
    go c.readLoop()
    return c, nil
}
```

#### 3. Introduce repoRunner and daemon manager
**File**: `internal/cli/start.go`

This is the largest change. Introduce a `repoRunner` struct that encapsulates per-repo state, and a manager that coordinates all runners.

```go
type repoRunner struct {
    repoPath string
    config   *config.Config
    repo     *git.Repo
    watcher  *watcher.Watcher
    orch     *orchestrator.Orchestrator
    cancel   context.CancelFunc
}

// startRepoRunner creates and starts watching a single repo.
func startRepoRunner(
    repoPath string,
    db *store.Store,
    be backend.Backend,
    handler orchestrator.ResultHandler,
) (*repoRunner, error) {
    cfg, err := config.LoadMerged(repoPath)
    if err != nil {
        return nil, fmt.Errorf("config for %s: %w", repoPath, err)
    }

    repo := git.NewRepo(repoPath)
    tracker := &store.RepoTracker{Store: db, RepoPath: repoPath}
    w := watcher.New(repo, tracker, 0)

    orch := orchestrator.New(cfg, repo, be, handler)

    ctx, cancel := context.WithCancel(context.Background())
    events, err := w.Watch(ctx)
    if err != nil {
        cancel()
        return nil, err
    }

    go func() {
        for event := range events {
            orch.HandleEvent(ctx, event)
        }
    }()

    return &repoRunner{
        repoPath: repoPath,
        config:   cfg,
        repo:     repo,
        watcher:  w,
        orch:     orch,
        cancel:   cancel,
    }, nil
}
```

Rewrite `runStart()` to use the registry:

```go
func runStart(cmd *cobra.Command, args []string) error {
    // Daemonize if not foreground
    if !foreground {
        isParent, err := daemon.Daemonize()
        if err != nil {
            return err
        }
        if isParent {
            fmt.Println("Watcher daemon started.")
            return nil
        }
    }

    // Ensure global directory exists
    if _, err := paths.EnsureDir(); err != nil {
        return err
    }

    // Create daemon and write PID
    d, err := daemon.New()
    if err != nil {
        return err
    }
    if err := d.WritePID(); err != nil {
        return err
    }

    // Start IPC server
    ipcServer, err := ipc.NewServer()
    if err != nil {
        return err
    }
    ipcServer.Accept()
    d.OnCleanup(func() { ipcServer.Close() })

    // Open shared database
    dbPath, err := paths.DBPath()
    if err != nil {
        return err
    }
    db, err := store.Open(dbPath)
    if err != nil {
        return err
    }
    d.OnCleanup(func() { db.Close() })

    // Create backend
    be := claudecode.New()

    // Create shared result handler
    proposals := newProposalStore()
    pending, err := db.ListPendingProposals(context.Background())
    if err == nil {
        for _, p := range pending {
            proposals.Restore(p.ID, p.AgentName, p.RepoPath, p.Reasoning, p.Diff)
        }
    }
    handler := &ipcResultHandler{server: ipcServer, store: proposals, db: db}

    // Load registry and start per-repo runners
    reg, err := registry.Load()
    if err != nil {
        return fmt.Errorf("loading registry: %w", err)
    }

    runners := make(map[string]*repoRunner)
    var mu sync.Mutex

    for _, entry := range reg.EnabledRepos() {
        runner, err := startRepoRunner(entry.Path, db, be, handler)
        if err != nil {
            log.Printf("WARNING: failed to start watcher for %s: %v", entry.Path, err)
            continue
        }
        runners[entry.Path] = runner
        log.Printf("Watching %s (%d agents)", entry.Path, len(runner.config.Agents))
    }

    d.OnCleanup(func() {
        mu.Lock()
        defer mu.Unlock()
        for _, r := range runners {
            r.cancel()
            r.orch.Flush()
        }
    })

    // Handle IPC messages
    go func() {
        for msg := range ipcServer.Incoming() {
            mu.Lock()
            handleIPCMessage(msg, ipcServer, d, runners, proposals, db, be, handler, &mu)
            mu.Unlock()
        }
    }()

    if foreground {
        fmt.Println("Watcher running in foreground. Press Ctrl+C to stop.")
    }
    log.Printf("Watcher daemon started (PID %d), watching %d repos",
        os.Getpid(), len(runners))

    sig := d.WaitForSignal()
    log.Printf("Received %v, shutting down", sig)
    return nil
}
```

Update `handleIPCMessage` to:
- Handle `MsgStatusRequest` by iterating all runners for per-repo status
- Handle `MsgHistoryRequest` by querying the DB (which now has repo_path)
- Handle `MsgApproveProposal` by looking up the proposal's repo in the proposals store and committing to the correct repo
- Handle `MsgRejectProposal` similarly
- Handle `MsgRegistryReload` by re-reading the registry, starting runners for new repos, stopping runners for removed repos

The `MsgRegistryReload` handler:
```go
case ipc.MsgRegistryReload:
    newReg, err := registry.Load()
    if err != nil {
        log.Printf("ERROR: failed to reload registry: %v", err)
        return
    }
    enabledPaths := make(map[string]bool)
    for _, entry := range newReg.EnabledRepos() {
        enabledPaths[entry.Path] = true
        if _, exists := runners[entry.Path]; !exists {
            // New repo -- start a runner
            runner, err := startRepoRunner(entry.Path, db, be, handler)
            if err != nil {
                log.Printf("WARNING: failed to start watcher for %s: %v", entry.Path, err)
                continue
            }
            runners[entry.Path] = runner
            log.Printf("Now watching %s", entry.Path)
        }
    }
    // Stop runners for removed/disabled repos
    for path, runner := range runners {
        if !enabledPaths[path] {
            runner.cancel()
            runner.orch.Flush()
            delete(runners, path)
            log.Printf("Stopped watching %s", path)
        }
    }
```

Update `proposalStore` to also track `RepoPath` per proposal:
```go
type pendingProposal struct {
    Agent    config.Agent
    Result   *backend.Result
    RepoPath string
}
```

Update `ipcResultHandler` methods to pass `repoPath` through to IPC broadcasts and DB operations.

#### 4. Update stop command
**File**: `internal/cli/stop.go`

```go
func runStop(cmd *cobra.Command, args []string) error {
    d, err := daemon.New()
    if err != nil {
        return err
    }
    running, pid := d.IsRunning()
    if !running {
        fmt.Println("No watcher daemon is running.")
        return nil
    }
    if err := d.Stop(); err != nil {
        return fmt.Errorf("stopping daemon: %w", err)
    }
    fmt.Printf("Stopped watcher daemon (PID %d)\n", pid)
    return nil
}
```

#### 5. Update status command
**File**: `internal/cli/status.go`

Status should now connect to the daemon via IPC for live data, falling back to PID-only check if daemon is not reachable:

```go
func runStatus(cmd *cobra.Command, args []string) error {
    d, err := daemon.New()
    if err != nil {
        return err
    }
    running, pid := d.IsRunning()
    if !running {
        fmt.Println("Status: not running")
        return nil
    }
    fmt.Printf("Status: running (PID %d)\n", pid)

    // Load registry to show watched repos
    reg, err := registry.Load()
    if err != nil {
        fmt.Printf("  Registry: error (%v)\n", err)
        return nil
    }

    enabled := reg.EnabledRepos()
    fmt.Printf("  Repos: %d registered\n", len(enabled))
    for _, entry := range enabled {
        cfg, err := config.LoadMerged(entry.Path)
        if err != nil {
            fmt.Printf("    - %-40s (config error: %v)\n", entry.Path, err)
            continue
        }
        fmt.Printf("    - %-40s (%d agents)\n", entry.Path, len(cfg.Agents))
    }
    return nil
}
```

#### 6. Update dashboard command
**File**: `internal/cli/dashboard.go`

Remove the `repoRoot` dependency and connect globally:

```go
func runDashboard(cmd *cobra.Command, args []string) error {
    d, err := daemon.New()
    if err != nil {
        return err
    }
    running, _ := d.IsRunning()
    if !running {
        return fmt.Errorf("watcher daemon is not running; start it with 'watcher start'")
    }

    bellOn := false
    global, err := config.LoadGlobal()
    if err == nil {
        bellOn = global.Bell
    }

    client, err := ipc.NewClient()
    if err != nil {
        return fmt.Errorf("connecting to daemon: %w", err)
    }
    defer client.Close()

    return tui.Run(client, bellOn)
}
```

#### 7. Update scan command
**File**: `internal/cli/scan.go`

Add `--all` flag to scan all registered repos. When run inside a repo, scan that repo. When run with `--all`, iterate the registry:

```go
var (
    scanAgent string
    scanAll   bool
)

func init() {
    scanCmd.Flags().StringVar(&scanAgent, "agent", "", "run only this agent")
    scanCmd.Flags().BoolVar(&scanAll, "all", false, "scan all registered repos")
    rootCmd.AddCommand(scanCmd)
}

func runScan(cmd *cobra.Command, args []string) error {
    be := claudecode.New()

    if scanAll {
        reg, err := registry.Load()
        if err != nil {
            return err
        }
        for _, entry := range reg.EnabledRepos() {
            fmt.Printf("\n=== %s ===\n", entry.Path)
            if err := scanRepo(entry.Path, be); err != nil {
                fmt.Printf("  Error: %v\n", err)
            }
        }
        return nil
    }

    // Single-repo mode: use current directory
    repoRoot, err := os.Getwd()
    if err != nil {
        return err
    }
    return scanRepo(repoRoot, be)
}

func scanRepo(repoRoot string, be backend.Backend) error {
    cfg, err := config.LoadMerged(repoRoot)
    if err != nil {
        // Fall back to legacy per-repo config
        cfg, err = config.Load(repoRoot, "")
        if err != nil {
            return err
        }
    }
    // ... rest of scan logic using cfg ...
}
```

### Success Criteria:

#### Automated Verification:
- [ ] Build succeeds: `go build ./...`
- [ ] `watcher start` creates PID at `~/.config/watcher/daemon.pid`
- [ ] `watcher start` creates socket at `~/.config/watcher/watcher.sock`
- [ ] `watcher start` creates DB at `~/.config/watcher/watcher.db`
- [ ] `watcher stop` from any directory stops the daemon
- [ ] `watcher status` from any directory shows all registered repos
- [ ] Registry reload via IPC starts/stops repo runners

#### Manual Verification:
- [ ] Register two repos via registry, start daemon, make commits in both -- verify both are detected
- [ ] Add a per-repo override to one repo -- verify agent list differs between repos
- [ ] Send `MsgRegistryReload` -- verify new repos picked up without daemon restart
- [ ] `watcher scan` in a repo uses merged config
- [ ] `watcher scan --all` scans all registered repos

**Implementation Note**: After completing this phase and all automated verification passes, pause here for manual confirmation before proceeding to Phase 4.

---

## Phase 4: Init Command Rewrite

### Overview
Rewrite the init command to register repos in the global registry, create global config on first run, and offer per-repo override support. Add hot-reload notification to the running daemon.

### Changes Required:

#### 1. Rewrite runInit
**File**: `internal/cli/init.go`

The new init flow:

```go
func runInit(cmd *cobra.Command, args []string) error {
    repoRoot, err := os.Getwd()
    if err != nil {
        return err
    }

    // Verify this is a git repo
    repo := git.NewRepo(repoRoot)
    if _, err := repo.Head(); err != nil {
        return fmt.Errorf("not a git repository (or no commits yet): %s", repoRoot)
    }

    // Load or create global config
    globalCfgPath, err := paths.ConfigPath()
    if err != nil {
        return err
    }

    needsGlobalConfig := false
    if _, err := os.Stat(globalCfgPath); os.IsNotExist(err) {
        needsGlobalConfig = true
    }

    if needsGlobalConfig {
        fmt.Println("First-time setup: configuring global agent defaults.")
        fmt.Println()
        if err := runGlobalConfigWizard(globalCfgPath); err != nil {
            return err
        }
    }

    // Register repo in global registry
    reg, err := registry.Load()
    if err != nil {
        return err
    }

    added, err := reg.Add(repoRoot)
    if err != nil {
        return err
    }
    if added {
        if err := reg.Save(); err != nil {
            return err
        }
        fmt.Printf("Registered %s\n", repoRoot)
    } else {
        fmt.Printf("Already registered: %s\n", repoRoot)
    }

    // Offer per-repo override (only if global config already existed)
    if !needsGlobalConfig {
        if err := offerRepoOverride(repoRoot); err != nil {
            return err
        }
    }

    // Detect and offer migration of legacy .watcher/ setup
    if err := offerLegacyMigration(repoRoot); err != nil {
        fmt.Printf("Warning: migration check: %v\n", err)
    }

    // Notify running daemon to reload registry
    notifyDaemonReload()

    fmt.Println()
    fmt.Println("Run 'watcher start' to begin watching, or 'watcher scan' for a one-time analysis.")
    return nil
}
```

#### 2. Global config wizard (extracted from existing init wizard)
**File**: `internal/cli/init.go`

```go
func runGlobalConfigWizard(cfgPath string) error {
    // Check Claude CLI availability (informational)
    fmt.Print("Checking for Claude Code CLI... ")
    if err := checkClaude(); err != nil {
        fmt.Printf("not found (%v)\n", err)
        fmt.Println("  Install: https://docs.anthropic.com/en/docs/claude-code")
    } else {
        fmt.Println("found.")
    }
    fmt.Println()

    // Reuse existing preset selection form (presets, presetOrder, presetLabels)
    var selectedPresets []string
    var addCustom bool
    // ... same huh form as current init.go lines 127-151 ...

    agents := buildAgentList(selectedPresets, addCustom)
    if len(agents) == 0 {
        return fmt.Errorf("no agents selected")
    }

    agents = deduplicateAgents(agents)
    applyDefaultThrottle(agents)

    cfg := config.Config{Agents: agents}
    if err := cfg.Validate(); err != nil {
        return err
    }

    return writeConfig(cfgPath, &cfg)
}
```

#### 3. Per-repo override offer
**File**: `internal/cli/init.go`

```go
func offerRepoOverride(repoRoot string) error {
    var createOverride bool
    form := huh.NewForm(huh.NewGroup(
        huh.NewConfirm().
            Title("Create per-repo agent overrides for this repository?").
            Description("Global defaults will be used if you skip this.").
            Value(&createOverride),
    ))
    if err := form.Run(); err != nil {
        return err
    }
    if !createOverride {
        return nil
    }

    // Show current global agents
    global, err := config.LoadGlobal()
    if err != nil {
        return err
    }
    fmt.Println("\nCurrent global agents:")
    for _, a := range global.Agents {
        fmt.Printf("  - %s (can_commit=%s)\n", a.Name, a.CanCommit)
    }
    fmt.Println()

    // Let user disable global agents and/or add custom ones
    // ... similar huh forms for selecting which globals to disable
    // ... and adding repo-specific agents ...

    overridePath := filepath.Join(repoRoot, config.DefaultConfigPath)
    dir := filepath.Dir(overridePath)
    if err := os.MkdirAll(dir, 0o755); err != nil {
        return err
    }
    // Write the override config
    // ... marshal and write ...

    fmt.Printf("Per-repo override written to %s\n", overridePath)
    fmt.Println("You may want to add .watcher/ to .gitignore for this repo.")
    return nil
}
```

#### 4. Legacy migration detection
**File**: `internal/cli/init.go`

```go
func offerLegacyMigration(repoRoot string) error {
    legacyCfgPath := filepath.Join(repoRoot, config.DefaultConfigPath)
    if _, err := os.Stat(legacyCfgPath); os.IsNotExist(err) {
        return nil // no legacy config
    }

    var migrate bool
    form := huh.NewForm(huh.NewGroup(
        huh.NewConfirm().
            Title("Found existing .watcher/config.yml in this repo. Migrate to global config?").
            Description("Your agents will be merged into the global config. The local config can then be removed.").
            Value(&migrate),
    ))
    if err := form.Run(); err != nil {
        return err
    }
    if !migrate {
        return nil
    }

    // Load legacy config
    legacy, err := config.Load(repoRoot, "")
    if err != nil {
        return fmt.Errorf("reading legacy config: %w", err)
    }

    // Load global config
    global, err := config.LoadGlobal()
    if err != nil {
        return err
    }

    // Merge: add any agents from legacy not already in global
    existingNames := make(map[string]bool)
    for _, a := range global.Agents {
        existingNames[a.Name] = true
    }
    added := 0
    for _, a := range legacy.Agents {
        if !existingNames[a.Name] {
            global.Agents = append(global.Agents, a)
            added++
        }
    }

    if added > 0 {
        globalCfgPath, _ := paths.ConfigPath()
        if err := writeConfig(globalCfgPath, global); err != nil {
            return err
        }
        fmt.Printf("Migrated %d agent(s) to global config.\n", added)
    } else {
        fmt.Println("All legacy agents already exist in global config.")
    }

    fmt.Printf("You can now safely delete %s\n", filepath.Join(repoRoot, ".watcher"))
    return nil
}
```

#### 5. Daemon reload notification
**File**: `internal/cli/init.go`

```go
func notifyDaemonReload() {
    client, err := ipc.NewClient()
    if err != nil {
        // Daemon not running -- that's fine, it will read registry on next start
        return
    }
    defer client.Close()

    _ = client.Send(ipc.Message{Type: ipc.MsgRegistryReload})
    fmt.Println("Notified running daemon to pick up changes.")
}
```

### Success Criteria:

#### Automated Verification:
- [ ] Build succeeds: `go build ./...`
- [ ] `watcher init` in a new repo: creates `~/.config/watcher/registry.yml` with repo entry
- [ ] `watcher init` in a new repo: no `.watcher/` directory created in repo
- [ ] `watcher init` first run: creates `~/.config/watcher/config.yml` via wizard
- [ ] `watcher init` second repo: skips wizard, registers repo
- [ ] `watcher init` in already-registered repo: prints "already registered"

#### Manual Verification:
- [ ] First-time init wizard: select agents, verify global config written
- [ ] Init with running daemon: verify daemon picks up new repo without restart
- [ ] Legacy migration: existing `.watcher/config.yml` agents offered for migration
- [ ] Per-repo override: verify `.watcher/config.yml` in repo correctly overrides global agents

**Implementation Note**: After completing this phase and all automated verification passes, pause here for manual confirmation before proceeding to Phase 5.

---

## Phase 5: TUI Multi-Repo Support

### Overview
Update the TUI to display repo identity on all events, support repo grouping/filtering, and show multi-repo status.

### Changes Required:

#### 1. Add RepoPath to RunEntry and CommitGroup
**File**: `internal/tui/tree.go`

```go
type RunEntry struct {
    RepoPath   string    // new field
    AgentName  string
    CommitSHA  string
    Status     RunStatus
    Reasoning  string
    Error      string
    Diff       string
    ProposalID string
    StartedAt  time.Time
    EndedAt    time.Time
}

type CommitGroup struct {
    RepoPath   string    // new field
    CommitSHA  string
    Branch     string
    DetectedAt time.Time
    Runs       []*RunEntry
}
```

Update `runKey()` to include repo path:
```go
func runKey(repoPath, sha, agent string) string {
    return repoPath + ":" + sha + ":" + agent
}
```

Update `AddCommit`, `EnsureCommit`, `AddOrUpdateRun`, `SetProposal` to accept and store `repoPath`.

The `commitIdx` key should also include repo path to avoid SHA collisions across repos:
```go
commitIdx map[string]*CommitGroup // "repoPath:SHA" -> group
```

#### 2. Update IPC message handling in TUI
**File**: `internal/tui/tui.go`

Update `handleIPC()` to extract `RepoPath` from each payload and pass it through:

```go
case ipc.MsgCommitDetected:
    p := msg.Payload.(*ipc.CommitDetectedPayload)
    m.tree.AddCommit(p.RepoPath, p.CommitSHA, p.Branch, p.DetectedAt)

case ipc.MsgAgentStarted:
    p := msg.Payload.(*ipc.AgentStartedPayload)
    m.tree.EnsureCommit(p.RepoPath, p.CommitSHA)
    m.tree.AddOrUpdateRun(p.RepoPath, p.CommitSHA, p.AgentName, StatusRunning, ...)

// ... similar for other message types
```

#### 3. Update tree view rendering with repo labels
**File**: `internal/tui/treeview.go`

Update `renderCommitHeader()` to include the repo name (last path component):

```go
func renderCommitHeader(c *CommitGroup, width int) string {
    repoName := filepath.Base(c.RepoPath)
    shortSHA := c.CommitSHA
    if len(shortSHA) > 8 {
        shortSHA = shortSHA[:8]
    }
    age := shortDuration(time.Since(c.DetectedAt))
    label := fmt.Sprintf(" %s  %s %s  %s ", repoName, c.Branch, shortSHA, age)
    // ... render with separator dashes ...
}
```

#### 4. Add repo filter support
**File**: `internal/tui/filter.go`

Extend `MatchesRun()` to support `repo:` prefix:

```go
func (f FilterState) MatchesRun(run *RunEntry) bool {
    if f.Text == "" {
        return true
    }
    text := strings.ToLower(f.Text)

    // Special prefix filters
    if strings.HasPrefix(text, "status:") {
        suffix := strings.TrimPrefix(text, "status:")
        return strings.EqualFold(run.Status.String(), suffix)
    }
    if strings.HasPrefix(text, "repo:") {
        suffix := strings.TrimPrefix(text, "repo:")
        repoName := strings.ToLower(filepath.Base(run.RepoPath))
        return strings.Contains(repoName, suffix)
    }

    // General substring match: agent name, commit SHA, or repo name
    lower := strings.ToLower
    return strings.Contains(lower(run.AgentName), text) ||
        strings.Contains(lower(run.CommitSHA), text) ||
        strings.Contains(lower(filepath.Base(run.RepoPath)), text)
}
```

#### 5. Update status bar with repo count
**File**: `internal/tui/statusbar.go`

```go
type StatusBar struct {
    repoCount int    // new field
    running   int
    pending   int
    errored   int
    branch    string
    width     int
}

func (sb *StatusBar) Update(tree *Tree) {
    sb.running, sb.pending, sb.errored = tree.Counts()
    // Count unique repos
    repos := make(map[string]bool)
    for _, c := range tree.Commits {
        repos[c.RepoPath] = true
    }
    sb.repoCount = len(repos)
}

func (sb StatusBar) View() string {
    left := fmt.Sprintf(" repos: %d | running: %d | pending: %d | errors: %d",
        sb.repoCount, sb.running, sb.pending, sb.errored)
    right := " [/] filter  [Enter] detail  [q] quit "
    // ... render full-width bar ...
}
```

#### 6. Update detail overlay with repo info
**File**: `internal/tui/detail.go`

Update `setContent()` to show the repo path in the header:

```go
func (d *DetailOverlay) setContent() {
    // ... existing code ...
    var b strings.Builder
    b.WriteString(styleDetailHeader.Render("Repo:"))
    b.WriteString("  " + d.run.RepoPath + "\n")
    b.WriteString(styleDetailHeader.Render("Agent:"))
    b.WriteString("  " + d.run.AgentName + "\n")
    // ... rest of header ...
}
```

### Success Criteria:

#### Automated Verification:
- [ ] Build succeeds: `go build ./...`
- [ ] `runKey` includes repo path to prevent cross-repo collisions
- [ ] `commitIdx` keys include repo path
- [ ] Filter with `repo:` prefix matches by repo name
- [ ] `MatchesRun` also matches repo name in general search

#### Manual Verification:
- [ ] TUI shows repo name in commit headers (e.g., `-- my-project  main abc12345  3m ago --`)
- [ ] Commits from different repos appear as separate groups
- [ ] `/repo:project-a` filter narrows to one repo's events
- [ ] Detail overlay shows full repo path
- [ ] Status bar shows repo count
- [ ] Proposals are correctly attributed to their source repo

**Implementation Note**: After completing this phase and all automated verification passes, the feature is complete. Run full end-to-end testing across multiple repos.

---

## Testing Strategy

### Unit Tests:
- `paths.GlobalDir()` with and without `$XDG_CONFIG_HOME`
- `registry.Add/Remove/Contains/EnabledRepos` operations
- `config.MergeConfigs` with various override scenarios (add, disable, replace)
- `store.GetBranchSHA/SetBranchSHA` with `repo_path` discrimination
- DB migration v2 on both fresh and existing databases
- `filter.MatchesRun` with `repo:` prefix

### Integration Tests:
- Full init-start-commit-detect cycle across two repos
- Config merge: global agent + per-repo override + disabled agent
- Registry reload: add repo while daemon running, verify events start flowing

### Manual Testing Steps:
1. Fresh install: `watcher init` in repo A -- verify global config created, repo registered
2. `watcher init` in repo B -- verify repo added to existing registry, no wizard
3. `watcher start` -- verify one daemon, watching both repos
4. Commit in repo A -- verify agent runs, attributed to repo A in TUI
5. Commit in repo B -- verify agent runs, attributed to repo B in TUI
6. Add `.watcher/config.yml` to repo B with `enabled: false` on one agent -- verify agent skipped
7. `watcher status` from `$HOME` -- verify shows both repos
8. `watcher stop` from `$HOME` -- verify daemon stops
9. `watcher scan` in repo A -- verify scans repo A only
10. `watcher scan --all` -- verify scans both repos

## Performance Considerations

- **SQLite contention**: Multiple repo watchers writing to one DB concurrently. WAL mode (already enabled) handles this well. The busy timeout of 5000ms should be sufficient for typical workloads.
- **Poll interval**: Each repo runs its own 2s ticker. With 10 repos that is 5 git commands/second (HEAD + branch per poll). This is negligible overhead.
- **Memory**: Each `repoRunner` holds an orchestrator with per-agent throttles. With 4 agents and 10 repos, that is 40 throttle instances -- minimal memory footprint.

## Migration Notes

- Existing users with `.watcher/` directories in repos will be prompted to migrate during `watcher init`
- The v2 schema migration adds `repo_path` columns with `DEFAULT ''`, so existing data is preserved
- Legacy single-repo mode is effectively deprecated but the old config loading path (`config.Load(repoRoot, "")`) is retained as a fallback in `scanRepo()`
- Users should delete `.watcher/` directories from repos after migration and remove `.watcher/` from `.gitignore`

## References

- PRD: `thoughts/prds/centralized-multi-repo.md`
- Current config loading: `internal/config/config.go:86-106`
- Current daemon assembly: `internal/cli/start.go:40-142`
- Current store schema: `internal/store/schema.go:13-50`
- Current IPC payloads: `internal/ipc/messages.go:115-198`
- Current watcher loop: `internal/watcher/watcher.go:50-126`
- Orchestrator dispatch: `internal/orchestrator/orchestrator.go:121-163`
- TUI tree model: `internal/tui/tree.go:97-231`
