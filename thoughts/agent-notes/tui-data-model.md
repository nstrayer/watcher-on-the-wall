# TUI Data Model

## Tree structure

The TUI's `Tree` (`internal/tui/tree.go`) organizes data as:
`Tree` -> `CommitGroup[]` -> `RunEntry[]`

Both `CommitGroup` and `RunEntry` now carry a `RepoPath` field.

## Key indexing

Indexes use composite keys that include `repoPath` to support multi-repo:

- `commitIdx`: keyed by `"repoPath:SHA"` (via `commitKey()`)
- `runIdx`: keyed by `"repoPath:SHA:agentName"` (via `runKey()`)

This means the same commit SHA in two different repos creates separate groups.

## Filtering

`filter.go` supports a `repo:` prefix for filtering by repository:
- `repo:<name>` matches against both `filepath.Base(repoPath)` and the full path.
- General text search also matches against `filepath.Base(repoPath)`.

## Status bar

Status bar shows `repos: N` count (via `tree.RepoCount()`) instead of the
previous branch display. `RepoCount()` counts distinct `RepoPath` values
across all commit groups.

## Commit header rendering

`treeview.go` renders commit headers as: `[repoName] [branch] shortSHA  timeAgo`.
The repo name is `filepath.Base(repoPath)`, shown only when non-empty.
