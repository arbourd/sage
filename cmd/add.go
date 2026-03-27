package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var addCmd = &cobra.Command{
	Use:   "add <repo>",
	Short: "Add resources from a git repository (auto-detects type)",
	Long: `Add resources from a git repository. Automatically detects resource types
(skills, agents, tasks, memories) and installs them all.

Accepted formats for <repo>:

  Full git URL:
    sage add https://github.com/owner/repo.git

  GitHub tree URL (sets repo, branch, and path automatically):
    sage add https://github.com/owner/repo/tree/main/resource-name

  GitHub shorthand owner/repo/path (uses repo's default branch):
    sage add owner/repo/resource-name
    sage add spf13/go-skills/cobra-viper

  npx install command (paste directly from a resource's README):
    sage add npx skills@latest add owner/repo/resource-name

When --path is omitted, the entire repo is scanned and all resources found
are installed. When --path points to a directory, the resource type is
inferred from its marker file (SKILL.md, agent.md, task.md). When --path
points to a .md file, it is installed as a memory.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		repo, ref, resPath := parseRepoArg(args[0], addRef, addPath)

		fmt.Printf("Cloning %s ...\n", repo)
		tmpDir, err := cloneRepo(repo, ref)
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmpDir)

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if resPath != "" {
			return addSinglePath(cfg, repo, ref, resPath, tmpDir)
		}

		return addAllKinds(cfg, repo, ref, tmpDir)
	},
}

// addSinglePath installs one resource from a known path within a cloned repo,
// auto-detecting its kind from markers found at that path.
func addSinglePath(cfg *Config, repo, ref, resPath, tmpDir string) error {
	fullPath := filepath.Join(tmpDir, filepath.FromSlash(resPath))
	info, err := os.Stat(fullPath)
	if err != nil {
		return fmt.Errorf("path %q not found in repo: %w", resPath, err)
	}

	var kind ResourceKind
	var name string

	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(resPath), ".md") {
			return fmt.Errorf("path %q is not a directory or .md file", resPath)
		}
		kind = KindMemory
		base := filepath.Base(resPath)
		name = strings.TrimSuffix(base, ".md")
	} else {
		entries, err := os.ReadDir(fullPath)
		if err != nil {
			return fmt.Errorf("reading directory %q: %w", resPath, err)
		}
		kind = KindSkill // default when no recognised marker is found
		for _, e := range entries {
			switch strings.ToLower(e.Name()) {
			case "agent.md":
				kind = KindAgent
			case "task.md":
				kind = KindTask
			case "skill.md":
				kind = KindSkill
			}
		}
		if resPath == "." {
			name = repoName(repo)
		} else {
			name = filepath.Base(resPath)
		}
	}

	if addName != "" {
		name = addName
	}

	r := Resource{Name: name, Repo: repo, Path: resPath, Ref: ref}
	addToConfig(cfg, kind, r)

	fmt.Printf("Syncing %s %q from %s (path: %s) ...\n", kind, name, repo, resPath)
	if err := syncResourceFromDir(agentsDir, kind, tmpDir, r); err != nil {
		return fmt.Errorf("sync failed: %w", err)
	}
	fmt.Printf("  ✓ %s\n", name)

	return cfg.Save(agentsDir)
}

// addAllKinds detects and installs every resource of every kind found in tmpDir.
func addAllKinds(cfg *Config, repo, ref, tmpDir string) error {
	kinds, err := detectKinds(tmpDir)
	if err != nil {
		return fmt.Errorf("detecting resources: %w", err)
	}

	type entry struct {
		kind ResourceKind
		path string
	}
	var items []entry
	for _, p := range kinds[KindSkill]  { items = append(items, entry{KindSkill, p}) }
	for _, p := range kinds[KindAgent]  { items = append(items, entry{KindAgent, p}) }
	for _, p := range kinds[KindTask]   { items = append(items, entry{KindTask, p}) }
	for _, p := range kinds[KindMemory] { items = append(items, entry{KindMemory, p}) }

	if len(items) == 0 {
		return fmt.Errorf("no resources (skills, agents, tasks, or memories) found in %s", repo)
	}

	var summary []string
	if n := len(kinds[KindSkill]);  n > 0 { summary = append(summary, fmt.Sprintf("%d skill(s)", n)) }
	if n := len(kinds[KindAgent]);  n > 0 { summary = append(summary, fmt.Sprintf("%d agent(s)", n)) }
	if n := len(kinds[KindTask]);   n > 0 { summary = append(summary, fmt.Sprintf("%d task(s)", n)) }
	if n := len(kinds[KindMemory]); n > 0 { summary = append(summary, fmt.Sprintf("%d memory file(s)", n)) }
	fmt.Printf("  Found %s\n", strings.Join(summary, ", "))
	fmt.Println("  Installing all ...")

	for _, it := range items {
		name := resourceName(it.kind, it.path, repo)
		if len(items) == 1 && addName != "" {
			name = addName
		}
		r := Resource{Name: name, Repo: repo, Path: it.path, Ref: ref}
		addToConfig(cfg, it.kind, r)
		fmt.Printf("  Syncing %s %q ...\n", it.kind, name)
		if err := syncResourceFromDir(agentsDir, it.kind, tmpDir, r); err != nil {
			return fmt.Errorf("sync failed for %q: %w", name, err)
		}
		fmt.Printf("  ✓ %s\n", name)
	}

	return cfg.Save(agentsDir)
}

// resourceName derives the local name for a resource from its repo path and kind.
func resourceName(kind ResourceKind, path, repo string) string {
	if kind == KindMemory {
		base := filepath.Base(path)
		return strings.TrimSuffix(base, ".md")
	}
	if path == "." {
		return repoName(repo)
	}
	return filepath.Base(path)
}

// addToConfig appends a resource to the appropriate config slice.
func addToConfig(cfg *Config, kind ResourceKind, r Resource) {
	switch kind {
	case KindSkill:
		cfg.AddSkill(r)
	case KindAgent:
		cfg.AddAgent(r)
	case KindTask:
		cfg.AddTask(r)
	case KindMemory:
		cfg.AddMemory(r)
	}
}

func init() {
	addCmd.Flags().StringVar(&addPath, "path", "", "path to resource within the repo")
	addCmd.Flags().StringVar(&addName, "name", "", "local resource name (default: derived from path)")
	addCmd.Flags().StringVar(&addRef, "ref", "", "git branch, tag, or commit to track")
	rootCmd.AddCommand(addCmd)
}
