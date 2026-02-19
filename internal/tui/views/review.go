package views

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
)

// ReviewAction is the result of reviewing a proposal.
type ReviewAction int

const (
	ReviewNone ReviewAction = iota
	ReviewApprove
	ReviewReject
	ReviewSkip
)

// ReviewResult is emitted when the user acts on a proposal.
type ReviewResult struct {
	ProposalID string
	Action     ReviewAction
}

// ReviewView shows a proposal's reasoning and diff for approval.
type ReviewView struct {
	proposals []ipc.ProposalReadyPayload
	current   int
	viewport  viewport.Model
	width     int
	height    int
	ready     bool
	action    *ReviewResult
}

// NewReviewView creates a new review view.
func NewReviewView() ReviewView {
	return ReviewView{}
}

// SetSize updates the view dimensions.
func (r *ReviewView) SetSize(w, h int) {
	r.width = w
	r.height = h
	if !r.ready && w > 0 && h > 6 {
		r.viewport = viewport.New(w, h-6)
		r.ready = true
	} else if r.ready {
		r.viewport.Width = w
		r.viewport.Height = h - 6
	}
	r.updateContent()
}

// AddProposal adds a proposal to the review queue.
func (r *ReviewView) AddProposal(p ipc.ProposalReadyPayload) {
	r.proposals = append(r.proposals, p)
	// Refresh when this is the first proposal or when the queue was previously
	// exhausted and this new proposal is now the current item.
	if len(r.proposals)-1 == r.current {
		r.updateContent()
	}
}

// PendingCount returns the number of proposals awaiting review.
func (r ReviewView) PendingCount() int {
	return len(r.proposals) - r.current
}

// ConsumeAction returns and clears any pending review action.
func (r *ReviewView) ConsumeAction() *ReviewResult {
	a := r.action
	r.action = nil
	return a
}

// Update handles bubbletea messages.
func (r ReviewView) Update(msg tea.Msg) (ReviewView, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "a":
			if r.current < len(r.proposals) {
				r.action = &ReviewResult{
					ProposalID: r.proposals[r.current].ID,
					Action:     ReviewApprove,
				}
				r.advance()
			}
		case "r":
			if r.current < len(r.proposals) {
				r.action = &ReviewResult{
					ProposalID: r.proposals[r.current].ID,
					Action:     ReviewReject,
				}
				r.advance()
			}
		case "s":
			if r.current < len(r.proposals) {
				r.action = &ReviewResult{
					ProposalID: r.proposals[r.current].ID,
					Action:     ReviewSkip,
				}
				r.advance()
			}
		}
	case tea.WindowSizeMsg:
		if !r.ready {
			r.viewport = viewport.New(msg.Width, msg.Height-6)
			r.ready = true
		} else {
			r.viewport.Width = msg.Width
			r.viewport.Height = msg.Height - 6
		}
		r.updateContent()
	}

	var cmd tea.Cmd
	r.viewport, cmd = r.viewport.Update(msg)
	return r, cmd
}

func (r *ReviewView) advance() {
	r.current++
	// Compact: discard fully-reviewed proposals to avoid unbounded growth.
	if r.current > 10 {
		r.proposals = r.proposals[r.current:]
		r.current = 0
	}
	r.updateContent()
}

func (r *ReviewView) updateContent() {
	if !r.ready {
		return
	}
	if r.current >= len(r.proposals) {
		r.viewport.SetContent("No proposals to review.")
		return
	}

	p := r.proposals[r.current]
	var sb strings.Builder

	reasonStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	sb.WriteString(reasonStyle.Render("Agent Reasoning:"))
	sb.WriteString("\n")
	sb.WriteString(p.Reasoning)
	sb.WriteString("\n\n")

	diffStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	sb.WriteString(diffStyle.Render("Proposed Changes:"))
	sb.WriteString("\n")
	sb.WriteString(p.Diff)

	r.viewport.SetContent(sb.String())
}

// View renders the review view.
func (r ReviewView) View() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	footerStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	var sb strings.Builder

	if r.current < len(r.proposals) {
		p := r.proposals[r.current]
		sb.WriteString(titleStyle.Render(fmt.Sprintf("Review: %s (%d/%d)", p.AgentName, r.current+1, len(r.proposals))))
	} else {
		sb.WriteString(titleStyle.Render("Review"))
	}
	sb.WriteString("\n\n")

	if r.ready {
		sb.WriteString(r.viewport.View())
	} else {
		sb.WriteString("No proposals to review.")
	}

	sb.WriteString("\n")
	sb.WriteString(footerStyle.Render("[a]pprove  [r]eject  [s]kip  scroll: up/down"))

	return sb.String()
}
