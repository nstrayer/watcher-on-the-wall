package store

import (
	"context"
	"log"
)

// RepoTracker wraps a Store to provide a BranchTracker scoped to a specific
// repository path. This allows the watcher.Watcher to use the shared DB
// without knowing about repo_path -- the tracker binds it at construction.
type RepoTracker struct {
	Store    *Store
	RepoPath string
}

// GetBranchSHA returns the last-seen SHA for a branch in this repo.
// Falls back to legacy rows with repo_path='' for v1->v2 migration
// compatibility, migrates the row to the correct repo path, and deletes
// the legacy row to prevent other repos from claiming it.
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
		// Migrate: write scoped row and delete legacy row so it cannot be
		// claimed by a different repo.
		if err := t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha); err != nil {
			log.Printf("tracker: failed to migrate branch state for %s/%s: %v", t.RepoPath, branch, err)
		}
		if err := t.Store.DeleteBranchSHA(ctx, "", branch); err != nil {
			log.Printf("tracker: failed to delete legacy branch state for %s: %v", branch, err)
		}
	}
	return sha, nil
}

// SetBranchSHA upserts the last-seen SHA for a branch in this repo.
func (t *RepoTracker) SetBranchSHA(ctx context.Context, branch, sha string) error {
	return t.Store.SetBranchSHA(ctx, t.RepoPath, branch, sha)
}
