package cmd

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

var agentsCmd = &cobra.Command{
	Use:     "agents",
	Aliases: []string{"agent"},
	Short:   "Manage agents",
}

// --- add ---

var (
	agentAddPath string
	agentAddName string
	agentAddRef  string
)

var agentsAddCmd = &cobra.Command{
	Use:   "add <repo>",
	Short: "Add an agent from a git repository",
	Long: `Add an agent from a git repository.

Accepted formats for <repo>:

  Full git URL:
    sage agents add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage agents add https://github.com/owner/repo/tree/main/agent-name

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage agents add owner/repo/agent-name
    sage agents add spf13/agents/my-agent

  npx install command (paste directly from an agent's README):
    sage agents add npx agents@latest add owner/repo/agent-name`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if agentAddName != "" {
			if _, err := validateResourceName(agentAddName); err != nil {
				return err
			}
		}
		repo, ref, agentPath, err := parseRepoArg(strings.Join(args, " "), agentAddRef, agentAddPath)
		if err != nil {
			return err
		}
		if hasCredentials(repo) {
			return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
		}
		if agentPath == "" {
			fmt.Printf("Cloning %s to detect agents ...\n", redactURL(repo))
			tmpDir, err := cloneRepo(repo, ref)
			if err != nil {
				return redactError(err)
			}
			defer os.RemoveAll(tmpDir)

			paths, err := findAgents(tmpDir)
			if err != nil {
				return fmt.Errorf("searching for agents: %w", err)
			}

			switch len(paths) {
			case 0:
				return fmt.Errorf("no agent.md found in repo; use --path to specify the agent directory")
			case 1:
				agentPath = paths[0]
				fmt.Printf("  Found agent at: %s\n", agentPath)
			default:
				fmt.Println("  Multiple agents found:")
				for _, p := range paths {
					fmt.Printf("    %s\n", filepath.Base(p))
				}
				fmt.Println("  Installing all ...")

				cfg, err := LoadConfig(agentsDir)
				if err != nil {
					return err
				}

				var batch []batchItem
				for _, p := range paths {
					name := filepath.Base(p)
					if p == "." {
						name = repoName(repo)
					}
					r := Resource{
						Name: name,
						Repo: repo,
						Path: p,
						Ref:  ref,
					}
					batch = append(batch, batchItem{Kind: KindAgent, Resource: r})
				}
				if err := validateBatch(cfg, batch); err != nil {
					return err
				}

				for _, b := range batch {
					r := b.Resource
					name := r.Name
					if err := cfg.AddAgent(r); err != nil {
						return err
					}
					fmt.Printf("  Syncing agent %q ...\n", name)
					txns, err := syncResourceFromDir(agentsDir, KindAgent, tmpDir, r)
					if err != nil {
						return fmt.Errorf("sync failed for %q: %w", name, err)
					}
					if err := cfg.Save(agentsDir); err != nil {
						_ = rollbackAll(txns)
						return fmt.Errorf("saving manifest: %w", err)
					}
					if err := commitAll(txns); err != nil {
						return fmt.Errorf("committing %q: %w", name, err)
					}
					fmt.Printf("  ✓ %s\n", name)
				}

				return nil
			}
		}

		name := agentAddName
		if name == "" {
			if agentPath == "." {
				name = repoName(repo)
			} else {
				name = filepath.Base(agentPath)
			}
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		r := Resource{
			Name: name,
			Repo: repo,
			Path: agentPath,
			Ref:  ref,
		}
		if err := cfg.AddAgent(r); err != nil {
			return err
		}

		fmt.Printf("Syncing agent %q from %s (path: %s) ...\n", name, redactURL(repo), agentPath)
		txns, err := syncResource(agentsDir, KindAgent, r)
		if err != nil {
			return fmt.Errorf("sync failed: %w", redactError(err))
		}
		if err := cfg.Save(agentsDir); err != nil {
			_ = rollbackAll(txns)
			return err
		}
		if err := commitAll(txns); err != nil {
			return err
		}
		fmt.Printf("  ✓ %s\n", name)

		return nil
	},
}

// --- list ---

var agentsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List managed agents",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if len(cfg.Agents) == 0 {
			fmt.Println("No agents in manifest.")
			return nil
		}

		slices.SortFunc(cfg.Agents, func(a, b Resource) int {
			return cmp.Compare(a.Name, b.Name)
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tREPO\tPATH\tREF")
		for _, r := range cfg.Agents {
			ref := r.Ref
			if ref == "" {
				ref = "(default)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, redactURL(r.Repo), r.Path, ref)
		}
		return w.Flush()
	},
}

// --- remove ---

var agentsRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove an agent",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		cfg, err := LoadConfigForRemove(agentsDir)
		if err != nil {
			return err
		}

		tracked, _ := findConfigResource(cfg, KindAgent, name)
		storedName, ok := cfg.RemoveAgent(name)
		if !ok {
			return fmt.Errorf("agent %q not found in manifest", name)
		}

		if _, err := validateResourceName(storedName); err == nil {
			tracked.Name = storedName
			dests, skipped, err := managedDestinations(agentsDir, KindAgent, tracked)
			if err != nil {
				return err
			}
			for _, skippedPath := range skipped {
				fmt.Printf("warning: leaving %s in place (not managed by Sage)\n", skippedPath)
			}
			for _, dest := range dests {
				if err := os.RemoveAll(dest); err != nil {
					return fmt.Errorf("removing %s: %w", dest, err)
				}
			}
		}

		if err := cfg.SaveForRemove(agentsDir); err != nil {
			return err
		}

		fmt.Printf("Removed agent %q\n", storedName)
		return nil
	},
}

func init() {
	agentsAddCmd.Flags().StringVar(&agentAddPath, "path", "", "path to agent directory within the repo")
	agentsAddCmd.Flags().StringVar(&agentAddName, "name", "", "local agent name (default: derived from path)")
	agentsAddCmd.Flags().StringVar(&agentAddRef, "ref", "", "git branch, tag, or commit to track")

	agentsCmd.AddCommand(agentsAddCmd)
	agentsCmd.AddCommand(agentsListCmd)
	agentsCmd.AddCommand(agentsRemoveCmd)
	rootCmd.AddCommand(agentsCmd)
}
