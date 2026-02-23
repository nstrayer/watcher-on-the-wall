package tui

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// FilterState manages the filter input and matching logic.
type FilterState struct {
	Active bool
	Input  textinput.Model
	Text   string // committed filter text
}

// NewFilterState creates an inactive filter.
func NewFilterState() FilterState {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Placeholder = "filter by agent, sha, repo:name, or status:pending"
	ti.CharLimit = 100
	return FilterState{Input: ti}
}

// Activate opens the filter input.
func (f *FilterState) Activate() {
	f.Active = true
	f.Input.Focus()
}

// Deactivate closes the filter and clears the text.
func (f *FilterState) Deactivate() {
	f.Active = false
	f.Text = ""
	f.Input.SetValue("")
	f.Input.Blur()
}

// Update handles key events when the filter is active.
// Returns true if the filter text changed.
func (f *FilterState) Update(msg tea.Msg) (changed bool, cmd tea.Cmd) {
	if !f.Active {
		return false, nil
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "esc":
			f.Deactivate()
			return true, nil
		case "enter":
			f.Text = f.Input.Value()
			f.Active = false
			f.Input.Blur()
			return true, nil
		}
	}

	oldVal := f.Input.Value()
	f.Input, cmd = f.Input.Update(msg)
	f.Text = f.Input.Value()
	return f.Input.Value() != oldVal, cmd
}

// View renders the filter input line.
func (f *FilterState) View() string {
	return styleFilterPrompt.Render(f.Input.View())
}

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
