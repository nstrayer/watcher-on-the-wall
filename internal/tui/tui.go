package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/tui/views"
)

// Tab identifies a TUI tab.
type Tab int

const (
	TabDashboard Tab = iota
	TabReview
	TabLogs
)

var tabNames = []string{"Dashboard", "Review", "Logs"}

// IPCMsg wraps an IPC message for the bubbletea event loop.
type IPCMsg ipc.Message

// Model is the top-level bubbletea model.
type Model struct {
	client    *ipc.Client
	tab       Tab
	dashboard views.DashboardView
	review    views.ReviewView
	logs      views.LogsView
	width     int
	height    int
	err       error
}

// New creates a new TUI model connected to the daemon.
func New(client *ipc.Client, agentNames []string) Model {
	dash := views.NewDashboardView()
	dash.SetAgents(agentNames)

	return Model{
		client:    client,
		tab:       TabDashboard,
		dashboard: dash,
		review:    views.NewReviewView(),
		logs:      views.NewLogsView(),
	}
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		requestHistory(m.client),
		listenForIPC(m.client),
	)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		}
		if !m.isChildFiltering() {
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "tab":
				m.tab = (m.tab + 1) % 3
				return m, nil
			case "1":
				m.tab = TabDashboard
				return m, nil
			case "2":
				m.tab = TabReview
				return m, nil
			case "3":
				m.tab = TabLogs
				return m, nil
			}
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		contentHeight := m.height - 3 // tab bar
		m.dashboard.SetSize(m.width, contentHeight)
		m.review.SetSize(m.width, contentHeight)
		m.logs.SetSize(m.width, contentHeight)

	case IPCMsg:
		ipcMsg := ipc.Message(msg)
		m.dashboard.HandleMessage(ipcMsg)

		if ipcMsg.Type == ipc.MsgProposalReady {
			if p, ok := ipcMsg.Payload.(ipc.ProposalReadyPayload); ok {
				m.review.AddProposal(p)
			}
		}

		// Populate from history response.
		if ipcMsg.Type == ipc.MsgHistoryResponse {
			if h, ok := ipcMsg.Payload.(ipc.HistoryResponsePayload); ok {
				for _, p := range h.Proposals {
					m.review.AddProposal(ipc.ProposalReadyPayload{
						ID:        p.ID,
						AgentName: p.AgentName,
						CommitSHA: p.CommitSHA,
						Reasoning: p.Reasoning,
						Diff:      p.Diff,
						CreatedAt: p.CreatedAt,
					})
				}
				for _, r := range h.Runs {
					m.logs.AddEntry(r.AgentName, fmt.Sprintf("[%s] %s", r.Status, r.Reasoning))
				}
			}
		}

		// Add to logs (skip history responses to avoid duplication).
		if ipcMsg.Type != ipc.MsgHistoryResponse {
			m.logs.AddEntry(payloadAgentName(ipcMsg), fmt.Sprintf("[%s] %s", ipcMsg.Type, payloadSummary(ipcMsg)))
		}

		// Continue listening.
		cmds = append(cmds, listenForIPC(m.client))
	}

	// Route to active tab.
	switch m.tab {
	case TabDashboard:
		var cmd tea.Cmd
		m.dashboard, cmd = m.dashboard.Update(msg)
		cmds = append(cmds, cmd)
	case TabReview:
		var cmd tea.Cmd
		m.review, cmd = m.review.Update(msg)
		cmds = append(cmds, cmd)

		// Check for review actions.
		if action := m.review.ConsumeAction(); action != nil {
			cmds = append(cmds, sendReviewAction(m.client, action))
		}
	case TabLogs:
		var cmd tea.Cmd
		m.logs, cmd = m.logs.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

// View implements tea.Model.
func (m Model) View() string {
	tabBar := renderTabBar(m.tab, m.width, m.review.PendingCount())

	var content string
	switch m.tab {
	case TabDashboard:
		content = m.dashboard.View()
	case TabReview:
		content = m.review.View()
	case TabLogs:
		content = m.logs.View()
	}

	return tabBar + "\n" + content
}

func renderTabBar(active Tab, width, pendingReviews int) string {
	activeStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("15")).
		Background(lipgloss.Color("4")).
		Padding(0, 2)

	inactiveStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("8")).
		Padding(0, 2)

	var tabs []string
	for i, name := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if Tab(i) == TabReview && pendingReviews > 0 {
			label = fmt.Sprintf("%d %s (%d)", i+1, name, pendingReviews)
		}
		if Tab(i) == active {
			tabs = append(tabs, activeStyle.Render(label))
		} else {
			tabs = append(tabs, inactiveStyle.Render(label))
		}
	}

	return lipgloss.JoinHorizontal(lipgloss.Top, tabs...)
}

// isChildFiltering returns true when the active tab's list is in filtering mode.
// Used to suppress tab-switch and quit keys so they reach the filter input.
func (m Model) isChildFiltering() bool {
	switch m.tab {
	case TabDashboard:
		return m.dashboard.IsFiltering()
	case TabReview:
		return m.review.IsFiltering()
	case TabLogs:
		return m.logs.IsFiltering()
	}
	return false
}

// requestHistory sends a history request to the daemon on connect.
func requestHistory(client *ipc.Client) tea.Cmd {
	return func() tea.Msg {
		client.Send(ipc.Message{Type: ipc.MsgHistoryRequest})
		return nil
	}
}

// listenForIPC returns a command that waits for the next IPC message.
func listenForIPC(client *ipc.Client) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-client.Incoming()
		if !ok {
			return nil
		}
		return IPCMsg(msg)
	}
}

// sendReviewAction sends an approve/reject to the daemon.
func sendReviewAction(client *ipc.Client, action *views.ReviewResult) tea.Cmd {
	return func() tea.Msg {
		var msgType ipc.MessageType
		switch action.Action {
		case views.ReviewApprove:
			msgType = ipc.MsgApproveProposal
		case views.ReviewReject:
			msgType = ipc.MsgRejectProposal
		default:
			return nil // skip = no-op for now
		}

		client.Send(ipc.Message{
			Type: msgType,
			Payload: ipc.ProposalActionPayload{
				ID: action.ProposalID,
			},
		})
		return nil
	}
}

func payloadAgentName(msg ipc.Message) string {
	switch p := msg.Payload.(type) {
	case ipc.CommitDetectedPayload:
		return "watcher"
	case ipc.AgentStartedPayload:
		return p.AgentName
	case ipc.AgentCompletedPayload:
		return p.AgentName
	case ipc.ProposalReadyPayload:
		return p.AgentName
	case ipc.ReportReadyPayload:
		return p.AgentName
	default:
		return "system"
	}
}

func payloadSummary(msg ipc.Message) string {
	switch p := msg.Payload.(type) {
	case ipc.CommitDetectedPayload:
		sha := p.CommitSHA
		if len(sha) > 8 {
			sha = sha[:8]
		}
		return "commit " + sha + " on " + p.Branch
	case ipc.AgentStartedPayload:
		return "started on " + p.CommitSHA
	case ipc.AgentCompletedPayload:
		return p.Reasoning
	case ipc.ProposalReadyPayload:
		return p.Reasoning
	case ipc.ReportReadyPayload:
		return p.Reasoning
	default:
		return ""
	}
}

// Run starts the TUI application.
func Run(client *ipc.Client, agentNames []string) error {
	model := New(client, agentNames)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
