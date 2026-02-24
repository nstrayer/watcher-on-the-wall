package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/nstrayer/watcher-on-the-wall/internal/ipc"
)

// IPCMsg wraps an IPC message for the bubbletea event loop.
type IPCMsg ipc.Message

// Model is the top-level bubbletea model.
type Model struct {
	client     *ipc.Client
	tree       *Tree
	treeView   TreeView
	detail     DetailOverlay
	filter     FilterState
	statusBar  StatusBar
	bellOn     bool
	action     *Action
	width      int
	height     int
	repos      []string // sorted unique repo paths
	repoIndex  int      // -1 = All, 0..len(repos)-1 = specific repo
	repoFilter string   // "" = All, otherwise full repo path
}

// New creates a new TUI model connected to the daemon.
func New(client *ipc.Client, bellOn bool) Model {
	return Model{
		client:    client,
		tree:      NewTree(),
		treeView:  NewTreeView(),
		filter:    NewFilterState(),
		bellOn:    bellOn,
		repoIndex: -1, // "All" by default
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
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.distributeSize()

	case tea.KeyMsg:
		// ctrl+c always quits.
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		// Route keys by active mode.
		if m.filter.Active {
			wasActive := m.filter.Active
			changed, cmd := m.filter.Update(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			if changed {
				m.treeView.Rebuild(m.tree, m.filter.Text, m.repoFilter)
			}
			// Reclaim the filter row when deactivated.
			if wasActive && !m.filter.Active {
				m.distributeSize()
			}
			return m, tea.Batch(cmds...)
		}

		if m.detail.visible {
			action, cmd := m.detail.Update(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			if action != nil {
				m.action = action
			}
		} else {
			cmd := m.handleTreeKeys(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}

	case IPCMsg:
		cmd := m.handleIPC(ipc.Message(msg))
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	// If an action was produced, send it to the daemon.
	if m.action != nil {
		cmds = append(cmds, sendAction(m.client, m.action))
		m.tree.RemoveProposal(m.action.ProposalID)
		m.action = nil
		m.refreshAfterData()
	}

	return m, tea.Batch(cmds...)
}

// View implements tea.Model.
func (m Model) View() string {
	if m.detail.visible {
		return m.detail.View() + "\n" + m.statusBar.View()
	}

	var sections []string
	if m.filter.Active {
		sections = append(sections, m.filter.View())
	}
	sections = append(sections, m.treeView.View())
	sections = append(sections, m.statusBar.View())
	return strings.Join(sections, "\n")
}

func (m *Model) distributeSize() {
	m.statusBar.SetWidth(m.width)

	// Content height = total - 1 (status bar) - 1 if filter active.
	contentHeight := m.height - 1
	if m.filter.Active {
		contentHeight--
	}
	if contentHeight < 0 {
		contentHeight = 0
	}

	m.treeView.SetSize(m.width, contentHeight)
	m.detail.SetSize(m.width, contentHeight)
}

func (m *Model) handleTreeKeys(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "/":
		m.filter.Activate()
		m.distributeSize()
		return nil
	case "enter":
		if run := m.treeView.CursorRun(); run != nil {
			m.detail.Show(run)
		}
		return nil
	case "a":
		if run := m.treeView.CursorRun(); run != nil && run.ProposalID != "" {
			m.action = &Action{Type: ActionApprove, ProposalID: run.ProposalID}
		}
		return nil
	case "r":
		if run := m.treeView.CursorRun(); run != nil && run.ProposalID != "" {
			m.action = &Action{Type: ActionReject, ProposalID: run.ProposalID}
		}
		return nil
	case "tab":
		m.cycleRepo(1)
		return nil
	case "shift+tab":
		m.cycleRepo(-1)
		return nil
	case "up", "k":
		m.treeView.MoveUp()
		return nil
	case "down", "j":
		m.treeView.MoveDown()
		return nil
	case "pgup":
		m.treeView.PageUp()
		return nil
	case "pgdown":
		m.treeView.PageDown()
		return nil
	}
	return nil
}

func (m *Model) handleIPC(msg ipc.Message) tea.Cmd {
	var cmds []tea.Cmd
	gotProposal := false

	switch msg.Type {
	case ipc.MsgCommitDetected:
		if p, ok := msg.Payload.(ipc.CommitDetectedPayload); ok {
			m.tree.AddCommit(p.RepoPath, p.CommitSHA, p.Branch, p.DetectedAt)
		}

	case ipc.MsgAgentStarted:
		if p, ok := msg.Payload.(ipc.AgentStartedPayload); ok {
			m.tree.EnsureCommit(p.RepoPath, p.CommitSHA)
			m.tree.AddOrUpdateRun(p.RepoPath, p.CommitSHA, p.AgentName, StatusRunning,
				"", "", p.StartedAt, time.Time{})
		}

	case ipc.MsgAgentCompleted:
		if p, ok := msg.Payload.(ipc.AgentCompletedPayload); ok {
			status := StatusCompleted
			errMsg := ""
			if !p.Success {
				status = StatusError
				errMsg = p.Error
			}
			m.tree.AddOrUpdateRun(p.RepoPath, p.CommitSHA, p.AgentName, status,
				p.Reasoning, errMsg, time.Time{}, p.EndedAt)
		}

	case ipc.MsgProposalReady:
		if p, ok := msg.Payload.(ipc.ProposalReadyPayload); ok {
			m.tree.SetProposal(p.RepoPath, p.CommitSHA, p.AgentName, p.ID, p.Diff, p.Reasoning)
			gotProposal = true
		}

	case ipc.MsgReportReady:
		if p, ok := msg.Payload.(ipc.ReportReadyPayload); ok {
			m.tree.AddOrUpdateRun(p.RepoPath, p.CommitSHA, p.AgentName, StatusCompleted,
				p.Reasoning, "", time.Time{}, p.CreatedAt)
		}

	case ipc.MsgHistoryResponse:
		if h, ok := msg.Payload.(ipc.HistoryResponsePayload); ok {
			m.handleHistory(h)
		}
	}

	m.refreshAfterData()

	// Bell on new proposal.
	if gotProposal && m.bellOn {
		cmds = append(cmds, tea.Println("\a"))
	}

	// Continue listening.
	cmds = append(cmds, listenForIPC(m.client))
	return tea.Batch(cmds...)
}

func (m *Model) handleHistory(h ipc.HistoryResponsePayload) {
	for _, r := range h.Runs {
		status := StatusCompleted
		errMsg := ""
		switch r.Status {
		case "running":
			status = StatusRunning
		case "error", "failed":
			status = StatusError
			errMsg = r.Error
		}
		m.tree.AddOrUpdateRun(r.RepoPath, r.CommitSHA, r.AgentName, status,
			r.Reasoning, errMsg, r.StartedAt, r.EndedAt)
	}
	for _, p := range h.Proposals {
		if p.Status == "pending" {
			m.tree.SetProposal(p.RepoPath, p.CommitSHA, p.AgentName, p.ID, p.Diff, p.Reasoning)
		} else {
			m.tree.AddOrUpdateRun(p.RepoPath, p.CommitSHA, p.AgentName, StatusCompleted,
				p.Reasoning, "", p.CreatedAt, time.Time{})
		}
	}
}

func (m *Model) refreshAfterData() {
	m.repos = m.tree.Repos()
	// Clamp repoIndex if repos list shrank.
	if m.repoIndex >= len(m.repos) {
		m.repoIndex = -1
		m.repoFilter = ""
	}
	m.statusBar.Update(m.tree)
	m.statusBar.SetRepoFilter(m.repoFilter)
	m.treeView.Rebuild(m.tree, m.filter.Text, m.repoFilter)
	m.detail.Refresh()
}

// cycleRepo advances the repo filter by delta (-1 or +1).
// Order: All (-1 index) -> repos[0] -> repos[1] -> ... -> All
func (m *Model) cycleRepo(delta int) {
	m.repos = m.tree.Repos()
	if len(m.repos) == 0 {
		return
	}
	// total positions = len(repos) + 1 (for "All")
	total := len(m.repos) + 1
	// repoIndex is -1 for All, 0..n-1 for specific repos.
	// Map to 0-based: All=0, repos[0]=1, etc.
	pos := m.repoIndex + 1
	pos = (pos + delta + total) % total
	m.repoIndex = pos - 1

	if m.repoIndex < 0 {
		m.repoFilter = ""
	} else {
		m.repoFilter = m.repos[m.repoIndex]
	}
	m.statusBar.SetRepoFilter(m.repoFilter)
	m.treeView.Rebuild(m.tree, m.filter.Text, m.repoFilter)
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

// sendAction sends an approve/reject to the daemon.
func sendAction(client *ipc.Client, action *Action) tea.Cmd {
	return func() tea.Msg {
		var msgType ipc.MessageType
		switch action.Type {
		case ActionApprove:
			msgType = ipc.MsgApproveProposal
		case ActionReject:
			msgType = ipc.MsgRejectProposal
		default:
			return nil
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

// Run starts the TUI application.
func Run(client *ipc.Client, bellOn bool) error {
	model := New(client, bellOn)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
