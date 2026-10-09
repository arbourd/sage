package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var validateCmd = &cobra.Command{
	Use:   "validate <dir>",
	Short: "Validate local skill directories without installing anything",
	Long: `Validate every skill found under <dir> against the Agent Skills essentials.

Discovery reuses the same walk as ` + "`sage add`" + `: any directory containing a
SKILL.md is a skill, and scaffolding, fixture, vendored, and dependency trees
(.git, templates, testdata, vendor, node_modules) are skipped.

Each skill is checked for a SKILL.md with YAML frontmatter, non-empty name and
description, a name that matches its directory and the portable naming
standard, and an allowed-tools field that is a string rather than a list.

Nothing is written, no manifest is touched, and no network is used.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runValidate(args[0])
	},
}

func init() {
	rootCmd.AddCommand(validateCmd)
}

// validateResult is one skill's verdict: its directory name and, when it
// failed, every reason (joined into a single FAIL line).
type validateResult struct {
	name    string
	reasons []string
}

// runValidate discovers every skill under dirArg, checks each one, prints the
// report, and returns an error (exit 1) when any skill fails. The directory is
// resolved against the current working directory exactly like `sage add`.
func runValidate(dirArg string) error {
	root, err := expandPath(dirArg)
	if err != nil {
		return err
	}
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("local path %q: %w", dirArg, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("local path %q is not a directory", dirArg)
	}

	skills, err := findSkills(root)
	if err != nil {
		return err
	}
	if len(skills) == 0 {
		fmt.Printf("no skills found under %s\n", dirArg)
		return fmt.Errorf("no skills found under %s", dirArg)
	}
	slices.Sort(skills)

	results := make([]validateResult, 0, len(skills))
	passed, failed := 0, 0
	for _, rel := range skills {
		skillDir := filepath.Join(root, filepath.FromSlash(rel))
		r := validateResult{name: filepath.Base(skillDir), reasons: validateSkill(skillDir)}
		results = append(results, r)
		if len(r.reasons) == 0 {
			passed++
		} else {
			failed++
		}
	}

	for _, r := range results {
		if len(r.reasons) == 0 {
			fmt.Printf("ok %s\n", r.name)
			continue
		}
		fmt.Printf("FAIL %s: %s\n", r.name, strings.Join(r.reasons, "; "))
	}
	fmt.Printf("%d passed, %d failed\n", passed, failed)

	if failed > 0 {
		return fmt.Errorf("%d skill(s) failed validation", failed)
	}
	return nil
}

// validateSkill checks one skill directory against the Agent Skills essentials
// and returns every reason it fails, or nil when it passes. Checks are
// independent: each failing requirement contributes its own reason.
func validateSkill(skillDir string) []string {
	data, _, err := readSkillManifest(skillDir)
	if err != nil {
		return []string{err.Error()}
	}
	if len(data) == 0 {
		return []string{"missing SKILL.md"}
	}

	fm, err := parseSkillFrontmatter(data)
	if err != nil {
		return []string{err.Error()}
	}

	var reasons []string
	dirName := filepath.Base(skillDir)

	if node, ok := fm["name"]; !ok || !isNonEmptyScalar(node) {
		reasons = append(reasons, "missing required key: name")
	} else {
		name := node.Value
		if name != dirName {
			reasons = append(reasons, fmt.Sprintf("name %q does not match directory %q", name, dirName))
		}
		if _, err := validateResourceName(name); err != nil {
			reasons = append(reasons, err.Error())
		}
	}

	if node, ok := fm["description"]; !ok || !isNonEmptyScalar(node) {
		reasons = append(reasons, "missing required key: description")
	}

	if node, ok := fm["allowed-tools"]; ok {
		switch {
		case node.Kind != yaml.ScalarNode:
			reasons = append(reasons, "allowed-tools must be a string, not a list")
		case node.Tag == "!!null" || strings.TrimSpace(node.Value) == "":
			reasons = append(reasons, "allowed-tools must be a non-empty string")
		}
	}

	return reasons
}

// isNonEmptyScalar reports whether a frontmatter node is a scalar with a
// non-blank value. An explicit null (`name:` with no value) is not a name.
func isNonEmptyScalar(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && node.Tag != "!!null" && strings.TrimSpace(node.Value) != ""
}
