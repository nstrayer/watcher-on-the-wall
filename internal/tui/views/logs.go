package views

import (
	"fmt"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// LogEntry represents a single log line.
type LogEntry struct {
	AgentName string
	Text      string
}

// logItem implements list.DefaultItem for the logs list.
type logItem struct {
	agent string
	text  string
}

func (i logItem) Title() string       { return i.agent }
func (i logItem) Description() string { return truncate(i.text, 80) }
func (i logItem) FilterValue() string { return i.agent }

// LogsView is a navigable, filterable log viewer.
type LogsView struct {
	list     list.Model
	detail   viewport.Model
	viewing  bool
	viewItem logItem
	width    int
	height   int
}

// NewLogsView creates a new logs view.
func NewLogsView() LogsView {
	delegate := list.NewDefaultDelegate()
	l := list.New(nil, delegate, 0, 0)
	l.SetShowTitle(false)
	l.DisableQuitKeybindings()
	l.SetStatusBarItemName("entry", "entries")
	l.SetShowHelp(false)

	return LogsView{list: l}
}

// SetSize updates the view dimensions.
func (l *LogsView) SetSize(w, h int) {
	l.width = w
	l.height = h
	l.list.SetSize(w, h)
	l.detail.Width = w
	l.detail.Height = h - 1
}

// AddEntry adds a log entry.
func (l *LogsView) AddEntry(agent, text string) {
	l.list.InsertItem(len(l.list.Items()), logItem{agent: agent, text: text})

	if len(l.list.Items()) > 1000 {
		items := l.list.Items()
		l.list.SetItems(items[len(items)-1000:])
	}
}

// IsFiltering returns true when the user is actively typing in the filter input.
func (l LogsView) IsFiltering() bool {
	return l.list.FilterState() == list.Filtering
}

// Update handles bubbletea messages.
func (l LogsView) Update(msg tea.Msg) (LogsView, tea.Cmd) {
	// Dimensions are handled by SetSize from the parent.
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return l, nil
	}

	if l.viewing {
		if msg, ok := msg.(tea.KeyMsg); ok && msg.String() == "esc" {
			l.viewing = false
			return l, nil
		}
		var cmd tea.Cmd
		l.detail, cmd = l.detail.Update(msg)
		return l, cmd
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		if l.list.FilterState() != list.Filtering && msg.String() == "enter" {
			if item := l.list.SelectedItem(); item != nil {
				l.viewItem = item.(logItem)
				l.viewing = true
				l.updateDetail()
				return l, nil
			}
		}
	}

	var cmd tea.Cmd
	l.list, cmd = l.list.Update(msg)
	return l, cmd
}

func (l *LogsView) updateDetail() {
	content := fmt.Sprintf("[%s] %s", l.viewItem.agent, l.viewItem.text)
	l.detail.SetContent(content)
	l.detail.GotoTop()
}

// View renders the logs view.
func (l LogsView) View() string {
	if l.viewing {
		footer := lipgloss.NewStyle().Foreground(lipgloss.Color("8")).
			Render("[esc] back  scroll: up/down")
		return l.detail.View() + "\n" + footer
	}
	return l.list.View()
}
