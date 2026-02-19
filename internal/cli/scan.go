package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var scanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Run agents against the current repo state",
	Long: `Runs all agents that have a scan_prompt against the current repository
state without requiring a new commit. Useful for first-time setup, after
large merges, or before releases.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("watcher scan: not yet implemented")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(scanCmd)
}
