package store

import "context"

// RepoTracker wraps a Store to provide a BranchTracker scoped to a specific
// repository path. This allows the watcher.Watcher to use the shared DB
// without knowing about repo_path -- the tracker binds it at construction.
type RepoTracker struct {
	Store    *Store
	RepoPath string
}

// GetBranchSHA returns the last-seen SHA for a branch in this repo.
// Falls back to legacy rows with repo_path='' for v1->v2 migration
// compatibility, and rewrites them to the correct repo path.
func (t *RepoTracker) GetBranchSHA(ctx context.Context, branch string) (string, error) {
	sha, err := t.Store.GetBranchSHA(ctx, t.RepoPath, branch)
	if err != nil {
		return "", err
	}
	if sha != "" {
		return sha, nil
	}

	// Fall back to legacy row with empty repo_path (pre-v2 migration data).
	sha, err = t.Store.GetBranchSHA(ctx, "", branch)
	if err != nil {
		return "", err
	}
	if sha != "" {
		// Migrate the legacy row to the correct repo path so subsequent
		// lookups hit the scoped row directly.
		_ = t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha)
	}
	return sha, nil
}

// SetBranchSHA upserts the last-seen SHA for a branch in this repo.
func (t *RepoTracker) SetBranchSHA(ctx context.Context, branch, sha string) error {
	return t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha)
}
