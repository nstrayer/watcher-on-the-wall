package views

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// LogEntry represents a single log line.
type LogEntry struct {
	AgentName string
	Text      string
}

// LogsView is a scrollable, filterable log viewer.
type LogsView struct {
	entries  []LogEntry
	filter   string
	viewport viewport.Model
	width    int
	height   int
	ready    bool
}

// NewLogsView creates a new logs view.
func NewLogsView() LogsView {
	return LogsView{}
}

// SetSize updates the view dimensions.
func (l *LogsView) SetSize(w, h int) {
	l.width = w
	l.height = h
	if !l.ready && w > 0 && h > 4 {
		l.viewport = viewport.New(w, h-4)
		l.ready = true
	} else if l.ready {
		l.viewport.Width = w
		l.viewport.Height = h - 4
	}
	l.updateContent()
}

// AddEntry adds a log entry.
func (l *LogsView) AddEntry(agent, text string) {
	l.entries = append(l.entries, LogEntry{AgentName: agent, Text: text})
	if len(l.entries) > 1000 {
		l.entries = l.entries[len(l.entries)-1000:]
	}
	l.updateContent()
}

// SetFilter filters log entries by agent name. Empty string shows all.
func (l *LogsView) SetFilter(agent string) {
	l.filter = agent
	l.updateContent()
}

// Update handles bubbletea messages.
func (l LogsView) Update(msg tea.Msg) (LogsView, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !l.ready {
			l.viewport = viewport.New(msg.Width, msg.Height-4)
			l.ready = true
		} else {
			l.viewport.Width = msg.Width
			l.viewport.Height = msg.Height - 4
		}
		l.updateContent()
	case tea.KeyMsg:
		switch msg.String() {
		case "/":
			// Toggle filter -- for now cycle through agent names.
			l.filter = ""
			l.updateContent()
		}
	}

	var cmd tea.Cmd
	l.viewport, cmd = l.viewport.Update(msg)
	return l, cmd
}

func (l *LogsView) updateContent() {
	if !l.ready {
		return
	}

	var sb strings.Builder
	for _, e := range l.entries {
		if l.filter != "" && e.AgentName != l.filter {
			continue
		}
		sb.WriteString(fmt.Sprintf("[%s] %s\n", e.AgentName, e.Text))
	}

	content := sb.String()
	if content == "" {
		content = "No log entries."
	}
	l.viewport.SetContent(content)
	l.viewport.GotoBottom()
}

// View renders the logs view.
func (l LogsView) View() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	footerStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	var sb strings.Builder

	title := "Logs"
	if l.filter != "" {
		title = fmt.Sprintf("Logs (filter: %s)", l.filter)
	}
	sb.WriteString(titleStyle.Render(title))
	sb.WriteString("\n\n")

	if l.ready {
		sb.WriteString(l.viewport.View())
	} else {
		sb.WriteString("No log entries.")
	}

	sb.WriteString("\n")
	sb.WriteString(footerStyle.Render("[/] filter  scroll: up/down"))

	return sb.String()
}
