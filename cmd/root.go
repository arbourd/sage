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
	Short: "Manage shared AI agent configurations",
	Long:  "sage manages skills, prompts, rules, and MCP configs across AI agents.",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		// --local sets agentsDir to ./.agents unless --agents-dir was explicitly provided.
		if localFlag && !cmd.Root().PersistentFlags().Changed("agents-dir") {
			agentsDir = ".agents"
		}
		_ = recoverAbandonedInRoots(agentsDir)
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
