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

var skillsCmd = &cobra.Command{
	Use:     "skills",
	Aliases: []string{"skill"},
	Short:   "Manage skills",
}

// --- add ---

var (
	addPath string
	addName string
	addRef  string
)

var skillsAddCmd = &cobra.Command{
	Use:   "add <repo|local-path>",
	Short: "Add a skill from a git repository or local directory",
	Long: `Add a skill from a git repository or local directory.

Local directory (symlinked — edits are live):
  sage skills add ~/code/my-skills
  sage skills add ./my-skill

  A directory containing SKILL.md is linked as a single skill.
  A directory containing multiple skill subdirectories links them all.
  Run 'sage sync' later to pick up new skills added to the directory.

Accepted formats for remote <repo>:

  Full git URL:
    sage skills add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage skills add https://github.com/owner/repo/tree/main/skill-name

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage skills add owner/repo/skill-name
    sage skills add spf13/go-skills/go

  npx install command (paste directly from a skill's README):
    sage skills add npx skills@latest add owner/repo/skill-name
    sage skills add npx skills@latest add spf13/go-skills/cobra-viper`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if addName != "" {
			if _, err := validateResourceName(addName); err != nil {
				return err
			}
		}
		arg := strings.Join(args, " ")
		if isLocalPath(arg) {
			return addLocalSource(arg)
		}

		repo, ref, skillPath, err := parseRepoArg(arg, addRef, addPath)
		if err != nil {
			return err
		}
		if hasCredentials(repo) {
			return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
		}

		// Auto-detect skill path if not provided.
		if skillPath == "" {
			fmt.Printf("Cloning %s to detect skills ...\n", redactURL(repo))
			tmpDir, err := cloneRepo(repo, ref)
			if err != nil {
				return redactError(err)
			}
			defer os.RemoveAll(tmpDir)

			paths, err := findSkills(tmpDir)
			if err != nil {
				return fmt.Errorf("searching for skills: %w", err)
			}

			switch len(paths) {
			case 0:
				return fmt.Errorf("no SKILL.md found in repo; use --path to specify the skill directory")
			case 1:
				skillPath = paths[0]
				fmt.Printf("  Found skill at: %s\n", skillPath)
			default:
				fmt.Println("  Multiple skills found:")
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
					s := Resource{
						Name: name,
						Repo: repo,
						Path: p,
						Ref:  ref,
					}
					batch = append(batch, batchItem{Kind: KindSkill, Resource: s})
				}
				if err := validateBatch(cfg, batch); err != nil {
					return err
				}
				tracker := newSkillManifestCollisionTracker()
				for _, b := range batch {
					s := b.Resource
					name := s.Name
					if err := cfg.AddSkill(s); err != nil {
						return err
					}
					fmt.Printf("  Syncing %q ...\n", name)
					txns, err := syncSkillFromDir(agentsDir, tmpDir, s, tracker)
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

		name := addName
		if name == "" {
			if skillPath == "." {
				name = repoName(repo)
			} else {
				name = filepath.Base(skillPath)
			}
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		s := Resource{
			Name: name,
			Repo: repo,
			Path: skillPath,
			Ref:  ref,
		}

		if err := cfg.AddSkill(s); err != nil {
			return err
		}
		tracker := newSkillManifestCollisionTracker()
		fmt.Printf("Syncing skill %q from %s (path: %s) ...\n", name, redactURL(repo), skillPath)
		txns, err := syncSkill(agentsDir, s, tracker)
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

		slices.SortFunc(cfg.Skills, func(a, b Skill) int {
			return cmp.Compare(a.Name, b.Name)
		})

		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tSOURCE\tPATH\tREF")
		for _, s := range cfg.Skills {
			source := redactURL(s.Repo)
			ref := s.Ref
			if s.LocalPath != "" {
				source = s.LocalPath
				ref = "(local)"
			} else if ref == "" {
				ref = "(default)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Name, source, s.Path, ref)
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
		cfg, err := LoadConfigForRemove(agentsDir)
		if err != nil {
			return err
		}

		tracked, _ := findConfigResource(cfg, KindSkill, name)
		storedName, ok := cfg.RemoveSkill(name)
		if !ok {
			return fmt.Errorf("skill %q not found in manifest", name)
		}

		if _, err := validateResourceName(storedName); err == nil {
			tracked.Name = storedName
			// Resolve every destination before deleting any, so a containment
			// failure on a later root cannot leave earlier roots removed.
			dests, skipped, err := managedDestinations(agentsDir, KindSkill, tracked)
			if err != nil {
				return err
			}
			for _, skillDir := range skipped {
				fmt.Printf("warning: leaving %s in place (not managed by Sage)\n", skillDir)
			}
			for _, skillDir := range dests {
				if err := os.RemoveAll(skillDir); err != nil {
					return fmt.Errorf("removing %s: %w", skillDir, err)
				}
			}
		}

		if err := cfg.SaveForRemove(agentsDir); err != nil {
			return err
		}

		fmt.Printf("Removed skill %q\n", storedName)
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
