package views

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
)

// AgentStatus tracks the display state of a single agent.
type AgentStatus struct {
	Name      string
	Status    string // "idle", "running", "completed", "error"
	LastMsg   string
	CommitSHA string
}

// dashboardItem implements list.DefaultItem for the agent list.
type dashboardItem struct {
	name      string
	status    string
	commitSHA string
}

func (i dashboardItem) Title() string { return i.name }
func (i dashboardItem) Description() string {
	desc := statusIcon(i.status) + " " + i.status
	if i.status == "running" && i.commitSHA != "" {
		desc += " (" + shortSHA(i.commitSHA) + ")"
	}
	return desc
}
func (i dashboardItem) FilterValue() string { return i.name }

// DashboardView shows agent statuses in a navigable list.
type DashboardView struct {
	agents        []AgentStatus
	list          list.Model
	detail        viewport.Model
	viewing       bool
	selected      int
	width         int
	height        int
	runningAgents int
	queuedCommits []string
	activeCommits map[string]int // SHA -> number of running agents
}

// NewDashboardView creates a new dashboard.
func NewDashboardView() DashboardView {
	delegate := list.NewDefaultDelegate()
	l := list.New(nil, delegate, 0, 0)
	l.SetShowTitle(false)
	l.SetFilteringEnabled(false)
	l.DisableQuitKeybindings()
	l.SetStatusBarItemName("agent", "agents")
	l.SetShowHelp(false)

	return DashboardView{
		list:          l,
		activeCommits: make(map[string]int),
	}
}

// SetSize updates the view dimensions.
func (d *DashboardView) SetSize(w, h int) {
	d.width = w
	d.height = h
	d.list.SetSize(w, h-1) // -1 for pipeline status header
	d.detail.Width = w
	d.detail.Height = h - 1
}

// SetAgents sets the initial agent list.
func (d *DashboardView) SetAgents(names []string) {
	d.agents = make([]AgentStatus, len(names))
	items := make([]list.Item, len(names))
	for i, name := range names {
		d.agents[i] = AgentStatus{Name: name, Status: "idle"}
		items[i] = dashboardItem{name: name, status: "idle"}
	}
	d.list.SetItems(items)
}

// HandleMessage updates the dashboard based on an IPC message.
func (d *DashboardView) HandleMessage(msg ipc.Message) {
	switch msg.Type {
	case ipc.MsgCommitDetected:
		if p, ok := msg.Payload.(ipc.CommitDetectedPayload); ok {
			d.queuedCommits = append(d.queuedCommits, p.CommitSHA)
		}
	case ipc.MsgAgentStarted:
		if p, ok := msg.Payload.(ipc.AgentStartedPayload); ok {
			d.runningAgents++
			d.activeCommits[p.CommitSHA]++
			d.removeQueued(p.CommitSHA)
			d.setAgentStatus(p.AgentName, "running", "", p.CommitSHA)
		}
	case ipc.MsgAgentCompleted:
		if p, ok := msg.Payload.(ipc.AgentCompletedPayload); ok {
			d.runningAgents--
			if d.runningAgents < 0 {
				d.runningAgents = 0
			}
			if p.CommitSHA != "" {
				d.activeCommits[p.CommitSHA]--
				if d.activeCommits[p.CommitSHA] <= 0 {
					delete(d.activeCommits, p.CommitSHA)
				}
			}
			status := "completed"
			if !p.Success {
				status = "error"
			}
			d.setAgentStatus(p.AgentName, status, p.Reasoning, "")
		}
	case ipc.MsgReportReady:
		if p, ok := msg.Payload.(ipc.ReportReadyPayload); ok {
			d.setAgentStatus(p.AgentName, "completed", p.Reasoning, "")
		}
	case ipc.MsgProposalReady:
		if p, ok := msg.Payload.(ipc.ProposalReadyPayload); ok {
			d.setAgentStatus(p.AgentName, "completed", p.Reasoning, "")
		}
	}
}

