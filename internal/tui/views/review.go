package views

import (
	"strings"

	"github.com/charmbracelet/bubbles/list"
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

// proposalItem implements list.DefaultItem for the proposals list.
type proposalItem struct {
	proposal ipc.ProposalReadyPayload
}

func (i proposalItem) Title() string {
	return i.proposal.AgentName + " (" + shortSHA(i.proposal.ID) + ")"
}
func (i proposalItem) Description() string { return truncate(i.proposal.Reasoning, 80) }
func (i proposalItem) FilterValue() string { return i.proposal.AgentName }

// ReviewView shows proposals in a navigable list with detail view.
type ReviewView struct {
	list     list.Model
	detail   viewport.Model
	viewing  bool
	viewItem proposalItem
	action   *ReviewResult
	width    int
	height   int
}

// NewReviewView creates a new review view.
func NewReviewView() ReviewView {
	delegate := list.NewDefaultDelegate()
	l := list.New(nil, delegate, 0, 0)
	l.SetShowTitle(false)
	l.DisableQuitKeybindings()
	l.SetStatusBarItemName("proposal", "proposals")
	l.SetShowHelp(false)

	return ReviewView{list: l}
}

// SetSize updates the view dimensions.
func (r *ReviewView) SetSize(w, h int) {
	r.width = w
	r.height = h
	r.list.SetSize(w, h)
	r.detail.Width = w
	r.detail.Height = h - 1
}

// AddProposal adds a proposal to the review queue.
func (r *ReviewView) AddProposal(p ipc.ProposalReadyPayload) {
	r.list.InsertItem(len(r.list.Items()), proposalItem{proposal: p})
}

// PendingCount returns the number of proposals awaiting review.
func (r ReviewView) PendingCount() int {
	return len(r.list.Items())
}

// ConsumeAction returns and clears any pending review action.
func (r *ReviewView) ConsumeAction() *ReviewResult {
	a := r.action
	r.action = nil
	return a
}

// IsFiltering returns true when the user is actively typing in the filter input.
func (r ReviewView) IsFiltering() bool {
	return r.list.FilterState() == list.Filtering
}

// Update handles bubbletea messages.
func (r ReviewView) Update(msg tea.Msg) (ReviewView, tea.Cmd) {
	// Dimensions are handled by SetSize from the parent.
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return r, nil
	}

	if r.viewing {
		if msg, ok := msg.(tea.KeyMsg); ok {
			switch msg.String() {
			case "a", "r":
				action := ReviewApprove
				if msg.String() == "r" {
					action = ReviewReject
				}
				r.action = &ReviewResult{
					ProposalID: r.viewItem.proposal.ID,
					Action:     action,
				}
				r.removeProposal(r.viewItem.proposal.ID)
				r.viewing = false
				return r, nil
			case "s", "esc":
				r.viewing = false
				return r, nil
			}
		}
		var cmd tea.Cmd
		r.detail, cmd = r.detail.Update(msg)
		return r, cmd
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		if r.list.FilterState() != list.Filtering && msg.String() == "enter" {
			if item := r.list.SelectedItem(); item != nil {
				r.viewItem = item.(proposalItem)
				r.viewing = true
				r.updateDetail()
				return r, nil
			}
		}
	}

	var cmd tea.Cmd
	r.list, cmd = r.list.Update(msg)
	return r, cmd
}

func (r *ReviewView) removeProposal(id string) {
	var items []list.Item
	for _, it := range r.list.Items() {
		if p, ok := it.(proposalItem); ok && p.proposal.ID == id {
			continue
		}
		items = append(items, it)
	}
	r.list.SetItems(items)
}

func (r *ReviewView) updateDetail() {
	p := r.viewItem.proposal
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

	r.detail.SetContent(sb.String())
	r.detail.GotoTop()
}

// View renders the review view.
func (r ReviewView) View() string {
	if r.viewing {
		footer := lipgloss.NewStyle().Foreground(lipgloss.Color("8")).
			Render("[a]pprove  [r]eject  [s]kip  [esc] back")
		return r.detail.View() + "\n" + footer
	}
	return r.list.View()
}
