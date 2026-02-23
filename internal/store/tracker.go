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
func (t *RepoTracker) GetBranchSHA(ctx context.Context, branch string) (string, error) {
	return t.Store.GetBranchSHA(ctx, t.RepoPath, branch)
}

// SetBranchSHA upserts the last-seen SHA for a branch in this repo.
func (t *RepoTracker) SetBranchSHA(ctx context.Context, branch, sha string) error {
	return t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha)
}
