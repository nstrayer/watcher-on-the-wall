package tui

import (
	"sort"
	"time"
)

// RunStatus represents the current state of an agent run.
type RunStatus int

const (
	StatusRunning RunStatus = iota
	StatusPending
	StatusError
	StatusCompleted
)

func (s RunStatus) String() string {
	switch s {
	case StatusRunning:
		return "running"
	case StatusPending:
		return "pending"
	case StatusError:
		return "error"
	case StatusCompleted:
		return "completed"
	default:
		return "unknown"
	}
}

func (s RunStatus) Icon() string {
	switch s {
	case StatusRunning:
		return "*"
	case StatusPending:
		return "?"
	case StatusError:
		return "!"
	case StatusCompleted:
		return "+"
	default:
		return "-"
	}
}

// statusPriority returns a sort key -- lower values sort first.
func statusPriority(s RunStatus) int {
	switch s {
	case StatusPending:
		return 0
	case StatusError:
		return 1
	case StatusRunning:
		return 2
	case StatusCompleted:
		return 3
	default:
		return 4
	}
}

// RunEntry represents a single agent run within a commit.
type RunEntry struct {
	RepoPath   string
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

// CommitGroup groups agent runs under a single commit.
type CommitGroup struct {
	RepoPath   string
	CommitSHA  string
	Branch     string
	DetectedAt time.Time
	Runs       []*RunEntry
}

// SortRuns sorts runs by priority: pending > error > running > completed, then by name.
func (cg *CommitGroup) SortRuns() {
	sort.SliceStable(cg.Runs, func(i, j int) bool {
		pi, pj := statusPriority(cg.Runs[i].Status), statusPriority(cg.Runs[j].Status)
		if pi != pj {
			return pi < pj
		}
		return cg.Runs[i].AgentName < cg.Runs[j].AgentName
	})
}

// Tree holds all commit groups and provides O(1) lookups.
type Tree struct {
	Commits   []*CommitGroup
	commitIdx map[string]*CommitGroup // "repoPath:SHA" -> group
	runIdx    map[string]*RunEntry    // "repoPath:SHA:agent" -> entry
}

// NewTree creates an empty tree.
func NewTree() *Tree {
	return &Tree{
		commitIdx: make(map[string]*CommitGroup),
		runIdx:    make(map[string]*RunEntry),
	}
}

func commitKey(repoPath, sha string) string {
	return repoPath + ":" + sha
}

func runKey(repoPath, sha, agent string) string {
	return repoPath + ":" + sha + ":" + agent
}

// AddCommit adds a new commit group at the front (newest first), deduplicating by repoPath+SHA.
func (t *Tree) AddCommit(repoPath, sha, branch string, detectedAt time.Time) {
	key := commitKey(repoPath, sha)
	if cg, ok := t.commitIdx[key]; ok {
		// Update branch if it was missing (e.g. from history).
		if cg.Branch == "" && branch != "" {
			cg.Branch = branch
		}
		return
	}
	cg := &CommitGroup{
		RepoPath:   repoPath,
		CommitSHA:  sha,
		Branch:     branch,
		DetectedAt: detectedAt,
	}
	// Prepend -- newest commits first.
	t.Commits = append([]*CommitGroup{cg}, t.Commits...)
	t.commitIdx[key] = cg
}

// EnsureCommit returns the commit group for repoPath+sha, creating a placeholder if needed.
func (t *Tree) EnsureCommit(repoPath, sha string) *CommitGroup {
	key := commitKey(repoPath, sha)
	if cg, ok := t.commitIdx[key]; ok {
		return cg
	}
	t.AddCommit(repoPath, sha, "", time.Now())
	return t.commitIdx[key]
}

// AddOrUpdateRun upserts a run entry for the given repo, commit, and agent.
func (t *Tree) AddOrUpdateRun(repoPath, sha, agent string, status RunStatus, reasoning, errMsg string, startedAt, endedAt time.Time) {
	cg := t.EnsureCommit(repoPath, sha)
	key := runKey(repoPath, sha, agent)

	if run, ok := t.runIdx[key]; ok {
		run.Status = status
		if reasoning != "" {
			run.Reasoning = reasoning
		}
		if errMsg != "" {
			run.Error = errMsg
		}
		if !startedAt.IsZero() {
			run.StartedAt = startedAt
		}
		if !endedAt.IsZero() {
			run.EndedAt = endedAt
		}
		cg.SortRuns()
		return
	}

	run := &RunEntry{
		RepoPath:  repoPath,
		AgentName: agent,
		CommitSHA: sha,
		Status:    status,
		Reasoning: reasoning,
		Error:     errMsg,
		StartedAt: startedAt,
		EndedAt:   endedAt,
	}
	cg.Runs = append(cg.Runs, run)
	t.runIdx[key] = run
	cg.SortRuns()
}

// SetProposal marks a run as pending with proposal data.
func (t *Tree) SetProposal(repoPath, sha, agent, proposalID, diff, reasoning string) {
	key := runKey(repoPath, sha, agent)
	if run, ok := t.runIdx[key]; ok {
		run.Status = StatusPending
		run.ProposalID = proposalID
		run.Diff = diff
		if reasoning != "" {
			run.Reasoning = reasoning
		}
		cKey := commitKey(repoPath, sha)
		if cg, ok := t.commitIdx[cKey]; ok {
			cg.SortRuns()
		}
		return
	}
	// Run not seen yet -- create it.
	t.AddOrUpdateRun(repoPath, sha, agent, StatusPending, reasoning, "", time.Time{}, time.Time{})
	if run, ok := t.runIdx[key]; ok {
		run.ProposalID = proposalID
		run.Diff = diff
	}
}

// RemoveProposal clears proposal fields and sets status to completed.
func (t *Tree) RemoveProposal(proposalID string) {
	for _, run := range t.runIdx {
		if run.ProposalID == proposalID {
			run.ProposalID = ""
			run.Diff = ""
			run.Status = StatusCompleted
			cKey := commitKey(run.RepoPath, run.CommitSHA)
			if cg, ok := t.commitIdx[cKey]; ok {
				cg.SortRuns()
			}
			return
		}
	}
}

// Counts returns aggregate counts across all runs.
func (t *Tree) Counts() (running, pending, errored int) {
	for _, run := range t.runIdx {
		switch run.Status {
		case StatusRunning:
			running++
		case StatusPending:
			pending++
		case StatusError:
			errored++
		}
	}
	return
}

// RepoCount returns the number of distinct repos in the tree.
func (t *Tree) RepoCount() int {
	return len(t.Repos())
}

// Repos returns a sorted list of unique repo paths in the tree.
func (t *Tree) Repos() []string {
	seen := make(map[string]bool)
	for _, cg := range t.Commits {
		if cg.RepoPath != "" {
			seen[cg.RepoPath] = true
		}
	}
	repos := make([]string, 0, len(seen))
	for r := range seen {
		repos = append(repos, r)
	}
	sort.Strings(repos)
	return repos
}

// Branches returns a sorted list of unique branch names across all commits.
func (t *Tree) Branches() []string {
	seen := make(map[string]bool)
	for _, cg := range t.Commits {
		if cg.Branch != "" {
			seen[cg.Branch] = true
		}
	}
	branches := make([]string, 0, len(seen))
	for b := range seen {
		branches = append(branches, b)
	}
	sort.Strings(branches)
	return branches
}

// BranchesForRepo returns a sorted list of unique branch names for a specific repo.
func (t *Tree) BranchesForRepo(repoPath string) []string {
	seen := make(map[string]bool)
	for _, cg := range t.Commits {
		if cg.RepoPath == repoPath && cg.Branch != "" {
			seen[cg.Branch] = true
		}
	}
	branches := make([]string, 0, len(seen))
	for b := range seen {
		branches = append(branches, b)
	}
	sort.Strings(branches)
	return branches
}

