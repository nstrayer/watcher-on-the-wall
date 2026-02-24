package tui

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/registry"
)

// RepoRowKind distinguishes repo headers from agent entries.
type RepoRowKind int

const (
	RowRepoHeader RepoRowKind = iota
	RowAgentEntry
)

// RepoAgent represents a single agent within a repo's merged config.
type RepoAgent struct {
	Name      string
	CanCommit config.CommitPolicy
	Enabled   bool
	IsGlobal  bool
}

// RepoInfo holds aggregated info about a registered repo.
type RepoInfo struct {
	Path      string
	Enabled   bool // registry enabled state
	Agents    []RepoAgent
	Collapsed bool
}

// RepoData is the full data model for the repos page.
type RepoData struct {
	Repos []RepoInfo
}

// RepoRow is one line in the flattened repo list.
type RepoRow struct {
	Kind  RepoRowKind
	Repo  *RepoInfo
	Agent *RepoAgent // nil for RowRepoHeader
}

// RepoView manages cursor, scrolling, and rendering for the repos page.
type RepoView struct {
	rows   []RepoRow
	cursor int
	offset int
	height int
	width  int
}

// SetSize updates the viewport dimensions.
func (rv *RepoView) SetSize(w, h int) {
	rv.width = w
	rv.height = h
	rv.clampViewport()
}

// Rebuild regenerates the flat rows from RepoData, preserving cursor position.
func (rv *RepoView) Rebuild(data *RepoData) {
	oldIdentity := rv.cursorIdentity()
	rv.rows = flattenRepos(data)

	if oldIdentity == "" {
		rv.cursor = 0
		rv.offset = 0
		rv.clampViewport()
		return
	}

	// Try to find the same row again.
	for i, row := range rv.rows {
		if repoRowIdentity(row) == oldIdentity {
			rv.cursor = i
			rv.clampViewport()
			return
		}
	}
	// Fallback: clamp cursor.
	if rv.cursor >= len(rv.rows) {
		rv.cursor = len(rv.rows) - 1
	}
	if rv.cursor < 0 {
		rv.cursor = 0
	}
	rv.clampViewport()
}

// MoveUp moves the cursor up one row.
func (rv *RepoView) MoveUp() {
	if rv.cursor > 0 {
		rv.cursor--
		rv.clampViewport()
	}
}

// MoveDown moves the cursor down one row.
func (rv *RepoView) MoveDown() {
	if rv.cursor < len(rv.rows)-1 {
		rv.cursor++
		rv.clampViewport()
	}
}

// PageUp moves up by approximately one page.
func (rv *RepoView) PageUp() {
	rv.cursor -= rv.height
	if rv.cursor < 0 {
		rv.cursor = 0
	}
	rv.clampViewport()
}

// PageDown moves down by approximately one page.
func (rv *RepoView) PageDown() {
	rv.cursor += rv.height
	if rv.cursor >= len(rv.rows) {
		rv.cursor = len(rv.rows) - 1
	}
	if rv.cursor < 0 {
		rv.cursor = 0
	}
	rv.clampViewport()
}

// ToggleCollapse toggles the collapsed state of the repo header at the cursor.
func (rv *RepoView) ToggleCollapse() {
	if rv.cursor < 0 || rv.cursor >= len(rv.rows) {
		return
	}
	row := rv.rows[rv.cursor]
	if row.Kind == RowRepoHeader {
		row.Repo.Collapsed = !row.Repo.Collapsed
	}
}

// CursorRepo returns the RepoInfo at the cursor (whether on header or agent row).
func (rv *RepoView) CursorRepo() *RepoInfo {
	if rv.cursor < 0 || rv.cursor >= len(rv.rows) {
		return nil
	}
	return rv.rows[rv.cursor].Repo
}

// CursorAgent returns the RepoInfo and RepoAgent at the cursor, if on an agent row.
func (rv *RepoView) CursorAgent() (*RepoInfo, *RepoAgent) {
	if rv.cursor < 0 || rv.cursor >= len(rv.rows) {
		return nil, nil
	}
	row := rv.rows[rv.cursor]
	if row.Kind != RowAgentEntry {
		return row.Repo, nil
	}
	return row.Repo, row.Agent
}

