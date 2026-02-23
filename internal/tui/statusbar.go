package tui

import (
	"fmt"
	"strings"
)

// StatusBar renders a persistent status line at the bottom of the TUI.
type StatusBar struct {
	repos   int
	running int
	pending int
	errored int
	width   int
}

// Update refreshes the status bar counts from the tree.
func (sb *StatusBar) Update(tree *Tree) {
	sb.running, sb.pending, sb.errored = tree.Counts()
	sb.repos = tree.RepoCount()
}

// SetWidth sets the rendering width.
func (sb *StatusBar) SetWidth(w int) {
	sb.width = w
}

// View renders the status bar.
func (sb *StatusBar) View() string {
	left := fmt.Sprintf(" repos: %d | running: %d | pending: %d | errors: %d",
		sb.repos, sb.running, sb.pending, sb.errored)

	right := " [/] filter  [Enter] detail  [q] quit "

	gap := sb.width - len(left) - len(right)
	if gap < 1 {
		gap = 1
	}

	line := left + strings.Repeat(" ", gap) + right
	return styleStatusBar.Width(sb.width).Render(line)
}
