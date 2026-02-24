package tui

import (
	"path/filepath"
	"strings"
)

// MatchesRun checks whether a run matches the filter text.
func MatchesRun(run *RunEntry, text string) bool {
	if text == "" {
		return true
	}

	lower := strings.ToLower(text)

	// Status prefix matching.
	if strings.HasPrefix(lower, "status:") {
		statusFilter := strings.TrimPrefix(lower, "status:")
		return strings.ToLower(run.Status.String()) == statusFilter
	}

	// Repo prefix matching: matches against both basename and full path.
	if strings.HasPrefix(lower, "repo:") {
		repoFilter := strings.TrimPrefix(lower, "repo:")
		if repoFilter == "" || run.RepoPath == "" {
			return false
		}
		repoLower := strings.ToLower(run.RepoPath)
		return strings.Contains(strings.ToLower(filepath.Base(run.RepoPath)), repoFilter) ||
			strings.Contains(repoLower, repoFilter)
	}

	// Case-insensitive substring match against agent name, commit SHA, and repo name.
	if strings.Contains(strings.ToLower(run.AgentName), lower) {
		return true
	}
	if strings.Contains(strings.ToLower(run.CommitSHA), lower) {
		return true
	}
	if run.RepoPath != "" && strings.Contains(strings.ToLower(filepath.Base(run.RepoPath)), lower) {
		return true
	}

	return false
}
