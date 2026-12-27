package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/cobra"
)

// removePlan is one row of the remove preview report.
type removePlan struct {
	Kind    ResourceKind `json:"kind"`
	Name    string       `json:"name"`
	Source  string       `json:"source"`
	Dests   []string     `json:"dests"`
	Skipped []string     `json:"skipped,omitempty"`
}

// removePlanOutput is the stable machine-readable shape of
// `sage <kind> remove --preview --json`.
type removePlanOutput struct {
	Plans []removePlan `json:"plans"`
	Count int          `json:"count"`
}

func buildRemovePlan(agentsDir string, cfg *Config, kind ResourceKind, name string) (removePlan, error) {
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
		return removePlan{}, notFoundError(fmt.Errorf("%s", msg), fmt.Sprintf("sage %s list", spec.Plural))
	}
	redactedRepo := redactURL(tracked.Repo)
	source := redactedRepo
	if tracked.LocalPath != "" {
		source = tracked.LocalPath
		if tracked.Path != "" && tracked.Path != "." {
			source = tracked.LocalPath + "/" + tracked.Path
		}
	} else if tracked.Path != "" && tracked.Path != "." {
		source = redactedRepo + "/" + tracked.Path
	}
	dests, skipped, err := managedDestinations(agentsDir, kind, tracked)
	if err != nil {
		return removePlan{}, err
	}
	return removePlan{Kind: kind, Name: tracked.Name, Source: source, Dests: dests, Skipped: skipped}, nil
}

func printRemovePreviewTo(out io.Writer, plan removePlan) {
	_, _ = fmt.Fprintf(out, "Would remove %s %q (source: %s)\n", plan.Kind, plan.Name, plan.Source)
	if len(plan.Dests) == 0 && len(plan.Skipped) == 0 {
		_, _ = fmt.Fprintln(out, "  (no filesystem destinations found)")
	} else {
		for _, d := range plan.Dests {
			_, _ = fmt.Fprintf(out, "  would remove %s\n", d)
		}
		for _, s := range plan.Skipped {
			_, _ = fmt.Fprintf(out, "  would leave in place (not managed by Sage) %s\n", s)
		}
	}
	_, _ = fmt.Fprintf(out, "Would remove %d resource(s) from manifest. Preview only - nothing changed.\n", 1)
	if plan.Source != "" {
		_, _ = fmt.Fprintf(out, "  Undo: %s\n", removalUndoHint(plan))
	}
}

func removalUndoHint(plan removePlan) string {
	return fmt.Sprintf("sage add %s  (re-add %s %q)", shellQuote(plan.Source), plan.Kind, plan.Name)
}

func printRemovePreviewJSONTo(out io.Writer, plan removePlan) {
	doc := removePlanOutput{Plans: []removePlan{plan}, Count: 1}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(doc)
}

func newSkillsCmd(root *rootOptions) *cobra.Command {
	spec := kindSpecFor(KindSkill)
	skillsCmd := &cobra.Command{
		Use:     "skills",
		Aliases: []string{"skill"},
		Short:   "Manage skills",
	}

	addCmd := newKindAddCmd(root, spec, "path to skill directory within repo", "local skill name (default: from path)")
	addCmd.Use = "add <repo|local-path>"
	addCmd.Short = "Add a skill from a git repository or local directory"
	addCmd.Long = `Add a skill from a git repository or local directory.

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

	skillsCmd.AddCommand(
		addCmd,
		newKindListCmd(root, spec),
		newKindRemoveCmd(root, spec),
	)
	return skillsCmd
}

// repoName extracts a name from a repo URL.
func repoName(repo string) string {
	base := filepath.Base(repo)
	if ext := filepath.Ext(base); ext == ".git" {
		base = base[:len(base)-len(ext)]
	}
	return base
}
