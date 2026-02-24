# Database Schema

## Location

The SQLite database lives at `~/.config/watcher/watcher.db` (shared across repos).

## Schema versioning

`internal/store/schema.go` defines a `schemaVersion` constant and a `migrations` map.
The current version is **2**.

Migrations run automatically on `store.Open()`. Each version key maps to SQL that
migrates from version-1 to version.

## Version 2 migration (multi-repo support)

Added `repo_path TEXT NOT NULL DEFAULT ''` to all three tables:

- **`branch_state`**: composite primary key `(repo_path, branch)` -- recreated via
  temp table + rename because SQLite cannot alter primary keys in place.
- **`agent_runs`**: added column + index `idx_agent_runs_repo_path`.
- **`proposals`**: added column + index `idx_proposals_repo_path`.

Empty string `''` for `repo_path` indicates legacy data from before multi-repo.

## Key store APIs

All branch state methods now take `repoPath` as first arg:
- `GetBranchSHA(ctx, repoPath, branch)`
- `SetBranchSHA(ctx, repoPath, branch, sha)`
- `DeleteBranchSHA(ctx, repoPath, branch)`
- `MigrateLegacyBranchSHA(ctx, repoPath, branch, sha)` -- atomic tx

`ListAgentRuns(ctx, limit, repoPath)` -- if repoPath is non-empty, filters by repo;
if empty, returns all repos.

## RepoTracker adapter

`store.RepoTracker` wraps a `Store` to satisfy `watcher.BranchTracker` without
the watcher needing to know about `repo_path`. It binds the repo path at
construction time. This is the pattern used to scope a shared resource to a
specific repo without changing the consumer interface.
