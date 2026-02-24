package tui

import (
	"log"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/ipc"
)

// IPCMsg wraps an IPC message for the bubbletea event loop.
type IPCMsg ipc.Message

// Model is the top-level bubbletea model.
type Model struct {
	client      *ipc.Client
	tree        *Tree
	treeView    TreeView
	detail      DetailOverlay
	filter      FilterState
	statusBar   StatusBar
	bellOn      bool
	action      *Action
	width       int
	height      int
	repos       []string // sorted unique repo paths
	repoIndex   int      // -1 = All, 0..len(repos)-1 = specific repo
	repoFilter  string   // "" = All, otherwise full repo path
	page        Page
	repoView    RepoView
	agentPicker AgentPicker
	repoData    *RepoData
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
		page:      PageRuns,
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

		// Page switching with 1/2 keys -- only when no overlay is active.
		if !m.filter.Active && !m.detail.visible && !m.agentPicker.visible {
			switch msg.String() {
			case "1":
				if m.page != PageRuns {
					m.page = PageRuns
					m.statusBar.SetPage(PageRuns)
				}
				return m, tea.Batch(cmds...)
			case "2":
				if m.page != PageRepos {
					m.page = PageRepos
					m.statusBar.SetPage(PageRepos)
					m.loadRepoData()
				}
				return m, tea.Batch(cmds...)
			}
		}

		// Route keys by page and active mode.
		switch m.page {
		case PageRuns:
			if m.filter.Active {
				wasActive := m.filter.Active
				changed, cmd := m.filter.Update(msg)
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				if changed {
					m.treeView.Rebuild(m.tree, m.filter.Text, m.repoFilter)
				}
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

		case PageRepos:
			if m.agentPicker.visible {
				agent, cmd := m.agentPicker.Update(msg)
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				if agent != nil {
					m.handleAddAgent(m.agentPicker.repoPath, *agent)
				}
			} else {
				cmd := m.handleRepoKeys(msg)
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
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
	tabBar := m.statusBar.TabBar()
	shortcuts := m.statusBar.View()

	switch m.page {
	case PageRepos:
		if m.agentPicker.visible {
			return tabBar + "\n" + m.agentPicker.View() + "\n" + shortcuts
		}
		return tabBar + "\n" + m.repoView.View() + "\n" + shortcuts

	default: // PageRuns
		if m.detail.visible {
			return tabBar + "\n" + m.detail.View() + "\n" + shortcuts
		}
		var sections []string
		sections = append(sections, tabBar)
		if m.filter.Active {
			sections = append(sections, m.filter.View())
		}
		sections = append(sections, m.treeView.View())
		sections = append(sections, shortcuts)
		return strings.Join(sections, "\n")
	}
}

func (m *Model) distributeSize() {
	m.statusBar.SetWidth(m.width)

	// Content height = total - 2 (tab bar + shortcut bar) - 1 if filter active.
	contentHeight := m.height - 2
	if m.filter.Active {
		contentHeight--
	}
	if contentHeight < 0 {
		contentHeight = 0
	}

	m.treeView.SetSize(m.width, contentHeight)
	m.detail.SetSize(m.width, contentHeight)
	m.repoView.SetSize(m.width, contentHeight)
	m.agentPicker.SetSize(m.width, contentHeight)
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

func (m *Model) handleRepoKeys(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "enter", " ":
		m.repoView.ToggleCollapse()
		if m.repoData != nil {
			m.repoView.Rebuild(m.repoData)
		}
		return nil
	case "e":
		m.toggleAgent()
		return nil
	case "a", "+":
		m.openAgentPicker()
		return nil
	case "d", "backspace":
		m.removeAgent()
		return nil
	case "up", "k":
		m.repoView.MoveUp()
		return nil
	case "down", "j":
		m.repoView.MoveDown()
		return nil
	case "pgup":
		m.repoView.PageUp()
		return nil
	case "pgdown":
		m.repoView.PageDown()
		return nil
	}
	return nil
}

// toggleAgent toggles the enabled/disabled state of the agent at the cursor.
func (m *Model) toggleAgent() {
	repo, agent := m.repoView.CursorAgent()
	if repo == nil || agent == nil {
		return
	}
	err := config.ToggleAgentInOverride(repo.Path, agent.Name, agent.Enabled, agent.IsGlobal)
	if err != nil {
		log.Printf("toggle agent: %v", err)
		return
	}
	m.notifyConfigReload(repo.Path)
	m.reloadRepoData()
}

// openAgentPicker opens the agent picker for the repo at the cursor.
func (m *Model) openAgentPicker() {
	repo := m.repoView.CursorRepo()
	if repo == nil {
		return
	}

	// Load global agents not already enabled for this repo.
	global, err := config.LoadGlobal()
	if err != nil {
		log.Printf("agent picker: %v", err)
		return
	}

	// Build set of already-present agent names (regardless of enabled state).
	present := make(map[string]bool, len(repo.Agents))
	for _, a := range repo.Agents {
		present[a.Name] = true
	}

	var available []config.Agent
	for _, ga := range global.Agents {
		if !present[ga.Name] {
			available = append(available, ga)
		}
	}

	m.agentPicker.Show(repo.Path, available)
}

// handleAddAgent adds the selected agent to the repo's override.
func (m *Model) handleAddAgent(repoPath string, agent config.Agent) {
	err := config.AddAgentToOverride(repoPath, agent)
	if err != nil {
		log.Printf("add agent: %v", err)
		return
	}
	m.notifyConfigReload(repoPath)
	m.reloadRepoData()
}

// removeAgent removes a custom agent from the repo's override.
func (m *Model) removeAgent() {
	repo, agent := m.repoView.CursorAgent()
	if repo == nil || agent == nil {
		return
	}
	if agent.IsGlobal {
		return // can only disable global agents, not remove
	}
	err := config.RemoveAgentFromOverride(repo.Path, agent.Name, agent.IsGlobal)
	if err != nil {
		log.Printf("remove agent: %v", err)
		return
	}
	m.notifyConfigReload(repo.Path)
	m.reloadRepoData()
}

// notifyConfigReload sends a config reload IPC message to the daemon.
func (m *Model) notifyConfigReload(repoPath string) {
	m.client.Send(ipc.Message{
		Type:    ipc.MsgConfigReload,
		Payload: ipc.ConfigReloadPayload{RepoPath: repoPath},
	})
}

// loadRepoData loads repo data from disk and rebuilds the repo view.
func (m *Model) loadRepoData() {
	data, err := LoadRepoData()
	if err != nil {
		log.Printf("load repo data: %v", err)
		return
	}
	m.repoData = data
	m.repoView.Rebuild(data)
}

// reloadRepoData reloads repo data and rebuilds the repo view in place.
func (m *Model) reloadRepoData() {
	data, err := LoadRepoData()
	if err != nil {
		log.Printf("reload repo data: %v", err)
		return
	}
	m.repoData = data
	m.repoView.Rebuild(data)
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

	case ipc.MsgConfigUpdated:
		// Daemon confirmed config reload. If on repos page, refresh.
		if m.page == PageRepos {
			m.reloadRepoData()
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
	// Runs arrive newest-first (ORDER BY id DESC). Iterate in reverse so
	// oldest commits are prepended first and newest end up at the top.
	for i := len(h.Runs) - 1; i >= 0; i-- {
		r := h.Runs[i]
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
	// Re-sync repoIndex to repoFilter after repo list changes.
	if m.repoFilter != "" {
		found := false
		for i, r := range m.repos {
			if r == m.repoFilter {
				m.repoIndex = i
				found = true
				break
			}
		}
		if !found {
			m.repoIndex = -1
			m.repoFilter = ""
		}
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
