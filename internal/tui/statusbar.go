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

// View renders the status bar.
func (sb *StatusBar) View() string {
	pageIndicator := sb.renderPageIndicator()

	var left, right string

	switch sb.page {
	case PageRuns:
		repoLabel := "All"
		if sb.repoFilter != "" {
			repoLabel = filepath.Base(sb.repoFilter)
		}
		left = fmt.Sprintf(" %s  repo: %s (%d) | running: %d | pending: %d | errors: %d",
			pageIndicator, repoLabel, sb.repos, sb.running, sb.pending, sb.errored)
		right = " [Tab] repo  [/] filter  [Enter] detail  [q] quit "

	case PageRepos:
		left = fmt.Sprintf(" %s", pageIndicator)
		right = " [e] toggle  [+] add  [d] remove  [Enter] expand  [q] quit "
	}

	gap := sb.width - len(left) - len(right)
	if gap < 1 {
		gap = 1
	}

	line := left + strings.Repeat(" ", gap) + right
	return styleStatusBar.Width(sb.width).Render(line)
}

func (sb *StatusBar) renderPageIndicator() string {
	if sb.page == PageRuns {
		return "[1] Runs  2 Repos"
	}
	return "1 Runs  [2] Repos"
}
