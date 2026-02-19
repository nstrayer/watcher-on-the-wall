package cli

import (
	"fmt"
	"os"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/tui"
	"github.com/spf13/cobra"
)

var dashboardCmd = &cobra.Command{
	Use:   "dashboard",
	Short: "Open the interactive terminal dashboard",
	Long:  `Connects to the running daemon and opens a terminal UI with Dashboard, Review, and Logs tabs.`,
	RunE:  runDashboard,
}

func init() {
	rootCmd.AddCommand(dashboardCmd)
}

func runDashboard(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	// Verify daemon is running.
	d := daemon.New(repoRoot)
	running, _ := d.IsRunning()
	if !running {
		return fmt.Errorf("daemon is not running -- start it with 'watcher start'")
	}

	// Load config to get agent names (best-effort; dashboard can run without it).
	var agentNames []string
	if cfg, err := config.Load(repoRoot, configPath); err == nil {
		agentNames = make([]string, len(cfg.Agents))
		for i, a := range cfg.Agents {
			agentNames[i] = a.Name
		}
	}

	// Connect to the daemon over IPC.
	client, err := ipc.NewClient(repoRoot)
	if err != nil {
		return fmt.Errorf("connecting to daemon: %w", err)
	}
	defer client.Close()

	return tui.Run(client, agentNames)
}
