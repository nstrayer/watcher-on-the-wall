package tui

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Page identifies which TUI page is active.
type Page int

const (
	PageRuns  Page = 0
	PageRepos Page = 1
)

// StatusBar renders a persistent status line at the bottom of the TUI.
type StatusBar struct {
	page         Page
	repos        int
	running      int
	pending      int
	errored      int
	width        int
	repoFilter   string // "" means "All"
	branchFilter string
	textFilter   string
}

// Update refreshes the status bar counts from the tree.
func (sb *StatusBar) Update(tree *Tree) {
	sb.running, sb.pending, sb.errored = tree.Counts()
	sb.repos = tree.RepoCount()
}

// SetPage sets the active page.
func (sb *StatusBar) SetPage(p Page) {
	sb.page = p
}

// SetFilters updates the displayed filter state from FilterCriteria.
func (sb *StatusBar) SetFilters(fc FilterCriteria) {
	sb.repoFilter = fc.RepoPath
	sb.branchFilter = fc.Branch
	sb.textFilter = fc.Text
}

// SetWidth sets the rendering width.
func (sb *StatusBar) SetWidth(w int) {
	sb.width = w
}

// TabBar renders the page tabs and contextual info at the top of the TUI.
func (sb *StatusBar) TabBar() string {
	pageIndicator := sb.renderPageIndicator()

	var left string
	switch sb.page {
	case PageRuns:
		repoLabel := "All"
		if sb.repoFilter != "" {
			repoLabel = filepath.Base(sb.repoFilter)
		}

		parts := []string{
			fmt.Sprintf(" %s  repo: %s (%d)", pageIndicator, repoLabel, sb.repos),
		}

		if sb.branchFilter != "" {
			parts = append(parts, fmt.Sprintf("branch: %s", sb.branchFilter))
		}
		if sb.textFilter != "" {
			parts = append(parts, fmt.Sprintf("text: %q", sb.textFilter))
		}

		parts = append(parts, fmt.Sprintf("running: %d", sb.running))
		parts = append(parts, fmt.Sprintf("pending: %d", sb.pending))
		parts = append(parts, fmt.Sprintf("errors: %d", sb.errored))

		left = strings.Join(parts, " | ")
	case PageRepos:
		left = fmt.Sprintf(" %s", pageIndicator)
	}

	gap := sb.width - len(left)
	if gap < 1 {
		gap = 1
	}

	line := left + strings.Repeat(" ", gap)
	return styleTabBar.Width(sb.width).Render(line)
}

// View renders the keyboard shortcut bar at the bottom of the TUI.
func (sb *StatusBar) View() string {
	var hints string
	switch sb.page {
	case PageRuns:
		hints = " [f] filter  [Enter] detail  [q] quit "
	case PageRepos:
		hints = " [e] toggle  [+] add  [d] remove  [Enter] expand  [q] quit "
	}

	gap := sb.width - len(hints)
	if gap < 1 {
		gap = 1
	}

	line := hints + strings.Repeat(" ", gap)
	return styleStatusBar.Width(sb.width).Render(line)
}

func (sb *StatusBar) renderPageIndicator() string {
	if sb.page == PageRuns {
		return "[1] Runs  2 Repos"
	}
	return "1 Runs  [2] Repos"
}
