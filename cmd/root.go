package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var agentsDir string

var rootCmd = &cobra.Command{
	Use:   "sage",
	Short: "Manage shared AI agent configurations",
	Long:  "sage manages skills, prompts, rules, and MCP configs across AI agents.",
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
}
