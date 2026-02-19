package cli

import (
	"fmt"
	"os"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/spf13/cobra"
)

var stopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the watcher daemon",
	Long:  `Gracefully stops the running watcher daemon, saving state before exit.`,
	RunE:  runStop,
}

func init() {
	rootCmd.AddCommand(stopCmd)
}

func runStop(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	d := daemon.New(repoRoot)

	running, pid := d.IsRunning()
	if !running {
		fmt.Println("No watcher daemon is running.")
		return nil
	}

	if err := d.Stop(); err != nil {
		return fmt.Errorf("stopping daemon: %w", err)
	}

	fmt.Printf("Stopped watcher daemon (PID %d).\n", pid)
	return nil
}
