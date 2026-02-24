package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// FilterSection identifies which column of the filter overlay is active.
type FilterSection int

const (
	SectionRepo FilterSection = iota
	SectionBranch
	SectionText
)

// FilterCriteria holds the output of the filter overlay.
type FilterCriteria struct {
	RepoPath string
	Branch   string
	Text     string
}

// FilterOverlay is a modal picker for repo, branch, and text filters.
type FilterOverlay struct {
	visible bool
	section FilterSection

	repos      []string // full repo paths
	repoCursor int      // -1 = "All", 0..len-1 = specific

	branches      []string
	branchCursor  int // -1 = "All", 0..len-1 = specific

	textInput textinput.Model

	// Snapshot of criteria when overlay was opened, for cancel/restore.
	snapshot FilterCriteria

	// repoChanged is set when the repo cursor moves, signaling the caller
	// to refresh the branch list via RefreshBranchesFromTree.
	repoChanged bool

	width  int
	height int
}

// NewFilterOverlay creates an overlay in its initial hidden state.
func NewFilterOverlay() FilterOverlay {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type to filter..."
	ti.CharLimit = 100
	return FilterOverlay{
		textInput:    ti,
		repoCursor:   -1,
		branchCursor: -1,
	}
}

// Show opens the overlay, populating lists from the tree and restoring
// the current filter state for editing.
func (fo *FilterOverlay) Show(tree *Tree, current FilterCriteria) {
	fo.visible = true
	fo.snapshot = current
	fo.section = SectionRepo

	// Populate repos.
	fo.repos = tree.Repos()
	fo.repoCursor = -1 // "All"
	for i, r := range fo.repos {
		if r == current.RepoPath {
			fo.repoCursor = i
			break
		}
	}

	// Populate branches based on current repo selection.
	fo.refreshBranches(tree, current.RepoPath)
	fo.branchCursor = -1
	for i, b := range fo.branches {
		if b == current.Branch {
			fo.branchCursor = i
			break
		}
	}

	// Restore text.
	fo.textInput.SetValue(current.Text)
	fo.textInput.Blur()
}

// SetSize updates the overlay dimensions.
func (fo *FilterOverlay) SetSize(w, h int) {
	fo.width = w
	fo.height = h
}

// Update handles key events while the overlay is visible.
// Returns non-nil FilterCriteria when the user applies (Enter).
// Returns nil on all other keys. The overlay hides itself on Enter or Esc.
func (fo *FilterOverlay) Update(msg tea.Msg) (*FilterCriteria, tea.Cmd) {
	if !fo.visible {
		return nil, nil
	}

	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		// Forward non-key messages to text input when in text section.
		if fo.section == SectionText {
			var cmd tea.Cmd
			fo.textInput, cmd = fo.textInput.Update(msg)
			return nil, cmd
		}
		return nil, nil
	}

	switch keyMsg.String() {
	case "esc":
		fo.visible = false
		fo.textInput.Blur()
		// Return snapshot to restore previous state.
		s := fo.snapshot
		return &s, nil

	case "enter":
		fo.visible = false
		fo.textInput.Blur()
		c := fo.buildCriteria()
		return &c, nil

	case "tab":
		fo.advanceSection(1)
		return nil, nil

	case "shift+tab":
		fo.advanceSection(-1)
		return nil, nil
	}

	// Section-specific key handling.
	switch fo.section {
	case SectionRepo:
		return nil, fo.handleListKeys(keyMsg, &fo.repoCursor, len(fo.repos))
	case SectionBranch:
		return nil, fo.handleListKeys(keyMsg, &fo.branchCursor, len(fo.branches))
	case SectionText:
		var cmd tea.Cmd
		fo.textInput, cmd = fo.textInput.Update(msg)
		return nil, cmd
	}

	return nil, nil
}

// View renders the three-column filter overlay.
func (fo *FilterOverlay) View() string {
	if !fo.visible {
		return ""
	}

	colWidth := fo.width / 3
	if colWidth < 10 {
		colWidth = 10
	}
	lastColWidth := fo.width - 2*colWidth
	if lastColWidth < 10 {
		lastColWidth = 10
	}

	repoCol := fo.renderListColumn("REPO", fo.repos, fo.repoCursor, fo.section == SectionRepo, colWidth, true)
	branchCol := fo.renderListColumn("BRANCH", fo.branches, fo.branchCursor, fo.section == SectionBranch, colWidth, true)
	textCol := fo.renderTextColumn(lastColWidth)

	joined := lipgloss.JoinHorizontal(lipgloss.Top, repoCol, branchCol, textCol)

	// Pad to fill height.
	lines := strings.Split(joined, "\n")
	for len(lines) < fo.height {
		lines = append(lines, "")
	}
	if len(lines) > fo.height {
		lines = lines[:fo.height]
	}

	return strings.Join(lines, "\n")
}

