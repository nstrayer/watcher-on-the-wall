package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/nstrayer/watcher-on-the-wall/internal/config"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize watcher in the current repository",
	Long:  `Interactive setup wizard that generates a .watcher/config.yml file.`,
	RunE:  runInit,
}

func init() {
	rootCmd.AddCommand(initCmd)
}

// Preset agent configurations.
var presets = map[string]config.Agent{
	"docs-sync": {
		Name: "docs-sync",
		Prompt: `Check if code changes affect any documented behavior.
If docs are stale, update them to match the new code.`,
		ScanPrompt: `Audit all documentation against the current codebase.
Identify any docs that don't accurately reflect actual behavior
and update them.`,
		Backend:   "claude-code",
		CanEdit:   []string{"docs/**", "*.md"},
		CanCommit: config.CommitPolicyPrompt,
	},
	"changelog": {
		Name: "changelog",
		Prompt: `If this commit adds a feature or fixes a bug,
add an entry to CHANGELOG.md under the Unreleased section.`,
		Backend:   "claude-code",
		CanEdit:   []string{"CHANGELOG.md"},
		CanCommit: config.CommitPolicyTrue,
	},
	"security-review": {
		Name: "security-review",
		Prompt: `Review this diff for common security issues:
SQL injection, XSS, hardcoded secrets, etc.
Report findings but do not modify any files.`,
		Backend:   "claude-code",
		CanEdit:   []string{},
		CanCommit: config.CommitPolicyFalse,
	},
	"claude-notes": {
		Name: "claude-notes",
		Prompt: `Review the diff and identify information worth preserving for
future development sessions -- architectural decisions, non-obvious
patterns, conventions, important gotchas, or key API contracts.

Record notes in thoughts/agent-notes/ using descriptive filenames
grouped by topic (e.g. config-system.md, ipc-protocol.md).
Update or consolidate existing notes when the diff changes documented
behavior rather than appending duplicate information.
Keep notes concise and factual. Skip commits that are trivial or
self-explanatory.

If CLAUDE.md does not already mention thoughts/agent-notes/, add a
brief pointer so future sessions know where to find these notes.`,
		Backend:   "claude-code",
		CanEdit:   []string{"thoughts/agent-notes/**", "CLAUDE.md"},
		CanCommit: config.CommitPolicyTrue,
	},
}

// presetOrder defines a stable display order for agent selection.
var presetOrder = []string{"docs-sync", "changelog", "security-review", "claude-notes"}

// presetLabels maps preset keys to human-readable descriptions.
var presetLabels = map[string]string{
	"docs-sync":       "Docs sync     - Keep documentation up to date with code changes",
	"changelog":       "Changelog     - Automatically maintain CHANGELOG.md",
	"security-review": "Security      - Review diffs for common security issues",
	"claude-notes":    "Claude notes  - Maintain agent-readable notes about the codebase",
}

func runInit(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	cfgPath := filepath.Join(repoRoot, config.DefaultConfigPath)
	if _, err := os.Stat(cfgPath); err == nil {
		var overwrite bool
		form := huh.NewForm(huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("Config already exists at %s. Overwrite?", cfgPath)).
				Affirmative("Yes").
				Negative("No").
				Value(&overwrite),
		))
		if err := form.Run(); err != nil {
			return err
		}
		if !overwrite {
			fmt.Println("Aborted.")
			return nil
		}
	}

	// Check Claude Code CLI availability.
	fmt.Print("Checking for Claude Code CLI... ")
	if err := checkClaude(); err != nil {
		fmt.Printf("not found: %v\n", err)
		fmt.Println("Warning: Claude Code CLI is required for agents to run.")
		fmt.Println("Install it from https://docs.anthropic.com/claude-code")
	} else {
		fmt.Println("found.")
	}
	fmt.Println()

	// Build multi-select options for preset agents.
	var selectedPresets []string
	options := make([]huh.Option[string], len(presetOrder))
	for i, key := range presetOrder {
		options[i] = huh.NewOption(presetLabels[key], key)
	}

	var addCustom bool
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Select agents to enable").
				Options(options...).
				Value(&selectedPresets),
		),
		huh.NewGroup(
			huh.NewConfirm().
				Title("Define a custom agent?").
				Affirmative("Yes").
				Negative("No").
				Value(&addCustom),
		),
	)
	if err := form.Run(); err != nil {
		return err
	}

	var agents []config.Agent
	for _, key := range selectedPresets {
		agents = append(agents, presets[key])
	}

	if addCustom {
		agent, err := promptCustomAgent()
		if err != nil {
			return err
		}
		agents = append(agents, agent)
	}

	if len(agents) == 0 {
		fmt.Println("No agents selected. Aborted.")
		return nil
	}

	// Deduplicate agents by name.
	agents = deduplicateAgents(agents)

	// Apply default throttle.
	for i := range agents {
		if agents[i].Throttle.Strategy == "" {
			agents[i].Throttle.Strategy = config.ThrottleDebounce
		}
	}

	cfg := config.Config{Agents: agents}

	// Validate before writing so the user gets immediate feedback.
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	// Write config.
	if err := writeConfig(cfgPath, &cfg); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	fmt.Printf("\nConfig written to %s\n", cfgPath)

	// Offer to add .watcher/ to .gitignore.
	if err := offerGitignore(repoRoot); err != nil {
		fmt.Printf("Warning: could not update .gitignore: %v\n", err)
	}

	fmt.Println("Run 'watcher start' to begin watching, or 'watcher scan' for a one-time analysis.")
	return nil
}

