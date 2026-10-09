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

var memoriesCmd = &cobra.Command{
	Use:     "memories",
	Aliases: []string{"memory"},
	Short:   "Manage memories",
}

// --- add ---

var (
	memoryAddPath string
	memoryAddName string
	memoryAddRef  string
)

var memoriesAddCmd = &cobra.Command{
	Use:   "add <repo>",
	Short: "Add memory files from a git repository",
	Long: `Add memory files from a git repository.

Accepted formats for <repo>:

  Full git URL:
    sage memories add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage memories add https://github.com/owner/repo/tree/main/memories/prefs.md

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage memories add owner/repo/memories/prefs.md

  npx install command (paste directly from a memory file's README):
    sage memories add npx memories@latest add owner/repo/memories/prefs.md`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if memoryAddName != "" {
			if _, err := validateResourceName(memoryAddName); err != nil {
				return err
			}
		}
		repo, ref, memoryPath, err := parseRepoArg(strings.Join(args, " "), memoryAddRef, memoryAddPath)
		if err != nil {
			return err
		}
		if hasCredentials(repo) {
			return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
		}
		if memoryPath == "" {
			fmt.Printf("Cloning %s to detect memories ...\n", redactURL(repo))
			tmpDir, err := cloneRepo(repo, ref)
			if err != nil {
				return redactError(err)
			}
			defer os.RemoveAll(tmpDir)

			paths, err := findMemories(tmpDir)
			if err != nil {
				return fmt.Errorf("searching for memories: %w", err)
			}

			switch len(paths) {
			case 0:
				return fmt.Errorf("no memory .md files found in repo; use --path to specify a file")
			case 1:
				memoryPath = paths[0]
				fmt.Printf("  Found memory at: %s\n", memoryPath)
			default:
				fmt.Println("  Multiple memory files found:")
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
					base := filepath.Base(p)
					name := strings.TrimSuffix(base, ".md")
					r := Resource{
						Name: name,
						Repo: repo,
						Path: p,
						Ref:  ref,
					}
					batch = append(batch, batchItem{Kind: KindMemory, Resource: r})
				}
				if err := validateBatch(cfg, batch); err != nil {
					return err
				}

				for _, b := range batch {
					r := b.Resource
					name := r.Name
					if err := cfg.AddMemory(r); err != nil {
						return err
					}
					fmt.Printf("  Syncing memory %q ...\n", name)
					txns, err := syncResourceFromDir(agentsDir, KindMemory, tmpDir, r)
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

		name := memoryAddName
		if name == "" {
			base := filepath.Base(memoryPath)
			name = strings.TrimSuffix(base, ".md")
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
			Path: memoryPath,
			Ref:  ref,
		}
		if err := cfg.AddMemory(r); err != nil {
			return err
		}
		fmt.Printf("Syncing memory %q from %s (path: %s) ...\n", name, redactURL(repo), memoryPath)
		txns, err := syncResource(agentsDir, KindMemory, r)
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

var memoriesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List managed memories",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if len(cfg.Memories) == 0 {
			fmt.Println("No memories in manifest.")
			return nil
		}

		slices.SortFunc(cfg.Memories, func(a, b Resource) int {
			return cmp.Compare(a.Name, b.Name)
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tREPO\tPATH\tREF")
		for _, r := range cfg.Memories {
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

var memoriesRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a memory",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		cfg, err := LoadConfigForRemove(agentsDir)
		if err != nil {
			return err
		}

		tracked, _ := findConfigResource(cfg, KindMemory, name)
		storedName, ok := cfg.RemoveMemory(name)
		if !ok {
			return fmt.Errorf("memory %q not found in manifest", name)
		}

		// Remove the memory file. syncResource stores the file under r.Name, so
		// try both <storedName> and <storedName>.md to handle both storage variants robustly.
		if _, err := validateResourceName(storedName); err == nil {
			tracked.Name = storedName
			dests, skipped, err := managedDestinations(agentsDir, KindMemory, tracked)
			if err != nil {
				return err
			}
			for _, skippedPath := range skipped {
				fmt.Printf("warning: leaving %s in place (not managed by Sage)\n", skippedPath)
			}
			for _, memPath := range dests {
				if err := os.RemoveAll(memPath); err != nil {
					return fmt.Errorf("removing %s: %w", memPath, err)
				}
			}
		}

		if err := cfg.SaveForRemove(agentsDir); err != nil {
			return err
		}

		fmt.Printf("Removed memory %q\n", storedName)
		return nil
	},
}

func init() {
	memoriesAddCmd.Flags().StringVar(&memoryAddPath, "path", "", "path to memory file within the repo")
	memoriesAddCmd.Flags().StringVar(&memoryAddName, "name", "", "local memory name (default: derived from filename)")
	memoriesAddCmd.Flags().StringVar(&memoryAddRef, "ref", "", "git branch, tag, or commit to track")

	memoriesCmd.AddCommand(memoriesAddCmd)
	memoriesCmd.AddCommand(memoriesListCmd)
	memoriesCmd.AddCommand(memoriesRemoveCmd)
	rootCmd.AddCommand(memoriesCmd)
}
