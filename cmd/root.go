package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var agentsDir string
var localFlag bool
var noColor bool

var rootCmd = &cobra.Command{
	Use:   "sage",
	Short: "Install and synchronize shared AI agent resources",
	Long: `sage installs skills, agents, tasks, memories, and commands
from git or a local directory into ~/.agents (or ./.agents with --local).

sage places and refreshes files. Whether any tool discovers them
depends on that tool's wiring — a one-time step.`,
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		startedAt = nowFunc()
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
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return fmt.Errorf("unknown command %q for %q", args[0], cmd.Name())
		}
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}
		total := len(cfg.Skills) + len(cfg.Agents) + len(cfg.Tasks) + len(cfg.Memories) + len(cfg.Commands)
		if line := formatLastSyncedLine(cfg, nowFunc()); line != "" {
			fmt.Println(line)
		}
		if total == 0 {
			fmt.Println("No resources in manifest. Use 'sage add' to add one.")
			fmt.Println()
			fmt.Println(emptyOnboardingHint())
			return nil
		}
		fmt.Printf("Tracked %d resource(s) in %s.\n", total, agentsDir)
		fmt.Println("Continue where you left off -> sage sync --preview  (check drift) · sage list (review)")
		return nil
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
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

	rootCmd.PersistentFlags().StringVar(&agentsDir, "agents-dir", defaultDir, "path to agents directory")
	rootCmd.PersistentFlags().BoolVar(&localFlag, "local", false, "use ./.agents in current directory (default: ~/.agents)")
	rootCmd.PersistentFlags().BoolVar(&noColor, "no-color", false, "disable ANSI color output")
}
