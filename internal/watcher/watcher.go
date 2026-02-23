package watcher

import (
	"context"
	"log"
	"time"

	"github.com/nstrayer/watcher-on-the-wall/internal/git"
)

// DefaultPollInterval is the default interval between HEAD checks.
const DefaultPollInterval = 2 * time.Second

// CommitEvent is emitted when a new commit is detected.
type CommitEvent struct {
	RepoPath string   // identifies which repo produced this event
	Branch   string
	OldSHA   string
	NewSHA   string
	Diff     string
	Files    []string
}

// BranchTracker persists the last-seen commit SHA per branch.
type BranchTracker interface {
	GetBranchSHA(ctx context.Context, branch string) (string, error)
	SetBranchSHA(ctx context.Context, branch, sha string) error
}

// Watcher polls a git repo for new commits and emits events.
type Watcher struct {
	repo     *git.Repo
	tracker  BranchTracker
	interval time.Duration
}

// New creates a Watcher for the given repo.
func New(repo *git.Repo, tracker BranchTracker, interval time.Duration) *Watcher {
	if interval == 0 {
		interval = DefaultPollInterval
	}
	return &Watcher{
		repo:     repo,
		tracker:  tracker,
		interval: interval,
	}
}

// Watch starts the polling loop. It sends CommitEvents on the returned channel.
// The loop runs until the context is cancelled.
func (w *Watcher) Watch(ctx context.Context) (<-chan CommitEvent, error) {
	ch := make(chan CommitEvent, 16)

	go func() {
		defer close(ch)
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.poll(ctx, ch)
			}
		}
	}()

	return ch, nil
}

func (w *Watcher) poll(ctx context.Context, ch chan<- CommitEvent) {
	branch, err := w.repo.Branch()
	if err != nil {
		log.Printf("watcher: error getting branch: %v", err)
		return
	}

	head, err := w.repo.Head()
	if err != nil {
		log.Printf("watcher: error getting HEAD: %v", err)
		return
	}

	lastSHA, err := w.tracker.GetBranchSHA(ctx, branch)
	if err != nil {
		log.Printf("watcher: error getting branch SHA: %v", err)
		return
	}

	if lastSHA == head {
		return // no new commit
	}

	var diff string
	var files []string
	if lastSHA != "" {
		diff, err = w.repo.Diff(lastSHA, head)
		if err != nil {
			log.Printf("watcher: error getting diff: %v", err)
			return
		}
		files, err = w.repo.DiffFiles(lastSHA, head)
		if err != nil {
			log.Printf("watcher: error getting changed files: %v", err)
			return
		}
	}

	event := CommitEvent{
		RepoPath: w.repo.Path,
		Branch:   branch,
		OldSHA:   lastSHA,
		NewSHA:   head,
		Diff:     diff,
		Files:    files,
	}

	select {
	case ch <- event:
	case <-ctx.Done():
		return
	}

	if err := w.tracker.SetBranchSHA(ctx, branch, head); err != nil {
		log.Printf("watcher: error saving branch SHA: %v", err)
	}
}
