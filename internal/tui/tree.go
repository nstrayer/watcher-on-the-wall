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
	commitIdx map[string]*CommitGroup // SHA -> group
	runIdx    map[string]*RunEntry    // "SHA:agent" -> entry
}

// NewTree creates an empty tree.
func NewTree() *Tree {
	return &Tree{
		commitIdx: make(map[string]*CommitGroup),
		runIdx:    make(map[string]*RunEntry),
	}
}

func runKey(sha, agent string) string {
	return sha + ":" + agent
}

// AddCommit adds a new commit group at the front (newest first), deduplicating by SHA.
func (t *Tree) AddCommit(sha, branch string, detectedAt time.Time) {
	if cg, ok := t.commitIdx[sha]; ok {
		// Update branch if it was missing (e.g. from history).
		if cg.Branch == "" && branch != "" {
			cg.Branch = branch
		}
		return
	}
	cg := &CommitGroup{
		CommitSHA:  sha,
		Branch:     branch,
		DetectedAt: detectedAt,
	}
	// Prepend -- newest commits first.
	t.Commits = append([]*CommitGroup{cg}, t.Commits...)
	t.commitIdx[sha] = cg
}

// EnsureCommit returns the commit group for sha, creating a placeholder if needed.
func (t *Tree) EnsureCommit(sha string) *CommitGroup {
	if cg, ok := t.commitIdx[sha]; ok {
		return cg
	}
	t.AddCommit(sha, "", time.Now())
	return t.commitIdx[sha]
}

// AddOrUpdateRun upserts a run entry for the given commit and agent.
func (t *Tree) AddOrUpdateRun(sha, agent string, status RunStatus, reasoning, errMsg string, startedAt, endedAt time.Time) {
	cg := t.EnsureCommit(sha)
	key := runKey(sha, agent)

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
func (t *Tree) SetProposal(sha, agent, proposalID, diff, reasoning string) {
	key := runKey(sha, agent)
	if run, ok := t.runIdx[key]; ok {
		run.Status = StatusPending
		run.ProposalID = proposalID
		run.Diff = diff
		if reasoning != "" {
			run.Reasoning = reasoning
		}
		if cg, ok := t.commitIdx[sha]; ok {
			cg.SortRuns()
		}
		return
	}
	// Run not seen yet -- create it.
	t.AddOrUpdateRun(sha, agent, StatusPending, reasoning, "", time.Time{}, time.Time{})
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
			if cg, ok := t.commitIdx[run.CommitSHA]; ok {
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

// LatestBranch returns the branch from the most recent commit that has one.
func (t *Tree) LatestBranch() string {
	for _, cg := range t.Commits {
		if cg.Branch != "" {
			return cg.Branch
		}
	}
	return ""
}
