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

## Repo cycling (Tab / Shift+Tab)

The TUI supports cycling through repos with Tab and Shift+Tab. State lives on
the top-level `Model`:

- `repos []string` -- sorted unique repo paths, refreshed from `tree.Repos()`
- `repoIndex int` -- `-1` means "All", `0..len(repos)-1` picks a specific repo
- `repoFilter string` -- `""` for All, otherwise the full repo path

`cycleRepo(delta)` uses modular arithmetic over `len(repos)+1` positions
(All + each repo) and wraps around in both directions.

`refreshAfterData()` clamps `repoIndex` back to -1 ("All") if the repos list
shrinks below the current index (e.g., a repo is unregistered while the TUI
is open).

## Filtering

Two independent filters apply to the flattened row list:

1. **Repo filter** (`repoFilter`) -- set by Tab/Shift+Tab cycling. Filters at
   the `CommitGroup` level; entire commit groups with a non-matching `RepoPath`
   are skipped.
2. **Text filter** (`filter.Text`) -- set by `/` search. Filters at the
   `RunEntry` level via `MatchesRun()`.

Both are passed to `Flatten(tree, filter, repoFilter)`.

`filter.go` also supports a `repo:` prefix for text filtering by repository:
- `repo:<name>` matches against both `filepath.Base(repoPath)` and the full path.
- General text search also matches against `filepath.Base(repoPath)`.

## Layout: tab bar + shortcut bar

The `StatusBar` struct renders two separate bars via two methods:

- **`TabBar()`** -- top of the TUI. Shows page tabs and contextual info
  (repo name, counts for running/pending/errors on the Runs page).
  Styled with `styleTabBar`.
- **`View()`** -- bottom of the TUI. Shows keyboard shortcut hints
  (e.g., `[Tab] repo  [/] filter  [Enter] detail  [q] quit`).
  Styled with `styleStatusBar`.

The main `Model.View()` composes the layout as:
`tabBar + "\n" + content + "\n" + shortcuts`

Content height is calculated as `height - 2` (one line for each bar),
minus an additional line when the text filter is active.

On the Runs page the tab bar includes `repo: <name> (N)` where `<name>` is
`filepath.Base(repoFilter)` (or "All") and `N` is the count of distinct repos.

`Tree.Repos()` returns a sorted slice of unique repo paths (extracted from
commit groups). `RepoCount()` delegates to `len(Repos())`.

## History ordering gotcha

`handleHistory` receives runs from the DB in newest-first order (`ORDER BY id DESC`).
Because runs are **prepended** into the tree, the code must iterate the slice in
reverse (oldest first) so that the newest runs end up at the top of the dashboard.
Iterating forward would invert the display order.

See `internal/tui/tui.go` -- `handleHistory()`.

## Commit header rendering

`treeview.go` renders commit headers as: `[repoName] [branch] shortSHA  timeAgo`.
The repo name is `filepath.Base(repoPath)`, shown only when non-empty.