// View renders the visible portion of the repo list.
func (rv *RepoView) View() string {
	if len(rv.rows) == 0 {
		return rv.emptyView()
	}

	var lines []string
	end := rv.offset + rv.height
	if end > len(rv.rows) {
		end = len(rv.rows)
	}

	for i := rv.offset; i < end; i++ {
		row := rv.rows[i]
		switch row.Kind {
		case RowRepoHeader:
			lines = append(lines, rv.renderRepoHeader(row.Repo, i == rv.cursor))
		case RowAgentEntry:
			lines = append(lines, rv.renderAgentRow(row.Agent, i == rv.cursor))
		}
	}

	// Pad remaining height.
	for len(lines) < rv.height {
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n")
}

func (rv *RepoView) renderRepoHeader(repo *RepoInfo, selected bool) string {
	name := filepath.Base(repo.Path)
	agentCount := len(repo.Agents)
	arrow := "v"
	if repo.Collapsed {
		arrow = ">"
	}

	text := fmt.Sprintf("-- %s %s (%d agents) ", arrow, name, agentCount)
	pad := rv.width - lipgloss.Width(text)
	if pad > 0 {
		text += strings.Repeat("-", pad)
	}

	if selected {
		return styleCursor.Render(text)
	}
	return styleCommitHeader.Render(text)
}

func (rv *RepoView) renderAgentRow(agent *RepoAgent, selected bool) string {
	icon := "+"
	enabledLabel := "enabled"
	if !agent.Enabled {
		icon = "-"
		enabledLabel = "disabled"
	}

	source := "custom"
	if agent.IsGlobal {
		source = "global"
	}

	line := fmt.Sprintf("  %s %-20s %-8s %-8s %s", icon, agent.Name, agent.CanCommit, source, enabledLabel)

	// Truncate to width.
	if rv.width > 0 && lipgloss.Width(line) > rv.width {
		line = line[:rv.width]
	}
	// Pad to width for consistent highlighting.
	if rv.width > 0 {
		pad := rv.width - lipgloss.Width(line)
		if pad > 0 {
			line += strings.Repeat(" ", pad)
		}
	}

	if selected {
		return styleCursor.Render(line)
	}
	if agent.Enabled {
		return styleAgentEnabled.Render(line)
	}
	return styleAgentDisabled.Render(line)
}

func (rv *RepoView) emptyView() string {
	if rv.height <= 0 {
		return ""
	}
	msg := styleEmpty.Render("No repos registered. Run 'watcher init' in a repo.")
	pad := rv.height / 2
	lines := make([]string, 0, rv.height)
	for i := 0; i < pad; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, msg)
	for len(lines) < rv.height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (rv *RepoView) clampViewport() {
	if rv.height <= 0 {
		return
	}
	if rv.cursor < rv.offset {
		rv.offset = rv.cursor
	}
	if rv.cursor >= rv.offset+rv.height {
		rv.offset = rv.cursor - rv.height + 1
	}
	maxOffset := len(rv.rows) - rv.height
	if maxOffset < 0 {
		maxOffset = 0
	}
	if rv.offset > maxOffset {
		rv.offset = maxOffset
	}
	if rv.offset < 0 {
		rv.offset = 0
	}
}

func (rv *RepoView) cursorIdentity() string {
	if rv.cursor < 0 || rv.cursor >= len(rv.rows) {
		return ""
	}
	return repoRowIdentity(rv.rows[rv.cursor])
}

func repoRowIdentity(row RepoRow) string {
	switch row.Kind {
	case RowRepoHeader:
		return "repo:" + row.Repo.Path
	case RowAgentEntry:
		return "agent:" + row.Repo.Path + ":" + row.Agent.Name
	}
	return ""
}

// flattenRepos converts RepoData into a flat row list respecting collapsed state.
func flattenRepos(data *RepoData) []RepoRow {
	if data == nil {
		return nil
	}
	var rows []RepoRow
	for i := range data.Repos {
		repo := &data.Repos[i]
		rows = append(rows, RepoRow{Kind: RowRepoHeader, Repo: repo})
		if !repo.Collapsed {
			for j := range repo.Agents {
				rows = append(rows, RepoRow{Kind: RowAgentEntry, Repo: repo, Agent: &repo.Agents[j]})
			}
		}
	}
	return rows
}

// LoadRepoData reads registry + global config + per-repo overrides and builds
// the merged agent list with IsGlobal flags.
func LoadRepoData() (*RepoData, error) {
	reg, err := registry.Load()
	if err != nil {
		return nil, fmt.Errorf("loading registry: %w", err)
	}

	global, err := config.LoadGlobal()
	if err != nil {
		// If no global config, just show repos with no agents.
		global = &config.Config{}
	}

	globalNames := make(map[string]bool, len(global.Agents))
	for _, a := range global.Agents {
		globalNames[a.Name] = true
	}

	var repos []RepoInfo
	for _, entry := range reg.Repos {
		override, err := config.LoadRepoOverride(entry.Path)
		if err != nil {
			log.Printf("LoadRepoData: bad override for %s: %v", entry.Path, err)
			override = nil // treat as no override, keep repo visible
		}

		// Build a map of override agents for quick lookup.
		overrideMap := make(map[string]*config.Agent)
		if override != nil {
			for i := range override.Agents {
				overrideMap[override.Agents[i].Name] = &override.Agents[i]
			}
		}

		var agents []RepoAgent

		// Start with global agents.
		for _, ga := range global.Agents {
			ra := RepoAgent{
				Name:      ga.Name,
				CanCommit: ga.CanCommit,
				Enabled:   true,
				IsGlobal:  true,
			}

			// Check if override disables this agent.
			if ov, ok := overrideMap[ga.Name]; ok {
				if ov.Enabled != nil && !*ov.Enabled {
					ra.Enabled = false
				}
				// If override has a different can_commit, use it.
				if ov.CanCommit != "" {
					ra.CanCommit = ov.CanCommit
				}
			}
			agents = append(agents, ra)
		}

		// Add custom (non-global) agents from override.
		if override != nil {
			for _, oa := range override.Agents {
				if globalNames[oa.Name] {
					continue // already handled above
				}
				enabled := true
				if oa.Enabled != nil && !*oa.Enabled {
					enabled = false
				}
				agents = append(agents, RepoAgent{
					Name:      oa.Name,
					CanCommit: oa.CanCommit,
					Enabled:   enabled,
					IsGlobal:  false,
				})
			}
		}

		repos = append(repos, RepoInfo{
			Path:    entry.Path,
			Enabled: entry.Enabled,
			Agents:  agents,
		})
	}

	return &RepoData{Repos: repos}, nil
}
