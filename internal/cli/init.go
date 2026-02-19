package cli

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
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
		Watch:     []string{"src/**", "lib/**", "pkg/**", "internal/**"},
		CanEdit:   []string{"docs/**", "*.md"},
		CanCommit: config.CommitPolicyPrompt,
	},
	"changelog": {
		Name: "changelog",
		Prompt: `If this commit adds a feature or fixes a bug,
add an entry to CHANGELOG.md under the Unreleased section.`,
		Backend:   "claude-code",
		Watch:     []string{"src/**", "lib/**", "pkg/**", "internal/**"},
		CanEdit:   []string{"CHANGELOG.md"},
		CanCommit: config.CommitPolicyTrue,
	},
	"security-review": {
		Name: "security-review",
		Prompt: `Review this diff for common security issues:
SQL injection, XSS, hardcoded secrets, etc.
Report findings but do not modify any files.`,
		Backend:   "claude-code",
		Watch:     []string{"**"},
		CanEdit:   []string{},
		CanCommit: config.CommitPolicyFalse,
	},
}

func runInit(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	cfgPath := filepath.Join(repoRoot, config.DefaultConfigPath)
	if _, err := os.Stat(cfgPath); err == nil {
		fmt.Printf("Config already exists at %s\n", cfgPath)
		fmt.Print("Overwrite? [y/N] ")
		if !confirmYes() {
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
	fmt.Println("What would you like to watch for?")
	fmt.Println()
	fmt.Println("  1. Docs sync     - Keep documentation up to date with code changes")
	fmt.Println("  2. Changelog     - Automatically maintain CHANGELOG.md")
	fmt.Println("  3. Security      - Review diffs for common security issues")
	fmt.Println("  4. All of above  - Enable all three preset agents")
	fmt.Println("  5. Custom        - Define your own agent")
	fmt.Println()
	fmt.Print("Enter choices (comma-separated, e.g. 1,3): ")

	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)

	var agents []config.Agent
	choices := strings.Split(input, ",")

	for _, choice := range choices {
		choice = strings.TrimSpace(choice)
		switch choice {
		case "1":
			agents = append(agents, presets["docs-sync"])
		case "2":
			agents = append(agents, presets["changelog"])
		case "3":
			agents = append(agents, presets["security-review"])
		case "4":
			agents = append(agents, presets["docs-sync"], presets["changelog"], presets["security-review"])
		case "5":
			agent, err := promptCustomAgent(reader)
			if err != nil {
				return err
			}
			agents = append(agents, agent)
		default:
			fmt.Printf("Unknown choice: %q\n", choice)
		}
	}

	if len(agents) == 0 {
		fmt.Println("No agents selected. Aborted.")
		return nil
	}

	// Deduplicate agents by name (e.g. choosing "4,1" would duplicate docs-sync).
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
	fmt.Println("Run 'watcher start' to begin watching, or 'watcher scan' for a one-time analysis.")
	return nil
}

func promptCustomAgent(reader *bufio.Reader) (config.Agent, error) {
	fmt.Print("\nAgent name: ")
	name, _ := reader.ReadString('\n')
	name = strings.TrimSpace(name)

	fmt.Print("Prompt (what should this agent do?): ")
	prompt, _ := reader.ReadString('\n')
	prompt = strings.TrimSpace(prompt)

	fmt.Print("Watch patterns (comma-separated globs, e.g. src/**,lib/**): ")
	watchInput, _ := reader.ReadString('\n')
	watch := splitAndTrim(watchInput)

	fmt.Print("Can edit patterns (comma-separated globs, empty for read-only): ")
	editInput, _ := reader.ReadString('\n')
	canEdit := splitAndTrim(editInput)

	commitPolicy := config.CommitPolicyFalse
	if len(canEdit) > 0 {
		fmt.Print("Can commit? (false/prompt/true) [prompt]: ")
		policyInput, _ := reader.ReadString('\n')
		policyInput = strings.TrimSpace(policyInput)
		if policyInput != "" {
			commitPolicy = config.CommitPolicy(policyInput)
		} else {
			commitPolicy = config.CommitPolicyPrompt
		}
	}

	return config.Agent{
		Name:      name,
		Prompt:    prompt,
		Backend:   "claude-code",
		Watch:     watch,
		CanEdit:   canEdit,
		CanCommit: commitPolicy,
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

func checkClaude() error {
	cmd := exec.Command("claude", "--version")
	return cmd.Run()
}

func confirmYes() bool {
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(strings.ToLower(input))
	return input == "y" || input == "yes"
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
