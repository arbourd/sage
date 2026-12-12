package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

// rootOptions holds the per-invocation CLI flags, resolved streams, and timing
// for a single NewRootCmd() tree. Nothing is shared across command instances.
type rootOptions struct {
	agentsDir string
	local     bool
	noColor   bool
	quiet     bool
	verbose   bool
	startedAt time.Time

	out io.Writer
	err io.Writer
}

func (o *rootOptions) stdout() io.Writer {
	if o != nil && o.out != nil {
		return o.out
	}
	return os.Stdout
}

func (o *rootOptions) stderr() io.Writer {
	if o != nil && o.err != nil {
		return o.err
	}
	return os.Stderr
}

// isQuiet reports whether non-essential status/progress output is suppressed.
// When both -q/--quiet and -v/--verbose are set, -v wins.
func (o *rootOptions) isQuiet() bool {
	return o != nil && o.quiet && !o.verbose
}

func (o *rootOptions) isVerbose() bool {
	return o != nil && o.verbose
}

// infof writes progress and status messages to stderr unless --quiet is active.
func (o *rootOptions) infof(format string, args ...any) {
	if o.isQuiet() {
		return
	}
	_, _ = fmt.Fprintf(o.stderr(), format, args...)
}

// infoln writes a progress/status line to stderr unless --quiet is active.
func (o *rootOptions) infoln(args ...any) {
	if o.isQuiet() {
		return
	}
	_, _ = fmt.Fprintln(o.stderr(), args...)
}

// verbosef writes extra diagnostic detail to stderr only when --verbose is set.
func (o *rootOptions) verbosef(format string, args ...any) {
	if !o.isVerbose() {
		return
	}
	_, _ = fmt.Fprintf(o.stderr(), format, args...)
}

// warnf writes a warning line to stderr.
func (o *rootOptions) warnf(format string, args ...any) {
	_, _ = fmt.Fprintf(o.stderr(), format, args...)
}

func (o *rootOptions) stdoutColor() bool {
	return colorEnabledFor(o != nil && o.noColor, stdoutIsTTY)
}

func (o *rootOptions) stderrColor() bool {
	return colorEnabledFor(o != nil && o.noColor, stderrIsTTY)
}

func (o *rootOptions) resolveGlobalAgentsDir() string {
	if o != nil && !o.local && o.agentsDir != "" && o.agentsDir != ".agents" && isGlobalAgentsDir(o.agentsDir) {
		return o.agentsDir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if o != nil {
			return o.agentsDir
		}
		return ".agents"
	}
	return filepath.Join(home, ".agents")
}

// NewRootCmd constructs a fresh, isolated sage command tree with no shared
// package-level command or flag state.
func NewRootCmd() *cobra.Command {
	opts := &rootOptions{}

	defaultDir := ".agents"
	home, homeErr := os.UserHomeDir()
	if homeErr == nil && home != "" {
		defaultDir = filepath.Join(home, ".agents")
	}

	versionCmd := newVersionCmd(opts)

	rootCmd := &cobra.Command{
		Use:   "sage",
		Short: "Install and synchronize shared AI agent resources",
		Long: `sage installs skills, agents, tasks, memories, and commands
from git or a local directory into ~/.agents (or ./.agents with --local).

sage places and refreshes files. Whether any tool discovers them
depends on that tool's wiring — a one-time step.

Streams:
  stdout  Requested data, tables, preview diffs, and --json documents
  stderr  Progress, status receipts, warnings, verbose logs, and errors

Exit codes:
  0    Success (--help, --version, clean --preview, empty lists)
  1    Runtime failure, drift on 'sage sync --preview', or validation failure
  2    Invalid usage, flags, or arguments
  3    Authentication or permission failure
  4    Target resource, profile, ref, or path not found
  5    Collision, destination conflict, or precondition failure
  130  Interrupted by SIGINT (Ctrl-C)
  143  Terminated by SIGTERM`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			opts.out = cmd.OutOrStdout()
			opts.err = cmd.ErrOrStderr()
			opts.startedAt = nowFunc()

			// `sage version` reports build identity, so it must work in a broken
			// environment and never touches an agents directory.
			if cmd == versionCmd {
				return nil
			}
			// --local sets agentsDir to ./.agents unless --agents-dir was explicitly provided.
			if opts.local && !cmd.Root().PersistentFlags().Changed("agents-dir") {
				opts.agentsDir = ".agents"
			} else if !cmd.Root().PersistentFlags().Changed("agents-dir") && homeErr != nil {
				return fmt.Errorf("cannot determine home directory: %w", homeErr)
			}

			opts.verbosef("using agents directory: %s\n", opts.agentsDir)

			// Best-effort reconciliation of abandoned staging/backup paths. This must
			// not brick read-only commands (list/remove) that a user needs to inspect
			// or repair state, so it warns rather than failing; the install paths
			// re-check the specific destination and fail closed there.
			if err := recoverAbandonedInRoots(opts.agentsDir); err != nil {
				opts.warnf("warning: recovering abandoned resource updates: %v\n", err)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("unknown command %q for %q", args[0], cmd.Name())
			}
			cfg, err := LoadConfig(opts.agentsDir)
			if err != nil {
				return err
			}
			out := opts.stdout()
			total := len(cfg.Skills) + len(cfg.Agents) + len(cfg.Tasks) + len(cfg.Memories) + len(cfg.Commands)
			if line := formatLastSyncedLine(cfg, nowFunc()); line != "" {
				_, _ = fmt.Fprintln(out, line)
			}
			if total == 0 {
				_, _ = fmt.Fprintln(out, "No resources in manifest. Use 'sage add' to add one.")
				opts.infoln()
				opts.infoln(emptyOnboardingHint())
				return nil
			}
			_, _ = fmt.Fprintf(out, "Tracked %d resource(s) in %s.\n", total, opts.agentsDir)
			_, _ = fmt.Fprintln(out, "Continue where you left off -> sage sync --preview  (check drift) · sage list (review)")
			return nil
		},
	}

	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return usageError(err)
	})

	rootCmd.PersistentFlags().StringVar(&opts.agentsDir, "agents-dir", defaultDir, "path to agents directory")
	rootCmd.PersistentFlags().BoolVar(&opts.local, "local", false, "use ./.agents in current directory (default: ~/.agents)")
	rootCmd.PersistentFlags().BoolVar(&opts.noColor, "no-color", false, "disable ANSI color output")
	rootCmd.PersistentFlags().BoolVarP(&opts.quiet, "quiet", "q", false, "suppress non-essential status output")
	rootCmd.PersistentFlags().BoolVarP(&opts.verbose, "verbose", "v", false, "show detailed progress output (overrides --quiet)")

	// Cobra renders --version from this template, so both spellings share the
	// formatter in String(). Because -v is already registered as --verbose on
	// PersistentFlags, Cobra binds --version without claiming -v.
	rootCmd.Version = currentBuildMetadata().String()
	rootCmd.SetVersionTemplate("{{.Version}}")

	rootCmd.AddCommand(
		newAddCmd(opts),
		newSyncCmd(opts),
		newListCmd(opts),
		newShowCmd(opts),
		newValidateCmd(opts),
		newExportCmd(opts),
		newImportCmd(opts),
		newProfileCmd(opts),
		newSkillsCmd(opts),
		newAgentsCmd(opts),
		newTasksCmd(opts),
		newMemoriesCmd(opts),
		versionCmd,
	)

	return rootCmd
}
