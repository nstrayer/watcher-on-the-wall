package cli

import (
	"fmt"

	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/nstrayer/watcher-on-the-wall/internal/registry"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show watcher daemon status and agent info",
	Long: `Shows whether the daemon is running, which repos are registered,
and the agents configured for each.`,
	RunE: runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(cmd *cobra.Command, args []string) error {
	d, err := daemon.New()
	if err != nil {
		return err
	}
	running, pid := d.IsRunning()

	if running {
		fmt.Printf("Watcher daemon: running (PID %d)\n", pid)
	} else {
		fmt.Println("Watcher daemon: not running")
	}

	// Show registered repos and their agent configs.
	reg, err := registry.Load()
	if err != nil {
		fmt.Printf("\nRegistry: error (%v)\n", err)
		return nil
	}

	enabled := reg.EnabledRepos()
	if len(enabled) == 0 {
		fmt.Println("\nNo repos registered. Run 'watcher init' in a repo to register it.")
		return nil
	}

	fmt.Printf("\nRegistered repos (%d):\n", len(enabled))
	for _, entry := range enabled {
		cfg, err := config.LoadMerged(entry.Path)
		if err != nil {
			fmt.Printf("  %-50s (config error: %v)\n", entry.Path, err)
			continue
		}
		fmt.Printf("  %-50s (%d agents)\n", entry.Path, len(cfg.Agents))
		for _, agent := range cfg.Agents {
			fmt.Printf("    - %-20s backend=%-12s can_commit=%-6s throttle=%s\n",
				agent.Name, agent.Backend, agent.CanCommit, agent.Throttle.Strategy)
		}
	}

	return nil
}