func (fo *FilterOverlay) renderListColumn(title string, items []string, cursor int, active bool, width int, showAll bool) string {
	var lines []string

	// Header.
	headerStyle := styleFilterSectionInactive
	if active {
		headerStyle = styleFilterSectionActive
	}
	header := headerStyle.Render(title)
	lines = append(lines, header)
	lines = append(lines, strings.Repeat("-", width))

	// "All" entry.
	if showAll {
		label := "All"
		if cursor == -1 {
			label = "> " + label
			label = fo.padTo(label, width)
			if active {
				label = styleCursor.Render(label)
			} else {
				label = lipgloss.NewStyle().Bold(true).Render(label)
			}
		} else {
			label = "  " + label
			label = fo.padTo(label, width)
		}
		lines = append(lines, label)
	}

	// Items.
	for i, item := range items {
		display := item
		// For repos, show just the basename.
		if title == "REPO" {
			display = filepath.Base(item)
		}

		if i == cursor {
			line := "> " + display
			line = fo.padTo(line, width)
			if active {
				line = styleCursor.Render(line)
			} else {
				line = lipgloss.NewStyle().Bold(true).Render(line)
			}
			lines = append(lines, line)
		} else {
			line := "  " + display
			line = fo.padTo(line, width)
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "\n")
}

func (fo *FilterOverlay) renderTextColumn(width int) string {
	var lines []string

	headerStyle := styleFilterSectionInactive
	if fo.section == SectionText {
		headerStyle = styleFilterSectionActive
	}
	header := headerStyle.Render("TEXT SEARCH")
	lines = append(lines, header)
	lines = append(lines, strings.Repeat("-", width))

	fo.textInput.Width = width - 4
	inputView := fmt.Sprintf("[%s]", fo.textInput.View())
	lines = append(lines, inputView)

	return strings.Join(lines, "\n")
}

func (fo *FilterOverlay) advanceSection(delta int) {
	// Blur text input when leaving text section.
	if fo.section == SectionText {
		fo.textInput.Blur()
	}

	next := int(fo.section) + delta
	if next < 0 {
		next = int(SectionText)
	} else if next > int(SectionText) {
		next = int(SectionRepo)
	}
	fo.section = FilterSection(next)

	// Focus text input when entering text section.
	if fo.section == SectionText {
		fo.textInput.Focus()
	}
}

func (fo *FilterOverlay) handleListKeys(msg tea.KeyMsg, cursor *int, itemCount int) tea.Cmd {
	old := *cursor
	switch msg.String() {
	case "up", "k":
		if *cursor >= 0 {
			*cursor--
		}
	case "down", "j":
		if *cursor < itemCount-1 {
			*cursor++
		}
	}
	// Only trigger branch refresh when the repo cursor actually moved.
	if fo.section == SectionRepo && *cursor != old {
		fo.onRepoChanged()
	}
	return nil
}

func (fo *FilterOverlay) onRepoChanged() {
	fo.branchCursor = -1
	fo.repoChanged = true
}

// RepoChanged returns true if the repo cursor moved since the last call,
// clearing the flag. The caller should call RefreshBranchesFromTree when true.
func (fo *FilterOverlay) RepoChanged() bool {
	if fo.repoChanged {
		fo.repoChanged = false
		return true
	}
	return false
}

// RefreshBranchesFromTree updates the branch list based on current repo selection.
func (fo *FilterOverlay) RefreshBranchesFromTree(tree *Tree) {
	repoPath := ""
	if fo.repoCursor >= 0 && fo.repoCursor < len(fo.repos) {
		repoPath = fo.repos[fo.repoCursor]
	}
	fo.refreshBranches(tree, repoPath)
}

func (fo *FilterOverlay) refreshBranches(tree *Tree, repoPath string) {
	if repoPath == "" {
		fo.branches = tree.Branches()
	} else {
		fo.branches = tree.BranchesForRepo(repoPath)
	}
}

func (fo *FilterOverlay) buildCriteria() FilterCriteria {
	c := FilterCriteria{
		Text: fo.textInput.Value(),
	}
	if fo.repoCursor >= 0 && fo.repoCursor < len(fo.repos) {
		c.RepoPath = fo.repos[fo.repoCursor]
	}
	if fo.branchCursor >= 0 && fo.branchCursor < len(fo.branches) {
		c.Branch = fo.branches[fo.branchCursor]
	}
	return c
}

func (fo *FilterOverlay) padTo(s string, width int) string {
	pad := width - lipgloss.Width(s)
	if pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}
