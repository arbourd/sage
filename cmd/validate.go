package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var validateJSON bool

var validateCmd = &cobra.Command{
	Use:   "validate [<dir>]",
	Short: "Validate local skill directories without installing anything",
	Long: `Validate every skill found under <dir> against the Agent Skills essentials.

Discovery reuses the same walk as ` + "`sage add`" + `: any directory containing a
SKILL.md is a skill, and scaffolding, fixture, vendored, and dependency trees
(.git, templates, testdata, vendor, node_modules) are skipped.

Each skill is checked for a SKILL.md with YAML frontmatter, non-empty name and
description, a name that matches its directory and the portable naming
standard, and an allowed-tools field that is a string rather than a list.

Nothing is written, no manifest is touched, and no network is used.
When <dir> is omitted it defaults to the current directory.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		return runValidateWithJSON(dir, validateJSON)
	},
}

func init() {
	validateCmd.Flags().BoolVar(&validateJSON, "json", false, "output report as JSON")
	rootCmd.AddCommand(validateCmd)
}

// validateResult is one skill's verdict: its directory name and, when it
// failed, every reason (joined into a single FAIL line).
type validateResult struct {
	name    string
	reasons []string
}

// validateJSONEntry is one skill's verdict in the JSON report.
type validateJSONEntry struct {
	Name    string   `json:"name"`
	OK      bool     `json:"ok"`
	Reasons []string `json:"reasons,omitempty"`
}

// validateJSONSummary aggregates the run for JSON consumers.
type validateJSONSummary struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	Total  int `json:"total"`
}

// validateJSONOutput is the stable machine-readable shape of
// `sage validate --json`. Results mirrors the human report order
// (sorted by discovery path); summary mirrors the trailer line.
// Keys are additive-only.
type validateJSONOutput struct {
	Results []validateJSONEntry `json:"results"`
	Summary validateJSONSummary `json:"summary"`
	Error   string              `json:"error,omitempty"`
}

func printValidateJSON(results []validateResult, passed, failed int, errMsg string) {
	entries := make([]validateJSONEntry, 0, len(results))
	for _, r := range results {
		e := validateJSONEntry{Name: r.name, OK: len(r.reasons) == 0}
		if len(r.reasons) != 0 {
			e.Reasons = r.reasons
		}
		entries = append(entries, e)
	}
	out := validateJSONOutput{
		Results: entries,
		Summary: validateJSONSummary{Passed: passed, Failed: failed, Total: passed + failed},
		Error:   errMsg,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}

// runValidate is the legacy entrypoint preserved for direct callers in
// tests. It delegates to runValidateWithJSON with JSON disabled.
func runValidate(dirArg string) error {
	return runValidateWithJSON(dirArg, false)
}

// runValidateWithJSON discovers every skill under dirArg, checks each one,
// and prints either the human report or a stable JSON document. It never
// writes to disk or the manifest and never uses the network. An error (exit
// 1) is returned when any skill fails or when no skills are found, so CI can
// gate on exit status while also parsing JSON from stdout.
func runValidateWithJSON(dirArg string, asJSON bool) error {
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
		msg := fmt.Sprintf("no skills found under %s", dirArg)
		if asJSON {
			printValidateJSON(nil, 0, 0, msg)
			fmt.Fprintln(os.Stderr, msg)
			fmt.Fprintln(os.Stderr, "(looked for SKILL.md — run 'sage validate' on a directory containing a skill, or 'sage add spf13/go-skills/go --preview' for a remote starter)")
		} else {
			fmt.Printf("no skills found under %s\n", dirArg)
			fmt.Println("(looked for SKILL.md — run 'sage validate' on a directory containing a skill, or 'sage add spf13/go-skills/go --preview' for a remote starter)")
		}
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

	if asJSON {
		printValidateJSON(results, passed, failed, "")
	} else {
		for _, r := range results {
			if len(r.reasons) == 0 {
				fmt.Printf("%s ok %s\n", colorCheck(), colorize(r.name, ansiGreen))
				continue
			}
			fmt.Printf("%s FAIL %s: %s\n", colorCross(), colorize(r.name, ansiRed), strings.Join(r.reasons, "; "))
		}
		if failed > 0 {
			fmt.Printf("%s %d passed, %d failed  —  fix and re-run: sage validate %s\n", colorCross(), passed, failed, root)
		} else {
			fmt.Printf("%s %d passed, %d failed  —  sage add %s --preview to install\n", colorCheck(), passed, failed, root)
		}
	}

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
