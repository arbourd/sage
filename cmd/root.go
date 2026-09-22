package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var agentsDir string
var localFlag bool

var rootCmd = &cobra.Command{
	Use:   "sage",
	Short: "Install and synchronize shared AI agent resources",
	Long: `sage installs and synchronizes shared AI agent resources (skills, agents,
tasks, memories, and commands) from git repositories or local directories
into a global ~/.agents/ directory or a project-local .agents/ directory.

sage places and refreshes files on disk. It does not verify that any AI tool
discovers, activates, or consumes them: wiring each tool to read those
directories is a one-time step you perform yourself.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		// `sage version` reports build identity, so it must work in a broken
		// environment and never touches an agents directory.
		if cmd == versionCmd {
			return nil
		}
		// --local sets agentsDir to ./.agents unless --agents-dir was explicitly provided.
		if localFlag && !cmd.Root().PersistentFlags().Changed("agents-dir") {
			agentsDir = ".agents"
		}
		// Best-effort reconciliation of abandoned staging/backup paths. This must
		// not brick read-only commands (list/remove) that a user needs to inspect
		// or repair state, so it warns rather than failing; the install paths
		// re-check the specific destination and fail closed there.
		if err := recoverAbandonedInRoots(agentsDir); err != nil {
			fmt.Fprintf(os.Stderr, "warning: recovering abandoned resource updates: %v\n", err)
		}
		return nil
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: cannot determine home directory:", err)
		os.Exit(1)
	}
	defaultDir := filepath.Join(home, ".agents")

	rootCmd.PersistentFlags().StringVar(&agentsDir, "agents-dir", defaultDir, "path to the agents directory")
	rootCmd.PersistentFlags().BoolVar(&localFlag, "local", false, "use ./.agents in the current directory instead of ~/.agents")
}
