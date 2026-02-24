package tui

import "github.com/charmbracelet/lipgloss"

var (
	// Commit header row (dim, no background).
	styleCommitHeader = lipgloss.NewStyle().
				Foreground(lipgloss.Color("8")).
				Bold(true)

	// Run row styles by status.
	styleRunPending   = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	styleRunError     = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	styleRunRunning   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	styleRunCompleted = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	// Cursor highlight applied on top of the row style.
	styleCursor = lipgloss.NewStyle().
			Background(lipgloss.Color("8")).
			Foreground(lipgloss.Color("15"))

	// Tab bar (full-width top bar).
	styleTabBar = lipgloss.NewStyle().
			Foreground(lipgloss.Color("15")).
			Background(lipgloss.Color("8"))

	// Status bar (full-width bottom bar).
	styleStatusBar = lipgloss.NewStyle().
			Foreground(lipgloss.Color("15")).
			Background(lipgloss.Color("8"))

	// Detail overlay section headers.
	styleDetailHeader = lipgloss.NewStyle().
				Foreground(lipgloss.Color("14")).
				Bold(true)

	styleDetailFooter = lipgloss.NewStyle().
				Foreground(lipgloss.Color("8"))

	// Empty state.
	styleEmpty = lipgloss.NewStyle().
			Foreground(lipgloss.Color("8")).
			Italic(true)

	// Agent enabled/disabled on repos page.
	styleAgentEnabled  = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	styleAgentDisabled = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	// Page indicator for status bar.
	stylePageActive   = lipgloss.NewStyle().Bold(true)
	stylePageInactive = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	// Filter overlay section styles.
	styleFilterSectionActive = lipgloss.NewStyle().
					Bold(true).
					Foreground(lipgloss.Color("14"))
	styleFilterSectionInactive = lipgloss.NewStyle().
					Foreground(lipgloss.Color("8"))
)
