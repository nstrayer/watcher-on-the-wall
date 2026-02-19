package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show watcher daemon status and agent info",
	Long: `Shows whether the daemon is running, which agents are configured,
their permission levels, and recent activity.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("watcher status: not yet implemented")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}
