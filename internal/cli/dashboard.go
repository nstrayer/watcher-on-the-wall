package cli

import (
	"fmt"

	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/nstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nstrayer/watcher-on-the-wall/internal/tui"
	"github.com/spf13/cobra"
)

var dashboardCmd = &cobra.Command{
	Use:   "dashboard",
	Short: "Open the interactive terminal dashboard",
	Long:  `Connects to the running daemon and opens a terminal UI showing commit-grouped agent runs.`,
	RunE:  runDashboard,
}

func init() {
	rootCmd.AddCommand(dashboardCmd)
}

func runDashboard(cmd *cobra.Command, args []string) error {
	// Verify daemon is running.
	d, err := daemon.New()
	if err != nil {
		return err
	}
	running, _ := d.IsRunning()
	if !running {
		return fmt.Errorf("daemon is not running -- start it with 'watcher start'")
	}

	// Load global config for bell setting (best-effort).
	var bellOn bool
	if cfg, err := config.LoadGlobal(); err == nil {
		bellOn = cfg.Bell
	}

	// Connect to the daemon over IPC.
	client, err := ipc.NewClient()
	if err != nil {
		return fmt.Errorf("connecting to daemon: %w", err)
	}
	defer client.Close()

	return tui.Run(client, bellOn)
}
