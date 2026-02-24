package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/git"
	"github.com/nstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nstrayer/watcher-on-the-wall/internal/paths"
	"github.com/nstrayer/watcher-on-the-wall/internal/registry"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Register the current repository with the watcher",
	Long: `Registers the current git repository in the global watcher registry.
On first run, launches the agent setup wizard to create a global config.
Optionally creates per-repo agent overrides.`,
	RunE: runInit,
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
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	// Resolve canonical repo root via git to handle subdirectories.
	repo := git.NewRepo(cwd)
	repoRoot, err := repo.Root()
	if err != nil {
		return fmt.Errorf("not a git repository (or no commits yet): %s", cwd)
	}
	// Also verify there is at least one commit.
	if _, err := repo.Head(); err != nil {
		return fmt.Errorf("no commits yet in %s; make an initial commit first", repoRoot)
	}

	// Check if global config exists.
	globalCfgPath, err := paths.ConfigPath()
	if err != nil {
		return err
	}

	needsGlobalConfig := false
	if _, err := os.Stat(globalCfgPath); os.IsNotExist(err) {
		needsGlobalConfig = true
	}

	if needsGlobalConfig {
		fmt.Println("First-time setup: configuring global agent defaults.")
		fmt.Println()
		if err := runGlobalConfigWizard(globalCfgPath); err != nil {
			return err
		}
	}

	// Register repo in global registry.
	reg, err := registry.Load()
	if err != nil {
		return err
	}

	added, err := reg.Add(repoRoot)
	if err != nil {
		return err
	}
	if added {
		if err := reg.Save(); err != nil {
			return err
		}
		fmt.Printf("Registered %s\n", repoRoot)
	} else {
		fmt.Printf("Already registered: %s\n", repoRoot)
	}

	// Detect and offer migration of legacy .watcher/ setup BEFORE offering
	// overrides, so legacy config is read before it could be overwritten.
	if err := offerLegacyMigration(repoRoot); err != nil {
		fmt.Printf("Warning: migration check: %v\n", err)
	}

	// Offer per-repo override if global config already existed.
	if !needsGlobalConfig {
		if err := offerRepoOverride(repoRoot); err != nil {
			return err
		}
	}

	// Notify running daemon to reload registry.
	notifyDaemonReload()

	fmt.Println()
	fmt.Println("Run 'watcher start' to begin watching, or 'watcher scan' for a one-time analysis.")
	return nil
}

// runGlobalConfigWizard runs the agent selection wizard and writes the global config.
func runGlobalConfigWizard(cfgPath string) error {
	// Check Claude CLI availability.
	fmt.Print("Checking for Claude Code CLI... ")
	if err := checkClaude(); err != nil {
		fmt.Printf("not found: %v\n", err)
		fmt.Println("Warning: Claude Code CLI is required for agents to run.")
		fmt.Println("Install it from https://docs.anthropic.com/claude-code")
	} else {
		fmt.Println("found.")
	}
	fmt.Println()

	agents, err := promptAgentSelection()
	if err != nil {
		return err
	}

	if len(agents) == 0 {
		return fmt.Errorf("no agents selected")
	}

	agents = deduplicateAgents(agents)
	applyDefaultThrottle(agents)

	cfg := config.Config{Agents: agents}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	if err := writeConfig(cfgPath, &cfg); err != nil {
		return fmt.Errorf("writing global config: %w", err)
	}

	fmt.Printf("Global config written to %s\n\n", cfgPath)
	return nil
}

// promptAgentSelection runs the interactive preset selection + optional custom agent prompt.
func promptAgentSelection() ([]config.Agent, error) {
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
				Description("Enter to toggle, Tab to continue").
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
	).WithKeyMap(multiSelectKeyMap())
	if err := form.Run(); err != nil {
		return nil, err
	}

	var agents []config.Agent
	for _, key := range selectedPresets {
		agents = append(agents, presets[key])
	}

	if addCustom {
		agent, err := promptCustomAgent()
		if err != nil {
			return nil, err
		}
		agents = append(agents, agent)
	}

	return agents, nil
}

