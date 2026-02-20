package tui

import (
	"fmt"
	"strings"
)

// StatusBar renders a persistent status line at the bottom of the TUI.
type StatusBar struct {
	running int
	pending int
	errored int
	branch  string
	width   int
}

// Update refreshes the status bar counts from the tree.
func (sb *StatusBar) Update(tree *Tree) {
	sb.running, sb.pending, sb.errored = tree.Counts()
	if b := tree.LatestBranch(); b != "" {
		sb.branch = b
	}
}

// SetWidth sets the rendering width.
func (sb *StatusBar) SetWidth(w int) {
	sb.width = w
}

// View renders the status bar.
func (sb *StatusBar) View() string {
	branch := sb.branch
	if branch == "" {
		branch = "..."
	}

	left := fmt.Sprintf(" watching: %s | running: %d | pending: %d | errors: %d",
		branch, sb.running, sb.pending, sb.errored)

	right := " [/] filter  [Enter] detail  [q] quit "

	gap := sb.width - len(left) - len(right)
	if gap < 1 {
		gap = 1
	}

	line := left + strings.Repeat(" ", gap) + right
	return styleStatusBar.Width(sb.width).Render(line)
}
