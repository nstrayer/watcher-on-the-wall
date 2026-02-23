package cli

import (
	"fmt"

	"github.com/nstrayer/watcher-on-the-wall/internal/daemon"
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
	d, err := daemon.New()
	if err != nil {
		return err
	}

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
