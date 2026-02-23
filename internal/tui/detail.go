package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

// DetailOverlay shows full-screen detail for a single run entry.
type DetailOverlay struct {
	run      *RunEntry
	viewport viewport.Model
	visible  bool
	width    int
	height   int
}

// Show opens the detail overlay for the given run.
func (d *DetailOverlay) Show(run *RunEntry) {
	d.run = run
	d.visible = true
	d.rebuildContent()
}

// Refresh rebuilds the viewport content from the current run pointer,
// preserving the current scroll position. Call after IPC updates so the
// overlay reflects the latest state.
func (d *DetailOverlay) Refresh() {
	if d.visible && d.run != nil {
		yOffset := d.viewport.YOffset
		d.setContent()
		d.viewport.SetYOffset(yOffset)
	}
}

// Hide closes the overlay.
func (d *DetailOverlay) Hide() {
	d.visible = false
	d.run = nil
}

// SetSize updates the overlay dimensions.
func (d *DetailOverlay) SetSize(w, h int) {
	d.width = w
	// Reserve 1 line for the footer.
	d.height = h - 1
	if d.height < 0 {
		d.height = 0
	}
	d.viewport.Width = w
	d.viewport.Height = d.height
	if d.visible {
		d.rebuildContent()
	}
}

// Update handles key events within the overlay.
// Returns an Action if the user approves/rejects, or nil.
func (d *DetailOverlay) Update(msg tea.Msg) (*Action, tea.Cmd) {
	if !d.visible {
		return nil, nil
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "esc", "q":
			d.Hide()
			return nil, nil
		case "a":
			if d.run != nil && d.run.ProposalID != "" {
				action := &Action{Type: ActionApprove, ProposalID: d.run.ProposalID}
				d.Hide()
				return action, nil
			}
		case "r":
			if d.run != nil && d.run.ProposalID != "" {
				action := &Action{Type: ActionReject, ProposalID: d.run.ProposalID}
				d.Hide()
				return action, nil
			}
		}
	}

	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return nil, cmd
}

// View renders the overlay.
func (d *DetailOverlay) View() string {
	footer := d.renderFooter()
	return d.viewport.View() + "\n" + footer
}

func (d *DetailOverlay) rebuildContent() {
	d.setContent()
	d.viewport.GotoTop()
}

func (d *DetailOverlay) setContent() {
	if d.run == nil {
		d.viewport.SetContent("")
		return
	}

	var sb strings.Builder
	run := d.run

	// Header section.
	if run.RepoPath != "" {
		sb.WriteString(styleDetailHeader.Render("Repo: ") + run.RepoPath + "\n")
	}
	sb.WriteString(styleDetailHeader.Render("Agent: ") + run.AgentName + "\n")
	sb.WriteString(styleDetailHeader.Render("Commit: ") + shortSHA(run.CommitSHA) + "\n")
	sb.WriteString(styleDetailHeader.Render("Status: ") + run.Status.Icon() + " " + run.Status.String() + "\n")

	if !run.StartedAt.IsZero() {
		sb.WriteString(styleDetailHeader.Render("Started: ") + run.StartedAt.Format("15:04:05") + "\n")
	}
	if !run.EndedAt.IsZero() {
		duration := run.EndedAt.Sub(run.StartedAt)
		sb.WriteString(styleDetailHeader.Render("Duration: ") + duration.Round(time.Second).String() + "\n")
	}

	// Reasoning section.
	if run.Reasoning != "" {
		sb.WriteString("\n")
		sb.WriteString(styleDetailHeader.Render("Reasoning") + "\n")
		sb.WriteString(strings.Repeat("-", 40) + "\n")
		sb.WriteString(run.Reasoning + "\n")
	}

	// Error section.
	if run.Error != "" {
		sb.WriteString("\n")
		sb.WriteString(styleDetailHeader.Render("Error") + "\n")
		sb.WriteString(strings.Repeat("-", 40) + "\n")
		sb.WriteString(run.Error + "\n")
	}

	// Diff/changes section.
	if run.Diff != "" {
		sb.WriteString("\n")
		sb.WriteString(styleDetailHeader.Render("Changes") + "\n")
		sb.WriteString(strings.Repeat("-", 40) + "\n")
		sb.WriteString(run.Diff + "\n")
	}

	d.viewport.SetContent(sb.String())
}

func (d *DetailOverlay) renderFooter() string {
	if d.run != nil && d.run.ProposalID != "" {
		return styleDetailFooter.Render("[a]pprove  [r]eject  [q/esc] back")
	}
	return styleDetailFooter.Render("[q/esc] back  scroll: up/down")
}
