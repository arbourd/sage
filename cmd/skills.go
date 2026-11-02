package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// removePreview controls preview modes for `sage <kind> remove`.
var removePreview bool
var removePreviewJSON bool

// removePlan is one row of the remove preview report.
type removePlan struct {
	Kind   ResourceKind `json:"kind"`
	Name   string       `json:"name"`
	Source string       `json:"source"`
	Dests  []string     `json:"dests"`
}

// removePlanOutput is the stable machine-readable shape of
// `sage <kind> remove --preview --json`.
type removePlanOutput struct {
	Plans []removePlan `json:"plans"`
	Count int          `json:"count"`
}

func buildRemovePlan(cfg *Config, kind ResourceKind, name string) (removePlan, error) {
	tracked, ok := findConfigResource(cfg, kind, name)
	if !ok {
		spec := kindSpecFor(kind)
		msg := fmt.Sprintf("%s %q not found in manifest", spec.Singular, name)
		var names []string
		for _, r := range cfg.Resources(kind) {
			names = append(names, r.Name)
		}
		if hint := didYouMean(name, names); hint != "" {
			msg += hint
		}
		return removePlan{}, fmt.Errorf("%s", msg)
	}
	source := tracked.Repo
	if tracked.LocalPath != "" {
		source = tracked.LocalPath
		if tracked.Path != "" && tracked.Path != "." {
			source = tracked.LocalPath + "/" + tracked.Path
		}
	} else if tracked.Path != "" && tracked.Path != "." {
		source = tracked.Repo + "/" + tracked.Path
	}
	dests, skipped, err := managedDestinations(agentsDir, kind, tracked)
	if err != nil {
		return removePlan{}, err
	}
	dests = append(dests, skipped...)
	return removePlan{Kind: kind, Name: tracked.Name, Source: source, Dests: dests}, nil
}

func printRemovePreview(plan removePlan) {
	fmt.Printf("Would remove %s %q (source: %s)\n", plan.Kind, plan.Name, plan.Source)
	if len(plan.Dests) == 0 {
		fmt.Println("  (no filesystem destinations found)")
	} else {
		for _, d := range plan.Dests {
			fmt.Printf("  would remove %s\n", d)
		}
	}
	fmt.Printf("Would remove %d resource(s) from manifest. Preview only - nothing changed.\n", 1)
	if plan.Source != "" {
		fmt.Printf("  Undo: %s\n", removalUndoHint(plan))
	}
}

func removalUndoHint(plan removePlan) string {
	return fmt.Sprintf("sage add %s  (re-add %s %q)", shellQuote(plan.Source), plan.Kind, plan.Name)
}

func printRemovePreviewJSON(plan removePlan) {
	out := removePlanOutput{Plans: []removePlan{plan}, Count: 1}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}

var skillsCmd = &cobra.Command{
	Use:     "skills",
	Aliases: []string{"skill"},
	Short:   "Manage skills",
}

var (
	addPath string
	addName string
	addRef  string
)

var skillSpec = kindSpecFor(KindSkill)

var skillsAddCmd = func() *cobra.Command {
	cmd := newKindAddCmd(skillSpec, &addPath, &addName, &addRef)
	cmd.Use = "add <repo|local-path>"
	cmd.Short = "Add a skill from a git repository or local directory"
	cmd.Long = `Add a skill from a git repository or local directory.

Local directory (symlinked - edits are live):
  sage skills add ~/code/my-skills
  sage skills add ./my-skill

  A directory with SKILL.md is linked as one skill; a directory of skill
  subdirectories links them all. 'sage sync' picks up new ones later.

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
    sage skills add npx skills@latest add spf13/go-skills/cobra-viper`
	return cmd
}()
var skillsListCmd = newKindListCmd(skillSpec)
var skillsRemoveCmd = newKindRemoveCmd(skillSpec)

func init() {
	skillsAddCmd.Flags().StringVar(&addPath, "path", "", "path to skill directory within repo")
	skillsAddCmd.Flags().StringVar(&addName, "name", "", "local skill name (default: from path)")
	skillsAddCmd.Flags().StringVar(&addRef, "ref", "", "git branch, tag, or commit to track")
	skillsAddCmd.Flags().BoolVar(&addPreview, "preview", false, "show what would install without writing anything")
	skillsAddCmd.Flags().BoolVar(&addPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	skillsRemoveCmd.Flags().BoolVar(&removePreview, "preview", false, "show what would remove without changing anything")
	skillsRemoveCmd.Flags().BoolVar(&removePreviewJSON, "json", false, "output preview report as JSON (requires --preview)")

	skillsCmd.AddCommand(skillsAddCmd)
	skillsCmd.AddCommand(skillsListCmd)
	skillsCmd.AddCommand(skillsRemoveCmd)
	rootCmd.AddCommand(skillsCmd)
}

// repoName extracts a name from a repo URL.
func repoName(repo string) string {
	base := filepath.Base(repo)
	if ext := filepath.Ext(base); ext == ".git" {
		base = base[:len(base)-len(ext)]
	}
	return base
}
