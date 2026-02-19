package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize watcher in the current repository",
	Long:  `Interactive setup wizard that generates a .watcher/config.yml file.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("watcher init: not yet implemented")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}
