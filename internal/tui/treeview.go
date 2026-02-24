package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// RowKind distinguishes commit headers from run entries in the flat list.
type RowKind int

const (
	RowCommitHeader RowKind = iota
	RowRunEntry
)

// FlatRow is one line in the flattened tree view.
type FlatRow struct {
	Kind   RowKind
	Commit *CommitGroup
	Run    *RunEntry // nil for RowCommitHeader
}

// Flatten converts the hierarchical tree into a flat row list, applying filters.
// Commits with zero matching runs are omitted.
func Flatten(tree *Tree, filter string, repoFilter string, branchFilter string) []FlatRow {
	var rows []FlatRow
	for _, cg := range tree.Commits {
		if repoFilter != "" && cg.RepoPath != repoFilter {
			continue
		}
		if branchFilter != "" && cg.Branch != branchFilter {
			continue
		}
		var runRows []FlatRow
		for _, run := range cg.Runs {
			if filter != "" && !MatchesRun(run, filter) {
				continue
			}
			runRows = append(runRows, FlatRow{Kind: RowRunEntry, Commit: cg, Run: run})
		}
		if len(runRows) == 0 {
			continue
		}
		rows = append(rows, FlatRow{Kind: RowCommitHeader, Commit: cg})
		rows = append(rows, runRows...)
	}
	return rows
}

// TreeView manages cursor, scrolling, and rendering over a flat row list.
type TreeView struct {
	rows   []FlatRow
	cursor int // index into rows (always a RowRunEntry when possible)
	offset int // viewport top
	height int
	width  int
	atTop  bool // true when cursor is at the first run row
}

// NewTreeView creates a TreeView starting at the top.
func NewTreeView() TreeView {
	return TreeView{atTop: true}
}

// SetSize updates the viewport dimensions.
func (tv *TreeView) SetSize(w, h int) {
	tv.width = w
	tv.height = h
	tv.clampViewport()
}

// Rebuild regenerates the flat rows from the tree, preserving cursor position
// when possible. If atTop, resets cursor to the first run row.
func (tv *TreeView) Rebuild(tree *Tree, filter string, repoFilter string, branchFilter string) {
	oldIdentity := tv.cursorIdentity()
	tv.rows = Flatten(tree, filter, repoFilter, branchFilter)

	if tv.atTop || oldIdentity == "" {
		tv.cursor = tv.firstRunIndex()
		tv.offset = 0
		tv.atTop = true
		return
	}

	// Try to find the same run again.
	found := false
	for i, row := range tv.rows {
		if row.Kind == RowRunEntry && runIdentity(row.Run) == oldIdentity {
			tv.cursor = i
			found = true
			break
		}
	}
	if !found {
		tv.cursor = tv.firstRunIndex()
		tv.atTop = true
	}
	tv.clampViewport()
}

// CursorRun returns the RunEntry at the cursor, or nil if none.
func (tv *TreeView) CursorRun() *RunEntry {
	if tv.cursor >= 0 && tv.cursor < len(tv.rows) && tv.rows[tv.cursor].Kind == RowRunEntry {
		return tv.rows[tv.cursor].Run
	}
	return nil
}

// MoveUp moves the cursor to the previous run row.
func (tv *TreeView) MoveUp() {
	for i := tv.cursor - 1; i >= 0; i-- {
		if tv.rows[i].Kind == RowRunEntry {
			tv.cursor = i
			tv.updateAtTop()
			tv.clampViewport()
			return
		}
	}
}

// MoveDown moves the cursor to the next run row.
func (tv *TreeView) MoveDown() {
	for i := tv.cursor + 1; i < len(tv.rows); i++ {
		if tv.rows[i].Kind == RowRunEntry {
			tv.cursor = i
			tv.atTop = false
			tv.clampViewport()
			return
		}
	}
}

// PageUp moves the cursor up by approximately one page.
func (tv *TreeView) PageUp() {
	target := tv.cursor - tv.height
	if target < 0 {
		target = 0
	}
	// Find the nearest run row at or after target.
	for i := target; i < tv.cursor; i++ {
		if tv.rows[i].Kind == RowRunEntry {
			tv.cursor = i
			tv.updateAtTop()
			tv.clampViewport()
			return
		}
	}
	// Fallback: move to first run.
	tv.cursor = tv.firstRunIndex()
	tv.updateAtTop()
	tv.clampViewport()
}

// PageDown moves the cursor down by approximately one page.
func (tv *TreeView) PageDown() {
	target := tv.cursor + tv.height
	if target >= len(tv.rows) {
		target = len(tv.rows) - 1
	}
	// Find the nearest run row at or before target.
	for i := target; i > tv.cursor; i-- {
		if tv.rows[i].Kind == RowRunEntry {
			tv.cursor = i
			tv.atTop = false
			tv.clampViewport()
			return
		}
	}
}

