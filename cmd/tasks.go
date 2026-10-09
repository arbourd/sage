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

var tasksCmd = &cobra.Command{
	Use:     "tasks",
	Aliases: []string{"task"},
	Short:   "Manage tasks",
}

// --- add ---

var (
	taskAddPath string
	taskAddName string
	taskAddRef  string
)

var tasksAddCmd = &cobra.Command{
	Use:   "add <repo>",
	Short: "Add a task from a git repository",
	Long: `Add a task from a git repository.

Accepted formats for <repo>:

  Full git URL:
    sage tasks add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage tasks add https://github.com/owner/repo/tree/main/task-name

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage tasks add owner/repo/task-name
    sage tasks add spf13/tasks/my-task

  npx install command (paste directly from a task's README):
    sage tasks add npx tasks@latest add owner/repo/task-name`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if taskAddName != "" {
			if _, err := validateResourceName(taskAddName); err != nil {
				return err
			}
		}
		repo, ref, taskPath, err := parseRepoArg(strings.Join(args, " "), taskAddRef, taskAddPath)
		if err != nil {
			return err
		}
		if hasCredentials(repo) {
			return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
		}
		if taskPath == "" {
			fmt.Printf("Cloning %s to detect tasks ...\n", redactURL(repo))
			tmpDir, err := cloneRepo(repo, ref)
			if err != nil {
				return redactError(err)
			}
			defer os.RemoveAll(tmpDir)

			paths, err := findTasks(tmpDir)
			if err != nil {
				return fmt.Errorf("searching for tasks: %w", err)
			}

			switch len(paths) {
			case 0:
				return fmt.Errorf("no task.md found in repo; use --path to specify the task directory")
			case 1:
				taskPath = paths[0]
				fmt.Printf("  Found task at: %s\n", taskPath)
			default:
				fmt.Println("  Multiple tasks found:")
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
					batch = append(batch, batchItem{Kind: KindTask, Resource: r})
				}
				if err := validateBatch(cfg, batch); err != nil {
					return err
				}

				for _, b := range batch {
					r := b.Resource
					name := r.Name
					if err := cfg.AddTask(r); err != nil {
						return err
					}
					fmt.Printf("  Syncing task %q ...\n", name)
					txns, err := syncResourceFromDir(agentsDir, KindTask, tmpDir, r)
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

		name := taskAddName
		if name == "" {
			if taskPath == "." {
				name = repoName(repo)
			} else {
				name = filepath.Base(taskPath)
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
			Path: taskPath,
			Ref:  ref,
		}
		if err := cfg.AddTask(r); err != nil {
			return err
		}
		fmt.Printf("Syncing task %q from %s (path: %s) ...\n", name, redactURL(repo), taskPath)
		txns, err := syncResource(agentsDir, KindTask, r)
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

var tasksListCmd = &cobra.Command{
	Use:   "list",
	Short: "List managed tasks",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if len(cfg.Tasks) == 0 {
			fmt.Println("No tasks in manifest.")
			return nil
		}

		slices.SortFunc(cfg.Tasks, func(a, b Resource) int {
			return cmp.Compare(a.Name, b.Name)
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tREPO\tPATH\tREF")
		for _, r := range cfg.Tasks {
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

var tasksRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a task",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		cfg, err := LoadConfigForRemove(agentsDir)
		if err != nil {
			return err
		}

		tracked, _ := findConfigResource(cfg, KindTask, name)
		storedName, ok := cfg.RemoveTask(name)
		if !ok {
			return fmt.Errorf("task %q not found in manifest", name)
		}

		if _, err := validateResourceName(storedName); err == nil {
			tracked.Name = storedName
			dests, skipped, err := managedDestinations(agentsDir, KindTask, tracked)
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

		fmt.Printf("Removed task %q\n", storedName)
		return nil
	},
}

func init() {
	tasksAddCmd.Flags().StringVar(&taskAddPath, "path", "", "path to task directory within the repo")
	tasksAddCmd.Flags().StringVar(&taskAddName, "name", "", "local task name (default: derived from path)")
	tasksAddCmd.Flags().StringVar(&taskAddRef, "ref", "", "git branch, tag, or commit to track")

	tasksCmd.AddCommand(tasksAddCmd)
	tasksCmd.AddCommand(tasksListCmd)
	tasksCmd.AddCommand(tasksRemoveCmd)
	rootCmd.AddCommand(tasksCmd)
}