// offerRepoOverride asks whether to create a per-repo config override.
func offerRepoOverride(repoRoot string) error {
	// If an override already exists, skip -- don't overwrite it.
	overridePath := filepath.Join(repoRoot, config.DefaultConfigPath)
	if _, err := os.Stat(overridePath); err == nil {
		fmt.Printf("Per-repo override already exists at %s\n", overridePath)
		return nil
	}

	var createOverride bool
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title("Create per-repo agent overrides for this repository?").
			Description("Global defaults will be used if you skip this.").
			Affirmative("Yes").
			Negative("No").
			Value(&createOverride),
	))
	if err := form.Run(); err != nil {
		return err
	}
	if !createOverride {
		return nil
	}

	// Show current global agents.
	global, err := config.LoadGlobal()
	if err != nil {
		return fmt.Errorf("loading global config: %w", err)
	}
	fmt.Println("\nCurrent global agents:")
	for _, a := range global.Agents {
		fmt.Printf("  - %-20s can_commit=%s\n", a.Name, a.CanCommit)
	}
	fmt.Println()

	// Let user disable global agents.
	var disableNames []string
	if len(global.Agents) > 0 {
		disableOptions := make([]huh.Option[string], len(global.Agents))
		for i, a := range global.Agents {
			disableOptions[i] = huh.NewOption(a.Name, a.Name)
		}
		disableForm := huh.NewForm(huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Select agents to DISABLE for this repo (leave empty to keep all)").
				Description("Enter to toggle, Tab to continue").
				Options(disableOptions...).
				Value(&disableNames),
		)).WithKeyMap(multiSelectKeyMap())
		if err := disableForm.Run(); err != nil {
			return err
		}
	}

	// Let user add repo-specific agents.
	var addCustom bool
	customForm := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title("Add a custom agent for this repo?").
			Affirmative("Yes").
			Negative("No").
			Value(&addCustom),
	))
	if err := customForm.Run(); err != nil {
		return err
	}

	var overrideAgents []config.Agent

	// Add disable entries.
	for _, name := range disableNames {
		enabled := false
		overrideAgents = append(overrideAgents, config.Agent{
			Name:    name,
			Enabled: &enabled,
		})
	}

	// Add custom agent if requested.
	if addCustom {
		agent, err := promptCustomAgent()
		if err != nil {
			return err
		}
		overrideAgents = append(overrideAgents, agent)
	}

	if len(overrideAgents) == 0 {
		fmt.Println("No overrides specified.")
		return nil
	}

	overrideCfg := config.Config{Agents: overrideAgents}
	if err := writeConfig(overridePath, &overrideCfg); err != nil {
		return fmt.Errorf("writing per-repo override: %w", err)
	}

	fmt.Printf("Per-repo override written to %s\n", overridePath)
	fmt.Println("You may want to add .watcher/ to .gitignore for this repo.")
	return nil
}

// offerLegacyMigration detects an existing per-repo .watcher/config.yml that
// was created before the global registry and offers to merge its agents into
// the global config.
func offerLegacyMigration(repoRoot string) error {
	legacyCfgPath := filepath.Join(repoRoot, config.DefaultConfigPath)
	if _, err := os.Stat(legacyCfgPath); os.IsNotExist(err) {
		return nil // no legacy config
	}

	// Check if this looks like a legacy full config (has prompts) rather
	// than a per-repo override (which might only have enabled:false entries).
	legacy, err := config.Load(repoRoot, "")
	if err != nil {
		return nil // can't load -- skip silently
	}
	hasFullAgents := false
	for _, a := range legacy.Agents {
		if a.Prompt != "" {
			hasFullAgents = true
			break
		}
	}
	if !hasFullAgents {
		return nil // looks like a per-repo override, not legacy
	}

	var migrate bool
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title("Found existing .watcher/config.yml with full agent configs. Migrate to global config?").
			Description("Agents will be merged into the global config. The local config can then be removed.").
			Affirmative("Yes").
			Negative("No").
			Value(&migrate),
	))
	if err := form.Run(); err != nil {
		return err
	}
	if !migrate {
		return nil
	}

	// Load global config.
	global, err := config.LoadGlobal()
	if err != nil {
		return err
	}

	// Merge: add any agents from legacy not already in global.
	existingNames := make(map[string]bool)
	for _, a := range global.Agents {
		existingNames[a.Name] = true
	}
	added := 0
	for _, a := range legacy.Agents {
		if !existingNames[a.Name] {
			global.Agents = append(global.Agents, a)
			added++
		}
	}

	if added > 0 {
		globalCfgPath, _ := paths.ConfigPath()
		if err := writeConfig(globalCfgPath, global); err != nil {
			return err
		}
		fmt.Printf("Migrated %d agent(s) to global config.\n", added)
	} else {
		fmt.Println("All legacy agents already exist in global config.")
	}

	fmt.Printf("You can now safely delete %s\n", filepath.Join(repoRoot, ".watcher"))
	return nil
}

// notifyDaemonReload sends an IPC message to the running daemon to re-read
// the registry. Silently does nothing if the daemon is not running.
func notifyDaemonReload() {
	client, err := ipc.NewClient()
	if err != nil {
		// Daemon not running -- that's fine, it will read registry on next start.
		return
	}
	defer client.Close()

	if err := client.Send(ipc.Message{Type: ipc.MsgRegistryReload}); err != nil {
		fmt.Printf("Warning: failed to notify daemon: %v\n", err)
		return
	}
	fmt.Println("Notified running daemon to pick up changes.")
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

	canEdit := splitAndTrim(editPatterns)

	// Only prompt for commit policy when the agent can actually edit files.
	if len(canEdit) > 0 {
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

	return os.WriteFile(path, data, 0o600)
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

func applyDefaultThrottle(agents []config.Agent) {
	for i := range agents {
		if agents[i].Throttle.Strategy == "" {
			agents[i].Throttle.Strategy = config.ThrottleDebounce
		}
	}
}

// multiSelectKeyMap returns a KeyMap where Enter toggles items and Tab advances
// to the next form step. The default huh behavior binds Enter to "next", which
// causes users to accidentally skip past the MultiSelect without selecting anything.
func multiSelectKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.MultiSelect.Toggle = key.NewBinding(
		key.WithKeys("enter", " ", "x"),
		key.WithHelp("enter", "toggle"),
	)
	km.MultiSelect.Next = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "next"),
	)
	km.MultiSelect.Submit = key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "submit"),
	)
	return km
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