// View renders the visible portion of the tree.
func (tv *TreeView) View() string {
	if len(tv.rows) == 0 {
		return tv.emptyView()
	}

	var lines []string
	end := tv.offset + tv.height
	if end > len(tv.rows) {
		end = len(tv.rows)
	}

	for i := tv.offset; i < end; i++ {
		row := tv.rows[i]
		switch row.Kind {
		case RowCommitHeader:
			lines = append(lines, tv.renderCommitHeader(row.Commit))
		case RowRunEntry:
			lines = append(lines, tv.renderRunRow(row.Run, i == tv.cursor))
		}
	}

	// Pad remaining height with empty lines.
	for len(lines) < tv.height {
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n")
}

func (tv *TreeView) renderCommitHeader(cg *CommitGroup) string {
	sha := shortSHA(cg.CommitSHA)

	// Build label: [repoName] [branch] shortSHA  timeAgo
	var parts []string
	if cg.RepoPath != "" {
		parts = append(parts, filepath.Base(cg.RepoPath))
	}
	if cg.Branch != "" {
		parts = append(parts, cg.Branch)
	}
	parts = append(parts, sha)
	label := strings.Join(parts, " ")

	ago := timeAgo(cg.DetectedAt)
	if ago != "" {
		label += "  " + ago
	}
	text := "-- " + label + " "
	// Fill remaining width with dashes.
	pad := tv.width - lipgloss.Width(text)
	if pad > 0 {
		text += strings.Repeat("-", pad)
	}
	return styleCommitHeader.Render(text)
}

func (tv *TreeView) renderRunRow(run *RunEntry, selected bool) string {
	icon := run.Status.Icon()
	status := run.Status.String()
	ago := ""
	if !run.StartedAt.IsZero() {
		ago = timeAgo(run.StartedAt)
	}

	line := fmt.Sprintf("  %s %-20s %-10s %s", icon, run.AgentName, status, ago)

	// Truncate to width.
	if tv.width > 0 && lipgloss.Width(line) > tv.width {
		line = line[:tv.width]
	}
	// Pad to width for consistent highlighting.
	if tv.width > 0 {
		pad := tv.width - lipgloss.Width(line)
		if pad > 0 {
			line += strings.Repeat(" ", pad)
		}
	}

	if selected {
		return styleCursor.Render(line)
	}

	style := runStyle(run.Status)
	return style.Render(line)
}

func (tv *TreeView) emptyView() string {
	if tv.height <= 0 {
		return ""
	}
	// Center "Waiting for commits..." vertically.
	msg := styleEmpty.Render("Waiting for commits...")
	pad := tv.height / 2
	lines := make([]string, 0, tv.height)
	for i := 0; i < pad; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, msg)
	for len(lines) < tv.height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (tv *TreeView) firstRunIndex() int {
	for i, row := range tv.rows {
		if row.Kind == RowRunEntry {
			return i
		}
	}
	return 0
}

func (tv *TreeView) updateAtTop() {
	tv.atTop = (tv.cursor == tv.firstRunIndex())
}

func (tv *TreeView) cursorIdentity() string {
	if tv.cursor >= 0 && tv.cursor < len(tv.rows) && tv.rows[tv.cursor].Kind == RowRunEntry {
		return runIdentity(tv.rows[tv.cursor].Run)
	}
	return ""
}

func (tv *TreeView) clampViewport() {
	if tv.height <= 0 {
		return
	}
	// Ensure cursor is visible.
	if tv.cursor < tv.offset {
		tv.offset = tv.cursor
	}
	if tv.cursor >= tv.offset+tv.height {
		tv.offset = tv.cursor - tv.height + 1
	}
	// Don't scroll past the end.
	maxOffset := len(tv.rows) - tv.height
	if maxOffset < 0 {
		maxOffset = 0
	}
	if tv.offset > maxOffset {
		tv.offset = maxOffset
	}
	if tv.offset < 0 {
		tv.offset = 0
	}
}

func runIdentity(run *RunEntry) string {
	return run.RepoPath + ":" + run.CommitSHA + ":" + run.AgentName
}

func runStyle(s RunStatus) lipgloss.Style {
	switch s {
	case StatusPending:
		return styleRunPending
	case StatusError:
		return styleRunError
	case StatusRunning:
		return styleRunRunning
	case StatusCompleted:
		return styleRunCompleted
	default:
		return styleRunCompleted
	}
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func timeAgo(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
