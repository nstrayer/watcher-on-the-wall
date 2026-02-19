package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend/claudecode"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
	"github.com/spf13/cobra"
)

var scanAgent string

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Run agents against the current repo state",
	Long: `Runs all agents that have a scan_prompt against the current repository
state without requiring a new commit. Useful for first-time setup, after
large merges, or before releases.`,
	RunE: runScan,
}

func init() {
	scanCmd.Flags().StringVar(&scanAgent, "agent", "", "run only the named agent")
	rootCmd.AddCommand(scanCmd)
}

func runScan(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	cfg, err := config.Load(repoRoot, configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	be := claudecode.New()

	var agents []config.Agent
	for _, a := range cfg.Agents {
		if a.ScanPrompt == "" {
			continue
		}
		if scanAgent != "" && a.Name != scanAgent {
			continue
		}
		agents = append(agents, a)
	}

	if len(agents) == 0 {
		if scanAgent != "" {
			return fmt.Errorf("agent %q not found or has no scan_prompt", scanAgent)
		}
		fmt.Println("No agents have a scan_prompt configured. Nothing to scan.")
		return nil
	}

	ctx := context.Background()

	var failures int
	for _, agent := range agents {
		fmt.Printf("Running agent: %s\n", agent.Name)
		fmt.Println(strings.Repeat("-", 40))

		req := backend.Request{
			AgentName:   agent.Name,
			Prompt:      agent.ScanPrompt,
			Diff:        "", // no diff in scan mode
			RepoPath:    repoRoot,
			AllowedEdit: agent.CanEdit,
		}

		result, err := be.Run(ctx, req)
		if err != nil {
			fmt.Printf("Error running %s: %v\n\n", agent.Name, err)
			failures++
			continue
		}

		if result.Error != nil {
			fmt.Printf("Agent error: %v\n\n", result.Error)
			failures++
			continue
		}

		fmt.Println(result.Reasoning)
		fmt.Println()
	}

	if failures > 0 {
		return fmt.Errorf("%d of %d agents failed", failures, len(agents))
	}
	return nil
}
