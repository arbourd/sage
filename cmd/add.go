package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var addCmd = &cobra.Command{
	Use:   "add <repo|local-path>",
	Short: "Add resources from a git repository or local directory (auto-detects type)",
	Long: `Add resources from a git repository or local directory. Automatically detects
resource types (skills, agents, tasks, memories) and installs them all.

Local directory (symlinked — edits are live):
  sage add ~/code/my-skills
  sage add ./my-skill
  sage add /absolute/path/to/skills

  When the path contains multiple resources they are all linked. Run
  'sage sync' later to pick up new resources added to the directory.

Accepted formats for remote <repo>:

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

		repo, ref, resPath := parseRepoArg(arg, addRef, addPath)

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
	if _, err := validateResourceName(name); err != nil {
		return err
	}

	r := Resource{Name: name, Repo: repo, Path: resPath, Ref: ref}
	if err := addToConfig(cfg, kind, r); err != nil {
		return err
	}
	fmt.Printf("Syncing %s %q from %s (path: %s) ...\n", kind, name, repo, resPath)
	txns, err := syncResourceFromDir(agentsDir, kind, tmpDir, r)
	if err != nil {
		return fmt.Errorf("sync failed: %w", err)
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
	for _, p := range kinds[KindSkill]    { items = append(items, entry{KindSkill, p}) }
	for _, p := range kinds[KindAgent]    { items = append(items, entry{KindAgent, p}) }
	for _, p := range kinds[KindTask]     { items = append(items, entry{KindTask, p}) }
	for _, p := range kinds[KindMemory]   { items = append(items, entry{KindMemory, p}) }
	for _, p := range kinds[KindCommand]  { items = append(items, entry{KindCommand, p}) }

	if len(items) == 0 {
		return fmt.Errorf("no resources (skills, agents, tasks, memories, or commands) found in %s", repo)
	}

	var summary []string
	if n := len(kinds[KindSkill]);   n > 0 { summary = append(summary, fmt.Sprintf("%d skill(s)", n)) }
	if n := len(kinds[KindAgent]);   n > 0 { summary = append(summary, fmt.Sprintf("%d agent(s)", n)) }
	if n := len(kinds[KindTask]);    n > 0 { summary = append(summary, fmt.Sprintf("%d task(s)", n)) }
	if n := len(kinds[KindMemory]);  n > 0 { summary = append(summary, fmt.Sprintf("%d memory file(s)", n)) }
	if n := len(kinds[KindCommand]); n > 0 { summary = append(summary, fmt.Sprintf("%d command(s)", n)) }
	fmt.Printf("  Found %s\n", strings.Join(summary, ", "))
	fmt.Println("  Installing all ...")

	for _, it := range items {
		name := resourceName(it.kind, it.path, repo)
		if len(items) == 1 && addName != "" {
			name = addName
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		r := Resource{Name: name, Repo: repo, Path: it.path, Ref: ref}
		if err := addToConfig(cfg, it.kind, r); err != nil {
			return err
		}
		fmt.Printf("  Syncing %s %q ...\n", it.kind, name)
		txns, err := syncResourceFromDir(agentsDir, it.kind, tmpDir, r)
		if err != nil {
			return fmt.Errorf("sync failed for %q: %w", name, err)
		}
		if err := cfg.Save(agentsDir); err != nil {
			_ = rollbackAll(txns)
			return fmt.Errorf("saving manifest for %q: %w", name, err)
		}
		if err := commitAll(txns); err != nil {
			return fmt.Errorf("committing %q: %w", name, err)
		}
		fmt.Printf("  ✓ %s\n", name)
	}
	return nil
}

// resourceName derives the local name for a resource from its repo path and kind.
func resourceName(kind ResourceKind, path, repo string) string {
	if kind == KindMemory {
		base := filepath.Base(path)
		return strings.TrimSuffix(base, ".md")
	}
	if kind == KindCommand {
		return filepath.Base(path)
	}
	if path == "." {
		return repoName(repo)
	}
	return filepath.Base(path)
}

func addToConfig(cfg *Config, kind ResourceKind, r Resource) error {
	switch kind {
	case KindSkill:
		return cfg.AddSkill(r)
	case KindAgent:
		return cfg.AddAgent(r)
	case KindTask:
		return cfg.AddTask(r)
	case KindMemory:
		return cfg.AddMemory(r)
	case KindCommand:
		return cfg.AddCommand(r)
	default:
		return fmt.Errorf("unknown resource kind %q", kind)
	}
}

func init() {
	addCmd.Flags().StringVar(&addPath, "path", "", "path to resource within the repo or local directory")
	addCmd.Flags().StringVar(&addName, "name", "", "local resource name (default: derived from path)")
	addCmd.Flags().StringVar(&addRef, "ref", "", "git branch, tag, or commit to track")
	rootCmd.AddCommand(addCmd)
}

// addLocalSource handles `sage add <local-path>`.
// Resources are symlinked (not copied) so edits in the source are live.
// Running `sage sync` later will discover new resources added to the directory.
func addLocalSource(arg string) error {
	if addName != "" {
		if _, err := validateResourceName(addName); err != nil {
			return err
		}
	}
	absDir, err := expandPath(arg)
	if err != nil {
		return err
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return fmt.Errorf("local path %q: %w", arg, err)
	}

	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		return err
	}

	// Single .md file → memory.
	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(absDir), ".md") {
			return fmt.Errorf("local path %q is not a directory or .md file", arg)
		}
		name := addName
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(absDir), filepath.Ext(absDir))
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		r := Resource{Name: name, LocalPath: filepath.Dir(absDir), Path: filepath.Base(absDir)}
		if err := cfg.AddMemory(r); err != nil {
			return err
		}
		fmt.Printf("Linking memory %q → %s\n", name, absDir)
		txns, err := syncLocalResource(agentsDir, KindMemory, r)
		if err != nil {
			return err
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
	}

	// --path: install a specific sub-resource within absDir.
	if addPath != "" {
		subAbs := filepath.Join(absDir, filepath.FromSlash(addPath))
		subInfo, err := os.Stat(subAbs)
		if err != nil {
			return fmt.Errorf("local path %q: %w", subAbs, err)
		}
		if !subInfo.IsDir() {
			if !strings.EqualFold(filepath.Ext(addPath), ".md") {
				return fmt.Errorf("path %q is not a directory or .md file", addPath)
			}
			name := addName
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(addPath), filepath.Ext(addPath))
			}
			if _, err := validateResourceName(name); err != nil {
				return err
			}
			r := Resource{Name: name, LocalPath: absDir, Path: filepath.ToSlash(addPath)}
			if err := cfg.AddMemory(r); err != nil {
				return err
			}
			fmt.Printf("Linking memory %q → %s\n", name, subAbs)
			txns, err := syncLocalResource(agentsDir, KindMemory, r)
			if err != nil {
				return err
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
		}
		kind, _ := localResourceKind(subAbs)
		if kind == "" {
			kind = KindSkill
		}
		name := addName
		if name == "" {
			name = filepath.Base(addPath)
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		r := Resource{Name: name, LocalPath: absDir, Path: filepath.ToSlash(addPath)}
		if err := addToConfig(cfg, kind, r); err != nil {
			return err
		}
		fmt.Printf("Linking %s %q → %s\n", kind, name, subAbs)
		txns, err := syncLocalResource(agentsDir, kind, r)
		if err != nil {
			return err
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
	}

	// absDir itself is a single resource (has a marker file).
	if kind, ok := localResourceKind(absDir); ok {
		name := addName
		if name == "" {
			name = filepath.Base(absDir)
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		// Use the parent as LocalPath so `sage sync` can re-scan siblings.
		r := Resource{Name: name, LocalPath: filepath.Dir(absDir), Path: filepath.Base(absDir)}
		if err := addToConfig(cfg, kind, r); err != nil {
			return err
		}
		fmt.Printf("Linking %s %q → %s\n", kind, name, absDir)
		txns, err := syncLocalResource(agentsDir, kind, r)
		if err != nil {
			return err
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
	}

	// Scan absDir for all resource types.
	fmt.Printf("Scanning %s ...\n", absDir)
	kinds, err := detectKinds(absDir)
	if err != nil {
		return fmt.Errorf("detecting resources: %w", err)
	}

	type item struct {
		kind ResourceKind
		path string
	}
	var items []item
	for _, p := range kinds[KindSkill]   { items = append(items, item{KindSkill, p}) }
	for _, p := range kinds[KindAgent]   { items = append(items, item{KindAgent, p}) }
	for _, p := range kinds[KindTask]    { items = append(items, item{KindTask, p}) }
	for _, p := range kinds[KindMemory]  { items = append(items, item{KindMemory, p}) }
	for _, p := range kinds[KindCommand] { items = append(items, item{KindCommand, p}) }

	if len(items) == 0 {
		return fmt.Errorf("no resources found in %s", absDir)
	}

	var summary []string
	if n := len(kinds[KindSkill]);   n > 0 { summary = append(summary, fmt.Sprintf("%d skill(s)", n)) }
	if n := len(kinds[KindAgent]);   n > 0 { summary = append(summary, fmt.Sprintf("%d agent(s)", n)) }
	if n := len(kinds[KindTask]);    n > 0 { summary = append(summary, fmt.Sprintf("%d task(s)", n)) }
	if n := len(kinds[KindMemory]);  n > 0 { summary = append(summary, fmt.Sprintf("%d memory file(s)", n)) }
	if n := len(kinds[KindCommand]); n > 0 { summary = append(summary, fmt.Sprintf("%d command(s)", n)) }
	fmt.Printf("  Found %s\n", strings.Join(summary, ", "))
	fmt.Println("  Linking all ...")

	for _, it := range items {
		name := resourceName(it.kind, it.path, absDir)
		if len(items) == 1 && addName != "" {
			name = addName
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		r := Resource{Name: name, LocalPath: absDir, Path: it.path}
		if err := addToConfig(cfg, it.kind, r); err != nil {
			return err
		}
		fmt.Printf("  Linking %s %q ...\n", it.kind, name)
		txns, err := syncLocalResource(agentsDir, it.kind, r)
		if err != nil {
			return fmt.Errorf("link failed for %q: %w", name, err)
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
