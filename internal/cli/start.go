package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start the watcher daemon",
	Long:  `Starts the background daemon that watches for new commits and runs agents.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("watcher start: not yet implemented")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(startCmd)
}
