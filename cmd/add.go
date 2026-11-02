package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var addCmd = &cobra.Command{
	Use:   "add <repo|local-path>",
	Short: "Add resources from a git repo or local directory",
	Long: `Add resources from a git repository or local directory. Detects
skills, agents, tasks, memories, and commands and installs them all.

Local directory (symlinked — edits are live):
  sage add ~/code/my-skills
  sage add ./my-skill
  sage add /absolute/path/to/skills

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
		if addPreviewJSON && !addPreview {
			return fmt.Errorf("--json requires --preview")
		}
		if addName != "" {
			if _, err := validateResourceName(addName); err != nil {
				return err
			}
		}
		arg := strings.Join(args, " ")
		if isLocalPath(arg) {
			if addLatestTag {
				return fmt.Errorf("--latest-tag requires a remote repository, not a local path")
			}
			return addLocalSource(arg)
		}

		repo, ref, resPath, err := parseRepoArg(arg, addRef, addPath)
		if err != nil {
			return err
		}
		if hasCredentials(repo) {
			return fmt.Errorf("source URL must not contain credentials: %s", redactURL(repo))
		}

		if addLatestTag {
			if ref != "" {
				return fmt.Errorf("cannot combine --latest-tag with an explicit ref")
			}
			latest, err := resolveLatestTag(repo)
			if err != nil {
				return err
			}
			ref = latest
		}

		if !addPreview || !addPreviewJSON {
			fmt.Printf("Cloning %s ...\n", redactURL(repo))
		}
		tmpDir, err := cloneRepo(repo, ref)
		if err != nil {
			return redactError(err)
		}
		defer os.RemoveAll(tmpDir)

		cfg, err := LoadConfig(agentsDir)
		if err != nil {
			return err
		}

		if resPath != "" {
			if addPreview {
				plans, err := planSingleRepo(repo, resPath, tmpDir)
				if err != nil {
					return err
				}
				printAddPreview(cfg, plans, repo, ref)
				return nil
			}
			return addSinglePath(cfg, repo, ref, resPath, tmpDir)
		}

		if addPreview {
			_, plans, err := planAllRepo(repo, tmpDir)
			if err != nil {
				return err
			}
			printAddPreview(cfg, plans, repo, ref)
			return nil
		}

		return addAllKinds(cfg, repo, ref, tmpDir)
	},
}

// addPreview is set by --preview to resolve and print an install plan without
// mutating the filesystem or manifest.
var addPreview bool

// addPreviewJSON is set by `sage add --preview --json`: render the preview
// report as stable JSON on stdout rather than the human table. It requires
// --preview and is validated in RunE before any clone.
var addPreviewJSON bool

// addLatestTag is set by --latest-tag to pin the newest remote tag instead of
// the default branch.
var addLatestTag bool

// addProfiles is set by --profile to tag added resources with one or more profile names.
var addProfiles []string

func perKindAddPreviewJSONViolation() error {
	if addPreviewJSON && !addPreview {
		return fmt.Errorf("--json requires --preview")
	}
	return nil
}

// kindPathItem is a detected resource: its kind and repo- or local-relative path.
type kindPathItem struct {
	kind ResourceKind
	path string
}

// kindPathItems flattens a detectKinds result into the canonical kind order
// used for install summaries and batch validation.
func kindPathItems(kinds map[ResourceKind][]string) []kindPathItem {
	var items []kindPathItem
	for _, k := range allResourceKinds {
		for _, p := range kinds[k] {
			items = append(items, kindPathItem{k, p})
		}
	}
	return items
}

// kindSummary renders the "N skill(s), M agent(s)" summary for detected kinds.
func kindSummary(kinds map[ResourceKind][]string) string {
	var summary []string
	for _, k := range allResourceKinds {
		n := len(kinds[k])
		if n == 0 {
			continue
		}
		if k == KindMemory {
			summary = append(summary, fmt.Sprintf("%d memory file(s)", n))
		} else if k == KindCommand {
			summary = append(summary, fmt.Sprintf("%d command(s)", n))
		} else {
			summary = append(summary, fmt.Sprintf("%d %s(s)", n, k))
		}
	}
	return strings.Join(summary, ", ")
}

// resourcePlan is one resource an `add` invocation has resolved to install: its
// kind, local name, source sub-path, and primary destination under agentsDir.
// The install path and --preview both build plans through planItems so kind
// detection, naming, and destination resolution cannot drift between them.
type resourcePlan struct {
	Kind      ResourceKind
	Name      string
	Path      string // repo-relative or local-relative sub-path
	LocalPath string // local source directory; empty for remote resources
	Dest      string // primary destination under agentsDir
}

// planItems names and locates each detected item. base is the repo URL or local
// directory resourceName derives root-level names from; the --name override
// applies only when exactly one item is detected, matching install behaviour.
func planItems(base string, items []kindPathItem) ([]resourcePlan, error) {
	plans := make([]resourcePlan, 0, len(items))
	for _, it := range items {
		name := kindResourceName(it.kind, it.path, base)
		if len(items) == 1 && addName != "" {
			name = addName
		}
		dest, err := containedResourceDestination(agentsDir, it.kind, name)
		if err != nil {
			return nil, err
		}
		plans = append(plans, resourcePlan{Kind: it.kind, Name: name, Path: it.path, Dest: dest})
	}
	return plans, nil
}

// detectRepoResource resolves the single resource at resPath inside a cloned
// repo to a kind/path item, applying the same Lstat, symlink, and special-file
// refusals the install path makes so preview and install reject identically.
func detectRepoResource(resPath, tmpDir string) (kindPathItem, error) {
	cleanRel, err := repoRelPath(resPath)
	if err != nil {
		return kindPathItem{}, err
	}
	fullPath, err := containedRepoPath(tmpDir, cleanRel)
	if err != nil {
		return kindPathItem{}, err
	}
	info, err := os.Lstat(fullPath)
	if err != nil {
		return kindPathItem{}, fmt.Errorf("path %q not found in repo: %w", resPath, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return kindPathItem{}, fmt.Errorf("unsupported symlink in remote resource: %s", fullPath)
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return kindPathItem{}, fmt.Errorf("unsupported special file (%s): %s", specialFileType(info.Mode()), fullPath)
	}

	if !info.IsDir() {
		if !strings.EqualFold(filepath.Ext(resPath), ".md") {
			return kindPathItem{}, fmt.Errorf("path %q is not a directory or .md file", resPath)
		}
		return kindPathItem{KindMemory, resPath}, nil
	}

	entries, err := os.ReadDir(fullPath)
	if err != nil {
		return kindPathItem{}, fmt.Errorf("reading directory %q: %w", resPath, err)
	}
	kind := KindSkill // default when no recognised marker is found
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
	return kindPathItem{kind, resPath}, nil
}

// planSingleRepo resolves the resource at resPath within a cloned repo to an
// install plan, without mutating anything.
func planSingleRepo(repo, resPath, tmpDir string) ([]resourcePlan, error) {
	item, err := detectRepoResource(resPath, tmpDir)
	if err != nil {
		return nil, err
	}
	return planItems(repo, []kindPathItem{item})
}

// planAllRepo detects every resource in a cloned repo and resolves each to an
// install plan, in the canonical kind order. kinds is returned for summary
// rendering.
func planAllRepo(repo, tmpDir string) (map[ResourceKind][]string, []resourcePlan, error) {
	kinds, err := detectKinds(tmpDir)
	if err != nil {
		return nil, nil, fmt.Errorf("detecting resources: %w", err)
	}
	items := kindPathItems(kinds)
	if len(items) == 0 {
		return kinds, nil, fmt.Errorf("no resources (skills, agents, tasks, memories, or commands) found in %s", redactURL(repo))
	}
	plans, err := planItems(repo, items)
	if err != nil {
		return nil, nil, err
	}
	return kinds, plans, nil
}

// localResourcePlan resolves a single local resource to an install plan.
func localResourcePlan(kind ResourceKind, name, localPath, path string) (resourcePlan, error) {
	dest, err := containedResourceDestination(agentsDir, kind, name)
	if err != nil {
		return resourcePlan{}, err
	}
	return resourcePlan{Kind: kind, Name: name, Path: path, LocalPath: localPath, Dest: dest}, nil
}

// printAddPreview renders the resolved plan and returns without touching disk.
// A non-empty remoteRepo describes a remote source; an empty one means the
// resources come from a local directory (symlinked). Resources already in the
// manifest are annotated rather than treated as errors.
func printAddPreview(cfg *Config, plans []resourcePlan, remoteRepo, ref string) {
	if addPreviewJSON {
		printAddPreviewJSON(cfg, plans, remoteRepo, ref)
		return
	}
	for _, p := range plans {
		var src string
		if p.LocalPath != "" {
			src = "symlink → " + localSourcePath(p.LocalPath, p.Path)
		} else {
			refDisplay := ref
			if refDisplay == "" {
				refDisplay = "default"
			}
			src = fmt.Sprintf("copy from %s (path: %s, ref: %s)", redactURL(remoteRepo), p.Path, refDisplay)
		}
		status := ""
		if _, ok := findConfigResource(cfg, p.Kind, p.Name); ok {
			status = " (already tracked)"
		}
		fmt.Printf("  %s %q → %s [%s]%s\n", p.Kind, p.Name, p.Dest, src, status)
	}
	hasExisting := false
	for _, p := range plans {
		if _, ok := findConfigResource(cfg, p.Kind, p.Name); ok {
			hasExisting = true
			break
		}
	}
	if hasExisting {
		fmt.Printf("%d resource(s) would be installed (some already tracked). Preview only — nothing changed. Re-run without --preview to apply.\n", len(plans))
	} else {
		fmt.Printf("%d resource(s) would be installed. Preview only — nothing changed. Re-run without --preview to apply.\n", len(plans))
	}
}

// addPreviewJSONEntry is one row of the JSON preview report for `sage add --preview --json`.
type addPreviewJSONEntry struct {
	Kind           ResourceKind `json:"kind"`
	Name           string       `json:"name"`
	Path           string       `json:"path"`
	Dest           string       `json:"dest"`
	Source         string       `json:"source"`
	Ref            string       `json:"ref,omitempty"`
	AlreadyTracked bool         `json:"already_tracked"`
}

// addPreviewJSONOutput is the stable machine-readable shape of
// `sage add --preview --json`. Entries mirrors the install plan; source and
// ref are top-level for convenience. Keys are additive-only.
type addPreviewJSONOutput struct {
	Entries []addPreviewJSONEntry `json:"entries"`
	Source  string                `json:"source,omitempty"`
	Ref     string                `json:"ref,omitempty"`
	Count   int                   `json:"count"`
}

func printAddPreviewJSON(cfg *Config, plans []resourcePlan, remoteRepo, ref string) {
	je := make([]addPreviewJSONEntry, 0, len(plans))
	for _, p := range plans {
		_, already := findConfigResource(cfg, p.Kind, p.Name)
		src := ""
		if p.LocalPath != "" {
			src = localSourcePath(p.LocalPath, p.Path)
		} else {
			src = redactURL(remoteRepo)
		}
		je = append(je, addPreviewJSONEntry{
			Kind:           p.Kind,
			Name:           p.Name,
			Path:           p.Path,
			Dest:           p.Dest,
			Source:         src,
			Ref:            ref,
			AlreadyTracked: already,
		})
	}
	out := addPreviewJSONOutput{
		Entries: je,
		Source:  remoteRepo,
		Ref:     ref,
		Count:   len(je),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}

// localSourcePath is the link target a local resource installs from, matching
// syncLocalResource's source resolution.
func localSourcePath(localPath, path string) string {
	resolved, err := resolveLocalPath(localPath)
	if err == nil && resolved != "" {
		localPath = resolved
	}
	if path != "" && path != "." {
		return filepath.Join(localPath, filepath.FromSlash(path))
	}
	return localPath
}

// addSinglePath installs one resource from a known path within a cloned repo,
// auto-detecting its kind from markers found at that path.
func addSinglePath(cfg *Config, repo, ref, resPath, tmpDir string) error {
	plans, err := planSingleRepo(repo, resPath, tmpDir)
	if err != nil {
		return err
	}
	p := plans[0]
	r := Resource{Name: p.Name, Repo: repo, Path: p.Path, Ref: ref, Profiles: normalizeProfileList(addProfiles)}
	if err := cfg.AddResource(p.Kind, r); err != nil {
		return err
	}
	tracker := newSkillManifestCollisionTracker()
	fmt.Printf("Syncing %s %q from %s (path: %s) ...\n", p.Kind, p.Name, redactURL(repo), p.Path)
	txns, err := syncResourceFromDir(agentsDir, p.Kind, tmpDir, r, tracker)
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
	fmt.Printf("  ✓ %s\n", p.Name)
	touchLastSync(agentsDir, cfg)
	printAddDone(1)
	return nil
}

// installBatch installs a validated batch of resources from an already-cloned
// tmpDir using the same transactional commit path as installLocalBatch. It
// collapses the duplicated AddResource→sync→Save→commit loop shared by remote
// and local batch installs.
func installBatch(cfg *Config, items []batchItem, tmpDir string) error {
	tracker := newSkillManifestCollisionTracker()
	for _, b := range items {
		name := b.Resource.Name
		r := b.Resource
		if err := cfg.AddResource(b.Kind, r); err != nil {
			return err
		}
		fmt.Printf("  Syncing %s %q ...\n", b.Kind, name)
		txns, err := syncResourceFromDir(agentsDir, b.Kind, tmpDir, r, tracker)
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

func addAllKinds(cfg *Config, repo, ref, tmpDir string) error {
	kinds, plans, err := planAllRepo(repo, tmpDir)
	if err != nil {
		return err
	}
	fmt.Printf("  Found %s\n", kindSummary(kinds))
	fmt.Println("  Installing all ...")

	var batch []batchItem
	for _, p := range plans {
		r := Resource{Name: p.Name, Repo: repo, Path: p.Path, Ref: ref, Profiles: normalizeProfileList(addProfiles)}
		batch = append(batch, batchItem{Kind: p.Kind, Resource: r})
	}
	if err := validateBatch(cfg, batch); err != nil {
		return err
	}
	if err := installBatch(cfg, batch, tmpDir); err != nil {
		return err
	}
	touchLastSync(agentsDir, cfg)
	printAddDone(len(batch))
	return nil
}

// findConfigResource returns a copy of the tracked resource with the given name
// in the given kind, if one exists.
func findConfigResource(cfg *Config, kind ResourceKind, name string) (Resource, bool) {
	slice := cfg.Resources(kind)
	for _, r := range slice {
		if r.Name == name {
			return r, true
		}
	}
	// Match the case-insensitive fallback used by removeResource, so the remove
	// handlers resolve the same entry the removal actually acts on.
	for _, r := range slice {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	return Resource{}, false
}

// installLocalOne installs one local resource: validates, optionally previews,
// then links via syncLocalResource with transactional manifest handling.
// srcDesc is shown in "Linking … → <srcDesc>" progress output.
func installLocalOne(cfg *Config, kind ResourceKind, name, localPath, path, srcDesc string, tracker *skillManifestCollisionTracker) error {
	if addPreview {
		plan, err := localResourcePlan(kind, name, localPath, path)
		if err != nil {
			return err
		}
		printAddPreview(cfg, []resourcePlan{plan}, "", "")
		return nil
	}
	r := Resource{Name: name, LocalPath: portableLocalPath(localPath), Path: path, Profiles: normalizeProfileList(addProfiles)}
	if err := cfg.AddResource(kind, r); err != nil {
		return err
	}
	fmt.Printf("Linking %s %q → %s\n", kind, name, srcDesc)
	txns, err := syncLocalResource(agentsDir, kind, r, tracker)
	if err != nil {
		if len(txns) == 0 {
			_, _ = cfg.RemoveResource(kind, name)
			return err
		}
		if serr := cfg.Save(agentsDir); serr != nil {
			_ = rollbackAll(txns)
			_, _ = cfg.RemoveResource(kind, name)
			return fmt.Errorf("%w (saving manifest: %v)", err, serr)
		}
		if cerr := commitAll(txns); cerr != nil {
			return fmt.Errorf("%w (commit: %v)", err, cerr)
		}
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
	touchLastSync(agentsDir, cfg)
	printAddDone(1)
	return nil
}
func installLocalBatch(cfg *Config, batch []batchItem, tracker *skillManifestCollisionTracker) error {
	for _, b := range batch {
		name := b.Resource.Name
		r := b.Resource
		if err := cfg.AddResource(b.Kind, r); err != nil {
			return err
		}
		fmt.Printf("  Linking %s %q ...\n", b.Kind, name)
		txns, err := syncLocalResource(agentsDir, b.Kind, r, tracker)
		if err != nil {
			if len(txns) == 0 {
				_, _ = cfg.RemoveResource(b.Kind, name)
				return fmt.Errorf("link failed for %q: %w", name, err)
			}
			if serr := cfg.Save(agentsDir); serr != nil {
				_ = rollbackAll(txns)
				_, _ = cfg.RemoveResource(b.Kind, name)
				return fmt.Errorf("link failed for %q: %w (saving manifest: %v)", name, err, serr)
			}
			if cerr := commitAll(txns); cerr != nil {
				return fmt.Errorf("link failed for %q: %w (commit: %v)", name, err, cerr)
			}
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

func init() {
	addCmd.Flags().StringVar(&addPath, "path", "", "resource path within source (file or directory)")
	addCmd.Flags().StringVar(&addName, "name", "", "local resource name (default: from path)")
	addCmd.Flags().StringVar(&addRef, "ref", "", "git branch, tag, or commit to track")
	addCmd.Flags().BoolVar(&addLatestTag, "latest-tag", false, "track the newest remote tag (semver-aware)")
	addCmd.Flags().BoolVar(&addPreview, "preview", false, "show what would install without writing anything")
	addCmd.Flags().BoolVar(&addPreviewJSON, "json", false, "output preview report as JSON (requires --preview)")
	addCmd.Flags().StringSliceVar(&addProfiles, "profile", nil, "profile(s) to tag added resource(s) with")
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
	absDir, err := resolveLocalPath(arg)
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
	tracker := newSkillManifestCollisionTracker()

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
		return installLocalOne(cfg, KindMemory, name, filepath.Dir(absDir), filepath.Base(absDir), absDir, tracker)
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
			return installLocalOne(cfg, KindMemory, name, absDir, filepath.ToSlash(addPath), subAbs, tracker)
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
		return installLocalOne(cfg, kind, name, absDir, filepath.ToSlash(addPath), subAbs, tracker)
	}

	if kind, ok := localResourceKind(absDir); ok {
		name := addName
		if name == "" {
			name = filepath.Base(absDir)
		}
		if _, err := validateResourceName(name); err != nil {
			return err
		}
		return installLocalOne(cfg, kind, name, filepath.Dir(absDir), filepath.Base(absDir), absDir, tracker)
	}

	// Scan absDir for all resource types.
	if !(addPreview && addPreviewJSON) {
		fmt.Printf("Scanning %s ...\n", absDir)
	}
	kinds, err := detectKinds(absDir)
	if err != nil {
		return fmt.Errorf("detecting resources: %w", err)
	}

	items := kindPathItems(kinds)
	if len(items) == 0 {
		return fmt.Errorf("no resources in %s (looked for SKILL.md, agent.md, task.md, memories/*.md, commands/*) — try: sage add spf13/go-skills/go --preview", absDir)
	}

	if !(addPreview && addPreviewJSON) {
		fmt.Printf("  Found %s\n", kindSummary(kinds))
	}

	plans, err := planItems(absDir, items)
	if err != nil {
		return err
	}
	for i := range plans {
		plans[i].LocalPath = absDir
	}
	// Preview reports the plan and exits before any mutation-adjacent
	// validation (validateBatch/collision checks) or install progress output.
	if addPreview {
		printAddPreview(cfg, plans, "", "")
		return nil
	}

	fmt.Println("  Linking all ...")

	var batch []batchItem
	portableDir := portableLocalPath(absDir)
	for _, p := range plans {
		r := Resource{Name: p.Name, LocalPath: portableDir, Path: p.Path, Profiles: normalizeProfileList(addProfiles)}
		batch = append(batch, batchItem{Kind: p.Kind, Resource: r})
	}
	if err := validateBatch(cfg, batch); err != nil {
		return err
	}

	if err := installLocalBatch(cfg, batch, tracker); err != nil {
		return err
	}
	touchLastSync(agentsDir, cfg)
	printAddDone(len(batch))
	return nil
}
