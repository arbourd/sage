package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

var skillsCmd = &cobra.Command{
	Use:   "skills",
	Short: "Manage skills",
}

// --- add ---

var (
	addPath string
	addName string
	addRef  string
)

var skillsAddCmd = &cobra.Command{
	Use:   "add <repo>",
	Short: "Add a skill from a git repository",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repo := args[0]

		name := addName
		if name == "" {
			// Derive from the last segment of --path, or the repo name.
			if addPath != "" {
				name = filepath.Base(addPath)
			} else {
				name = repoName(repo)
			}
		}

		if addPath == "" {
			return fmt.Errorf("--path is required (path to skill directory within the repo)")
		}

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		s := Skill{
			Name: name,
			Repo: repo,
			Path: addPath,
			Ref:  addRef,
		}

		cfg.AddSkill(s)

		fmt.Printf("Syncing skill %q from %s (path: %s) ...\n", name, repo, addPath)
		if err := syncSkill(agentsDir, s); err != nil {
			return fmt.Errorf("sync failed: %w", err)
		}
		fmt.Printf("  ✓ %s\n", name)

		if err := cfg.Save(agentsDir); err != nil {
			return err
		}

		return nil
	},
}

// --- list ---

var skillsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List managed skills",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if len(cfg.Skills) == 0 {
			fmt.Println("No skills in manifest.")
			return nil
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tREPO\tPATH\tREF")
		for _, s := range cfg.Skills {
			ref := s.Ref
			if ref == "" {
				ref = "(default)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Name, s.Repo, s.Path, ref)
		}
		return w.Flush()
	},
}

// --- remove ---

var skillsRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a skill",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if !cfg.RemoveSkill(name) {
			return fmt.Errorf("skill %q not found in manifest", name)
		}

		// Remove the local skill directory.
		skillDir := filepath.Join(agentsDir, "skills", name)
		if err := os.RemoveAll(skillDir); err != nil {
			return fmt.Errorf("removing %s: %w", skillDir, err)
		}

		if err := cfg.Save(agentsDir); err != nil {
			return err
		}

		fmt.Printf("Removed skill %q\n", name)
		return nil
	},
}

func init() {
	skillsAddCmd.Flags().StringVar(&addPath, "path", "", "path to skill directory within the repo")
	skillsAddCmd.Flags().StringVar(&addName, "name", "", "local skill name (default: derived from path)")
	skillsAddCmd.Flags().StringVar(&addRef, "ref", "", "git branch, tag, or commit to track")

	skillsCmd.AddCommand(skillsAddCmd)
	skillsCmd.AddCommand(skillsListCmd)
	skillsCmd.AddCommand(skillsRemoveCmd)
	rootCmd.AddCommand(skillsCmd)
}

// repoName extracts a name from a repo URL.
// e.g. "https://github.com/foo/bar.git" -> "bar"
func repoName(repo string) string {
	base := filepath.Base(repo)
	if ext := filepath.Ext(base); ext == ".git" {
		base = base[:len(base)-len(ext)]
	}
	return base
}
