package cli

import (
	"fmt"
	"os"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show watcher daemon status and agent info",
	Long: `Shows whether the daemon is running, which agents are configured,
their permission levels, and recent activity.`,
	RunE: runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	d := daemon.New(repoRoot)
	running, pid := d.IsRunning()

	if running {
		fmt.Printf("Watcher daemon: running (PID %d)\n", pid)
	} else {
		fmt.Println("Watcher daemon: not running")
	}

	// Show configured agents if config exists.
	cfg, err := config.Load(repoRoot, configPath)
	if err != nil {
		fmt.Printf("\nNo config loaded: %v\n", err)
		return nil
	}

	fmt.Printf("\nConfigured agents (%d):\n", len(cfg.Agents))
	for _, agent := range cfg.Agents {
		fmt.Printf("  - %-20s backend=%-12s can_commit=%-6s throttle=%s\n",
			agent.Name, agent.Backend, agent.CanCommit, agent.Throttle.Strategy)
	}

	return nil
}