func promptCustomAgent() (config.Agent, error) {
	var (
		name         string
		prompt       string
		editPatterns string
		commitPolicy string
	)

	form := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title("Agent name").
			Value(&name).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("name is required")
				}
				return nil
			}),
		huh.NewText().
			Title("Prompt (what should this agent do?)").
			Value(&prompt).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("prompt is required")
				}
				return nil
			}),
		huh.NewInput().
			Title("Can-edit patterns (comma-separated globs, empty for read-only)").
			Value(&editPatterns),
	))

	if err := form.Run(); err != nil {
		return config.Agent{}, err
	}

	// Only prompt for commit policy when the agent can edit files.
	if strings.TrimSpace(editPatterns) != "" {
		policyForm := huh.NewForm(huh.NewGroup(
			huh.NewSelect[string]().
				Title("Commit policy").
				Options(
					huh.NewOption("Prompt before committing", "prompt"),
					huh.NewOption("Auto-commit", "true"),
					huh.NewOption("No commits (report only)", "false"),
				).
				Value(&commitPolicy),
		))
		if err := policyForm.Run(); err != nil {
			return config.Agent{}, err
		}
	}

	canEdit := splitAndTrim(editPatterns)

	policy := config.CommitPolicyFalse
	if len(canEdit) > 0 {
		policy = config.CommitPolicy(commitPolicy)
	}

	return config.Agent{
		Name:      strings.TrimSpace(name),
		Prompt:    strings.TrimSpace(prompt),
		Backend:   "claude-code",
		CanEdit:   canEdit,
		CanCommit: policy,
	}, nil
}

func writeConfig(path string, cfg *config.Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0o644)
}

func offerGitignore(repoRoot string) error {
	gitignorePath := filepath.Join(repoRoot, ".gitignore")
	entry := ".watcher/"

	// Check if .watcher/ is already in .gitignore.
	if data, err := os.ReadFile(gitignorePath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) == entry {
				return nil // already present
			}
		}
	}

	addEntry := true
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title(fmt.Sprintf("Add %s to .gitignore?", entry)).
			Affirmative("Yes").
			Negative("No").
			Value(&addEntry),
	))
	if err := form.Run(); err != nil {
		return err
	}
	if !addEntry {
		return nil
	}

	f, err := os.OpenFile(gitignorePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	// If the file exists and doesn't end with a newline, add one first.
	if info, err := f.Stat(); err == nil && info.Size() > 0 {
		// Re-read last byte to check for trailing newline.
		data, _ := os.ReadFile(gitignorePath)
		if len(data) > 0 && data[len(data)-1] != '\n' {
			if _, err := f.WriteString("\n"); err != nil {
				return err
			}
		}
	}

	if _, err := f.WriteString(entry + "\n"); err != nil {
		return err
	}

	fmt.Printf("Added %s to .gitignore\n", entry)
	return nil
}

func checkClaude() error {
	cmd := exec.Command("claude", "--version")
	return cmd.Run()
}

func deduplicateAgents(agents []config.Agent) []config.Agent {
	seen := make(map[string]bool)
	var result []config.Agent
	for _, a := range agents {
		if seen[a.Name] {
			continue
		}
		seen[a.Name] = true
		result = append(result, a)
	}
	return result
}

func splitAndTrim(input string) []string {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil
	}
	parts := strings.Split(input, ",")
	var result []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
