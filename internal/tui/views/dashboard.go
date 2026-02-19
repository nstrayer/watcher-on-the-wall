package views

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
)

// AgentStatus tracks the display state of a single agent.
type AgentStatus struct {
	Name      string
	Status    string // "idle", "running", "completed", "error"
	LastMsg   string
}

// DashboardView shows agent statuses and recent activity.
type DashboardView struct {
	agents   []AgentStatus
	activity []string
	width    int
	height   int
}

// NewDashboardView creates a new dashboard.
func NewDashboardView() DashboardView {
	return DashboardView{}
}

// SetSize updates the view dimensions.
func (d *DashboardView) SetSize(w, h int) {
	d.width = w
	d.height = h
}

// HandleMessage updates the dashboard based on an IPC message.
func (d *DashboardView) HandleMessage(msg ipc.Message) {
	switch msg.Type {
	case ipc.MsgAgentStarted:
		if p, ok := msg.Payload.(ipc.AgentStartedPayload); ok {
			d.setAgentStatus(p.AgentName, "running", "")
			d.addActivity(fmt.Sprintf("[started] %s on %s", p.AgentName, shortSHA(p.CommitSHA)))
		}
	case ipc.MsgAgentCompleted:
		if p, ok := msg.Payload.(ipc.AgentCompletedPayload); ok {
			status := "completed"
			if !p.Success {
				status = "error"
			}
			d.setAgentStatus(p.AgentName, status, p.Reasoning)
			d.addActivity(fmt.Sprintf("[%s] %s: %s", status, p.AgentName, truncate(p.Reasoning, 60)))
		}
	case ipc.MsgReportReady:
		if p, ok := msg.Payload.(ipc.ReportReadyPayload); ok {
			d.addActivity(fmt.Sprintf("[report] %s: %s", p.AgentName, truncate(p.Reasoning, 60)))
		}
	case ipc.MsgProposalReady:
		if p, ok := msg.Payload.(ipc.ProposalReadyPayload); ok {
			d.addActivity(fmt.Sprintf("[proposal] %s: %s", p.AgentName, truncate(p.Reasoning, 60)))
		}
	}
}

func (d *DashboardView) setAgentStatus(name, status, msg string) {
	for i := range d.agents {
		if d.agents[i].Name == name {
			d.agents[i].Status = status
			d.agents[i].LastMsg = msg
			return
		}
	}
	d.agents = append(d.agents, AgentStatus{Name: name, Status: status, LastMsg: msg})
}

func (d *DashboardView) addActivity(line string) {
	d.activity = append(d.activity, line)
	if len(d.activity) > 100 {
		d.activity = d.activity[len(d.activity)-100:]
	}
}

// SetAgents sets the initial agent list.
func (d *DashboardView) SetAgents(names []string) {
	d.agents = make([]AgentStatus, len(names))
	for i, name := range names {
		d.agents[i] = AgentStatus{Name: name, Status: "idle"}
	}
}

// Update handles bubbletea messages.
func (d DashboardView) Update(msg tea.Msg) (DashboardView, tea.Cmd) {
	return d, nil
}

// View renders the dashboard.
func (d DashboardView) View() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	agentStyle := lipgloss.NewStyle().PaddingLeft(2)
	activityStyle := lipgloss.NewStyle().PaddingLeft(2).Foreground(lipgloss.Color("8"))

	var sb strings.Builder

	sb.WriteString(titleStyle.Render("Agents"))
	sb.WriteString("\n\n")

	if len(d.agents) == 0 {
		sb.WriteString(agentStyle.Render("No agents configured."))
		sb.WriteString("\n")
	}
	for _, a := range d.agents {
		icon := statusIcon(a.Status)
		line := fmt.Sprintf("%s %-20s %s", icon, a.Name, a.Status)
		sb.WriteString(agentStyle.Render(line))
		sb.WriteString("\n")
	}

	sb.WriteString("\n")
	sb.WriteString(titleStyle.Render("Recent Activity"))
	sb.WriteString("\n\n")

	if len(d.activity) == 0 {
		sb.WriteString(activityStyle.Render("No recent activity."))
		sb.WriteString("\n")
	}

	// Show last N activity lines that fit.
	maxLines := d.height - len(d.agents) - 8
	if maxLines < 3 {
		maxLines = 3
	}
	start := 0
	if len(d.activity) > maxLines {
		start = len(d.activity) - maxLines
	}
	for _, line := range d.activity[start:] {
		sb.WriteString(activityStyle.Render(line))
		sb.WriteString("\n")
	}

	return sb.String()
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
