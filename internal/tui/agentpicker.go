package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/nstrayer/watcher-on-the-wall/internal/config"
)

// AgentPicker is a modal overlay for selecting a global agent to add to a repo.
type AgentPicker struct {
	visible  bool
	repoPath string
	agents   []config.Agent
	cursor   int
	width    int
	height   int
}

// Show opens the agent picker for the given repo, showing only global agents
// not already enabled for this repo.
func (ap *AgentPicker) Show(repoPath string, available []config.Agent) {
	ap.visible = true
	ap.repoPath = repoPath
	ap.agents = available
	ap.cursor = 0
}

// Hide closes the picker.
func (ap *AgentPicker) Hide() {
	ap.visible = false
	ap.agents = nil
	ap.cursor = 0
}

// SetSize updates the picker dimensions.
func (ap *AgentPicker) SetSize(w, h int) {
	ap.width = w
	ap.height = h
}

// SelectedAgent returns the agent at the cursor, or nil if none.
func (ap *AgentPicker) SelectedAgent() *config.Agent {
	if ap.cursor >= 0 && ap.cursor < len(ap.agents) {
		return &ap.agents[ap.cursor]
	}
	return nil
}

// Update handles key events within the picker.
// Returns the selected agent on Enter, or nil.
func (ap *AgentPicker) Update(msg tea.Msg) (*config.Agent, tea.Cmd) {
	if !ap.visible {
		return nil, nil
	}

	if msg, ok := msg.(tea.KeyMsg); ok {
		switch msg.String() {
		case "esc", "q":
			ap.Hide()
			return nil, nil
		case "up", "k":
			if ap.cursor > 0 {
				ap.cursor--
			}
			return nil, nil
		case "down", "j":
			if ap.cursor < len(ap.agents)-1 {
				ap.cursor++
			}
			return nil, nil
		case "enter":
			agent := ap.SelectedAgent()
			ap.Hide()
			return agent, nil
		}
	}
	return nil, nil
}

// View renders the picker overlay.
func (ap *AgentPicker) View() string {
	if !ap.visible {
		return ""
	}

	var sb strings.Builder

	title := fmt.Sprintf("Add agent to %s", ap.repoPath)
	sb.WriteString(styleDetailHeader.Render(title) + "\n")
	sb.WriteString(strings.Repeat("-", min(len(title)+4, ap.width)) + "\n")

	if len(ap.agents) == 0 {
		sb.WriteString(styleEmpty.Render("No additional global agents available.") + "\n")
		sb.WriteString("\n")
		sb.WriteString(styleDetailFooter.Render("[esc] back"))
		return ap.padToHeight(sb.String())
	}

	for i, agent := range ap.agents {
		line := fmt.Sprintf("  %-20s %s", agent.Name, agent.CanCommit)

		// Pad to width.
		if ap.width > 0 {
			pad := ap.width - lipgloss.Width(line)
			if pad > 0 {
				line += strings.Repeat(" ", pad)
			}
		}

		if i == ap.cursor {
			sb.WriteString(styleCursor.Render(line) + "\n")
		} else {
			sb.WriteString(styleAgentEnabled.Render(line) + "\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(styleDetailFooter.Render("[Enter] add  [esc] back"))

	return ap.padToHeight(sb.String())
}

func (ap *AgentPicker) padToHeight(content string) string {
	lines := strings.Split(content, "\n")
	for len(lines) < ap.height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
