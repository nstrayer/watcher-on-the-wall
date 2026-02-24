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
	page       Page
	repos      int
	running    int
	pending    int
	errored    int
	width      int
	repoFilter string // "" means "All"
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

// SetRepoFilter updates the displayed repo filter name.
func (sb *StatusBar) SetRepoFilter(name string) {
	sb.repoFilter = name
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
		left = fmt.Sprintf(" %s  repo: %s (%d) | running: %d | pending: %d | errors: %d",
			pageIndicator, repoLabel, sb.repos, sb.running, sb.pending, sb.errored)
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
		hints = " [Tab] repo  [/] filter  [Enter] detail  [q] quit "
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
