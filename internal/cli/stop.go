package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var stopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the watcher daemon",
	Long:  `Gracefully stops the running watcher daemon, saving state before exit.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("watcher stop: not yet implemented")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(stopCmd)
}