func (d *DashboardView) removeQueued(sha string) {
	for i, s := range d.queuedCommits {
		if s == sha {
			d.queuedCommits = append(d.queuedCommits[:i], d.queuedCommits[i+1:]...)
			return
		}
	}
}

func (d *DashboardView) setAgentStatus(name, status, msg, commitSHA string) {
	for i := range d.agents {
		if d.agents[i].Name == name {
			d.agents[i].Status = status
			d.agents[i].LastMsg = msg
			d.agents[i].CommitSHA = commitSHA
			d.rebuildItems()
			if d.viewing && d.selected == i {
				d.updateDetail()
			}
			return
		}
	}
	d.agents = append(d.agents, AgentStatus{Name: name, Status: status, LastMsg: msg, CommitSHA: commitSHA})
	d.rebuildItems()
}

func (d *DashboardView) rebuildItems() {
	items := make([]list.Item, len(d.agents))
	for i, a := range d.agents {
		items[i] = dashboardItem{name: a.Name, status: a.Status, commitSHA: a.CommitSHA}
	}
	d.list.SetItems(items)
}

// IsFiltering returns false; filtering is disabled on the dashboard.
func (d DashboardView) IsFiltering() bool {
	return false
}

// Update handles bubbletea messages.
func (d DashboardView) Update(msg tea.Msg) (DashboardView, tea.Cmd) {
	// Dimensions are handled by SetSize from the parent; skip WindowSizeMsg
	// to avoid the list overriding with full terminal dimensions.
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return d, nil
	}

	if d.viewing {
		if msg, ok := msg.(tea.KeyMsg); ok && msg.String() == "esc" {
			d.viewing = false
			return d, nil
		}
		var cmd tea.Cmd
		d.detail, cmd = d.detail.Update(msg)
		return d, cmd
	}

	if msg, ok := msg.(tea.KeyMsg); ok && msg.String() == "enter" {
		idx := d.list.Index()
		if idx >= 0 && idx < len(d.agents) {
			d.selected = idx
			d.viewing = true
			d.updateDetail()
			return d, nil
		}
	}

	var cmd tea.Cmd
	d.list, cmd = d.list.Update(msg)
	return d, cmd
}

func (d *DashboardView) updateDetail() {
	a := d.agents[d.selected]
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Agent: %s\n", a.Name))
	sb.WriteString(fmt.Sprintf("Status: %s %s\n\n", statusIcon(a.Status), a.Status))
	if a.LastMsg != "" {
		sb.WriteString("Last Message:\n")
		sb.WriteString(a.LastMsg)
	} else {
		sb.WriteString("No messages yet.")
	}
	d.detail.SetContent(sb.String())
	d.detail.GotoTop()
}

// pipelineStatus returns a summary string for the pipeline header.
func (d DashboardView) pipelineStatus() string {
	queued := len(d.queuedCommits)
	running := d.runningAgents
	if queued == 0 && running == 0 {
		return "Pipeline: idle"
	}
	var parts []string
	if queued > 0 {
		parts = append(parts, fmt.Sprintf("%d queued", queued))
	}
	if running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", running))
	}
	return "Pipeline: " + strings.Join(parts, " | ")
}

// View renders the dashboard.
func (d DashboardView) View() string {
	if d.viewing {
		footer := lipgloss.NewStyle().Foreground(lipgloss.Color("8")).
			Render("[esc] back  scroll: up/down")
		return d.detail.View() + "\n" + footer
	}
	header := lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true).
		Render(d.pipelineStatus())
	return header + "\n" + d.list.View()
}

func statusIcon(status string) string {
	switch status {
	case "running":
		return "*"
	case "completed":
		return "+"
	case "error":
		return "!"
	default:
		return "-"
	}
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func truncate(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > max {
		return s[:max-3] + "..."
	}
	return s
}
