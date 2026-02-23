package cli

import (
	"github.com/spf13/cobra"
)

// rootCmd is the base command for the watcher CLI.
var rootCmd = &cobra.Command{
	Use:   "watcher",
	Short: "Watch your git repo and run LLM agents on each commit",
	Long: `Watcher on the Wall watches a local git repository and runs
user-configured LLM agents on each new commit. Agents can check docs,
update changelogs, review for security issues, and more.`,
	SilenceErrors: true,
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}
