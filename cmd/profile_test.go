package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func setupProfileTestGlobalDir(t *testing.T) (string, string) {
	t.Helper()
	fakeHome := t.TempDir()
	setTestHome(t, fakeHome)
	globalDir := filepath.Join(fakeHome, ".agents")
	srcRepo := filepath.Join(fakeHome, "src-skills")

	for _, s := range []string{"i-have-adhd", "go", "ebitengineer", "balance-check", "article-writing"} {
		skillDir := filepath.Join(srcRepo, s)
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "---\nname: " + s + "\ndescription: test skill " + s + "\n---\n# " + s + "\n"
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		// Pre-install into globalDir/skills/<name> as symlink (simulating `sage sync`).
		installedSkill := filepath.Join(globalDir, "skills", s)
		if err := os.MkdirAll(filepath.Dir(installedSkill), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := createLink(skillDir, installedSkill); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles: map[string]ProfileSpec{
			"core": {
				Description: "Always-on baseline skills",
			},
			"go": {
				Description: "Go engineering",
				DetectFiles: []string{"go.mod"},
			},
			"game-dev": {
				Description: "2D games",
				Includes:    []string{"go"},
				DetectFiles: []string{"GDD.md"},
				DetectGrep:  []string{"go.mod:github.com/hajimehoshi/ebiten"},
			},
			"writing": {
				Description: "Article pipeline",
				DetectFiles: []string{"concept.md"},
			},
		},
		Skills: []Resource{
			{Name: "i-have-adhd", LocalPath: srcRepo, Path: "i-have-adhd", Profiles: []string{"core"}},
			{Name: "go", LocalPath: srcRepo, Path: "go", Profiles: []string{"go"}},
			{Name: "ebitengineer", LocalPath: srcRepo, Path: "ebitengineer", Profiles: []string{"game-dev"}},
			{Name: "balance-check", LocalPath: srcRepo, Path: "balance-check", Profiles: []string{"game-dev"}},
			{Name: "article-writing", LocalPath: srcRepo, Path: "article-writing", Profiles: []string{"writing"}},
		},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}
	return globalDir, fakeHome
}

func TestLocalProfileUsePreviewSwitchAndClear(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	projectDir := t.TempDir()
	localAgents := filepath.Join(projectDir, ".agents")

	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Preview game-dev (includes go -> 3 skills: go, ebitengineer, balance-check).
	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"game-dev"}, true, true, false, &buf); err != nil {
		t.Fatalf("preview executeLocalProfileUse: %v", err)
	}
	var previewRep ProfileUseReport
	if err := json.Unmarshal(buf.Bytes(), &previewRep); err != nil {
		t.Fatalf("unmarshal preview JSON: %v", err)
	}
	if !previewRep.Preview || previewRep.Linked != 3 || previewRep.Pruned != 0 {
		t.Fatalf("unexpected preview report: %+v", previewRep)
	}
	if _, err := os.Stat(filepath.Join(localAgents, "skills", "ebitengineer")); !os.IsNotExist(err) {
		t.Fatalf("preview must not create symlinks on disk")
	}

	// 2. Live activation of game-dev.
	buf.Reset()
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"game-dev"}, false, true, false, &buf); err != nil {
		t.Fatalf("live executeLocalProfileUse: %v", err)
	}
	for _, wantSkill := range []string{"go", "ebitengineer", "balance-check"} {
		p := filepath.Join(localAgents, "skills", wantSkill, "SKILL.md")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected skill %s linked at %s: %v", wantSkill, p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(localAgents, ".gitignore")); err != nil {
		t.Fatalf("expected .agents/.gitignore to be created: %v", err)
	}

	// 3. Switch to writing -> prunes go/ebitengineer/balance-check, links article-writing.
	buf.Reset()
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"writing"}, false, true, false, &buf); err != nil {
		t.Fatalf("switch to writing: %v", err)
	}
	var switchRep ProfileUseReport
	if err := json.Unmarshal(buf.Bytes(), &switchRep); err != nil {
		t.Fatal(err)
	}
	if switchRep.Linked != 1 || switchRep.Pruned != 3 {
		t.Fatalf("expected +1 linked, -3 pruned on switch, got %+v", switchRep)
	}
	if _, err := os.Lstat(filepath.Join(localAgents, "skills", "ebitengineer")); !os.IsNotExist(err) {
		t.Fatalf("expected ebitengineer symlink to be pruned")
	}
	if _, err := os.Stat(filepath.Join(localAgents, "skills", "article-writing", "SKILL.md")); err != nil {
		t.Fatalf("expected article-writing to be linked: %v", err)
	}

	// 4. Clear local profiles -> prunes article-writing.
	buf.Reset()
	if err := executeLocalProfileClear(localAgents, false, true, &buf); err != nil {
		t.Fatalf("clear local profiles: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(localAgents, "skills", "article-writing")); !os.IsNotExist(err) {
		t.Fatalf("expected article-writing symlink to be pruned on clear")
	}
}

func TestGlobalProfileUseSeedsCatalogAndPrunesInactive(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}

	// Activate only "core" globally.
	var buf bytes.Buffer
	if err := executeGlobalProfileUse(globalDir, cfg, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeGlobalProfileUse: %v", err)
	}

	// Catalog must retain all 5 skills.
	for _, s := range []string{"i-have-adhd", "go", "ebitengineer", "balance-check", "article-writing"} {
		catSkill := filepath.Join(globalDir, "catalog", "skills", s, "SKILL.md")
		if _, err := os.Stat(catSkill); err != nil {
			t.Fatalf("expected %s in catalog at %s: %v", s, catSkill, err)
		}
	}

	// Active global skills/ must have i-have-adhd and NOT have article-writing.
	if _, err := os.Stat(filepath.Join(globalDir, "skills", "i-have-adhd", "SKILL.md")); err != nil {
		t.Fatalf("expected core skill i-have-adhd to remain active globally: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(globalDir, "skills", "article-writing")); !os.IsNotExist(err) {
		t.Fatalf("expected inactive skill article-writing to be pruned from global active skills")
	}

	// Even with global restricted to core, a local project can still activate game-dev from catalog!
	projectDir := t.TempDir()
	localAgents := filepath.Join(projectDir, ".agents")
	buf.Reset()
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"game-dev"}, false, true, false, &buf); err != nil {
		t.Fatalf("local game-dev from catalog: %v", err)
	}
	if _, err := os.Stat(filepath.Join(localAgents, "skills", "ebitengineer", "SKILL.md")); err != nil {
		t.Fatalf("expected local project to link ebitengineer from global catalog: %v", err)
	}

	// Global clear restores all 5 skills to global active skills/.
	buf.Reset()
	if err := executeGlobalProfileClear(globalDir, cfg, false, true, &buf); err != nil {
		t.Fatalf("executeGlobalProfileClear: %v", err)
	}
	for _, s := range []string{"i-have-adhd", "go", "ebitengineer", "balance-check", "article-writing"} {
		if _, err := os.Stat(filepath.Join(globalDir, "skills", s, "SKILL.md")); err != nil {
			t.Fatalf("expected %s restored to global active skills after clear: %v", s, err)
		}
	}
}

func TestProfileMaterializesUnprofiledCommands(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	globalDir := filepath.Join(fakeHome, ".agents")
	if err := os.MkdirAll(filepath.Join(globalDir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	commandFile := filepath.Join(globalDir, "commands", "demo.md")
	if err := os.WriteFile(commandFile, []byte("---\ndescription: demo\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {Description: "Always-on baseline"}},
		// Discovered command: tracked, but no profiles.
		Commands: []Resource{{Name: "demo.md", Path: "commands/demo.md"}},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}

	// Global materialization must keep an unprofiled command active.
	var buf bytes.Buffer
	if err := executeGlobalProfileUse(globalDir, cfg, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeGlobalProfileUse: %v", err)
	}
	if _, err := os.Stat(filepath.Join(globalDir, "commands", "demo.md")); err != nil {
		t.Fatalf("expected the unprofiled command to stay active in %s/commands: %v", globalDir, err)
	}

	// Local materialization must link it into the project too.
	localAgents := filepath.Join(t.TempDir(), ".agents")
	buf.Reset()
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	if _, err := os.Stat(filepath.Join(localAgents, "commands", "demo.md")); err != nil {
		t.Fatalf("expected command to be materialized into %s/commands: %v", localAgents, err)
	}
}

func TestLocalProfileUseSkipsUnavailableCommandSource(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}
	// A manifest entry whose source was never installed must not fail the switch.
	cfg.Commands = []Resource{{Name: "ghost.md", Path: "commands/ghost.md"}}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}

	localAgents := filepath.Join(t.TempDir(), ".agents")
	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("a missing command source must not fail the switch: %v", err)
	}
	var rep ProfileUseReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Skipped != 1 {
		t.Fatalf("expected 1 skipped resource, got %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(localAgents, "skills", "i-have-adhd", "SKILL.md")); err != nil {
		t.Fatalf("expected the rest of the profile to materialize: %v", err)
	}
}

func TestGlobalProfilePrunesOrphanedGeminiSkills(t *testing.T) {
	globalDir, fakeHome := setupProfileTestGlobalDir(t)

	// Simulate an inactive skill ('article-writing') already removed from
	// ~/.agents/skills/ but still stranded in ~/.gemini/config/skills/.
	if err := os.RemoveAll(filepath.Join(globalDir, "skills", "article-writing")); err != nil {
		t.Fatal(err)
	}
	gemStale := filepath.Join(fakeHome, ".gemini", "config", "skills", "article-writing")
	if err := os.MkdirAll(gemStale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gemStale, "SKILL.md"), []byte("---\nname: article-writing\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := executeGlobalProfileUse(globalDir, cfg, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeGlobalProfileUse: %v", err)
	}
	if _, err := os.Lstat(gemStale); !os.IsNotExist(err) {
		t.Fatalf("expected stale ~/.gemini/config/skills/article-writing to be pruned, stat err=%v", err)
	}
}

// resolvedTempDir returns a temp directory whose path holds no symlinked
// component, so a link target compared as a string is compared exactly. macOS
// hands out /var/folders/... paths that resolve through /private/var.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolving %s: %v", dir, err)
	}
	return resolved
}

// linkTarget returns the absolute target of the symlink at path.
func linkTarget(t *testing.T, path string) string {
	t.Helper()
	target, err := os.Readlink(path)
	if err != nil {
		t.Fatalf("reading link %s: %v", path, err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return target
}

// catalogChainFixture lays out the install a locally-sourced skill gets while a
// profile is active: the skill's real directory lives outside ~/.agents and its
// catalog entry is a link to it, so a link at the catalog entry is a chain.
func catalogChainFixture(t *testing.T) (globalDir, realSkill, catalogSkill string, cfg *Config) {
	t.Helper()
	home := resolvedTempDir(t)
	setTestHome(t, home)
	globalDir = filepath.Join(home, ".agents")
	realSkill = filepath.Join(home, "code", "steve-skills", "agentsview")
	mkFile(t, realSkill, "SKILL.md", "---\nname: agentsview\ndescription: chain fixture\n---\n")

	catalogSkill = filepath.Join(globalDir, "catalog", "skills", "agentsview")
	if err := os.MkdirAll(filepath.Dir(catalogSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createLink(realSkill, catalogSkill); err != nil {
		t.Fatal(err)
	}

	cfg = &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
		Profiles:       map[string]ProfileSpec{"core": {Description: "Core"}},
		Skills: []Resource{
			{Name: "agentsview", LocalPath: realSkill, Profiles: []string{"core"}},
		},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}
	return globalDir, realSkill, catalogSkill, cfg
}

// TestGlobalProfileActivationLinksSingleHopThroughCatalog pins the Windows
// contract: the active entry must reach the skill's content in one hop even
// though the catalog entry it is derived from is itself a link. Two reparse
// points in one open are untraversable on Windows, which is what made the Gemini
// mirror skip these skills (PR #7) instead of reading them.
func TestGlobalProfileActivationLinksSingleHopThroughCatalog(t *testing.T) {
	globalDir, realSkill, catalogSkill, cfg := catalogChainFixture(t)

	if _, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	active := filepath.Join(globalDir, "skills", "agentsview")
	target := linkTarget(t, active)
	if !samePath(target, realSkill) {
		t.Fatalf("active skill links to %s, want the skill's real path %s (catalog entry %s)", target, realSkill, catalogSkill)
	}
	// Asserted on the target's own depth (Lstat), never by following it.
	fi, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("lstat link target %s: %v", target, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("active skill %s -> %s is a two-hop chain", active, target)
	}
	if resolved, err := filepath.EvalSymlinks(active); err != nil || !samePath(resolved, realSkill) {
		t.Fatalf("EvalSymlinks(%s) = %q, %v; want %s", active, resolved, err, realSkill)
	}
}

// TestGlobalProfileActivationRepairsCatalogChain pins the upgrade: a chain left
// by an older release is rewritten to the single-hop target by the next
// reconciliation, because a chain that resolves to the same content would
// otherwise be reported current forever.
func TestGlobalProfileActivationRepairsCatalogChain(t *testing.T) {
	globalDir, realSkill, catalogSkill, cfg := catalogChainFixture(t)
	active := filepath.Join(globalDir, "skills", "agentsview")
	if err := createLink(catalogSkill, active); err != nil {
		t.Fatal(err)
	}

	report, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Linked != 1 || report.Unchanged != 0 {
		t.Fatalf("expected the chained entry to be relinked, got %+v", report)
	}
	if got := linkTarget(t, active); !samePath(got, realSkill) {
		t.Fatalf("active skill still links to %s, want %s", got, realSkill)
	}
}

// TestGlobalProfileActivationLinkIsIdempotent pins that the single-hop link is
// stable: a second reconcile and the preview's own plan both see it as current.
func TestGlobalProfileActivationLinkIsIdempotent(t *testing.T) {
	globalDir, realSkill, _, cfg := catalogChainFixture(t)

	if _, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false); err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	second, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false)
	if err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if second.Linked != 0 || second.Pruned != 0 || second.Unchanged != 1 {
		t.Fatalf("second reconcile rewrote a current link: %+v", second)
	}

	report, actions := planProfileActivation(globalDir, cfg, false)
	if len(actions) != 0 || report.Linked != 0 {
		t.Fatalf("preview plan disagrees with the applied tree: report=%+v actions=%+v", report, actions)
	}
	if got := linkTarget(t, filepath.Join(globalDir, "skills", "agentsview")); !samePath(got, realSkill) {
		t.Fatalf("active skill links to %s, want %s", got, realSkill)
	}
}

// TestGlobalProfileActivationKeepsRealCatalogEntryLink pins the POSIX
// regression: when the catalog holds the content itself there is no chain to
// break, and the active entry links at the catalog entry exactly as before.
func TestGlobalProfileActivationKeepsRealCatalogEntryLink(t *testing.T) {
	home := resolvedTempDir(t)
	setTestHome(t, home)
	globalDir := filepath.Join(home, ".agents")
	catalogSkill := filepath.Join(globalDir, "catalog", "skills", "core-skill")
	mkFile(t, catalogSkill, "SKILL.md", "---\nname: core-skill\ndescription: core\n---\n")

	cfg := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
		Profiles:       map[string]ProfileSpec{"core": {Description: "Core"}},
		Skills: []Resource{
			{Name: "core-skill", LocalPath: catalogSkill, Profiles: []string{"core"}},
		},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}

	if _, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	active := filepath.Join(globalDir, "skills", "core-skill")
	if got := linkTarget(t, active); !samePath(got, catalogSkill) {
		t.Fatalf("active skill links to %s, want the catalog entry %s", got, catalogSkill)
	}
}

// TestLocalProfileUseLinksSingleHop pins the same contract for a project-local
// .agents tree, which resolves its sources out of the global catalog.
func TestLocalProfileUseLinksSingleHop(t *testing.T) {
	globalDir, realSkill, _, cfg := catalogChainFixture(t)
	localAgents := filepath.Join(resolvedTempDir(t), ".agents")

	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"core"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}

	active := filepath.Join(localAgents, "skills", "agentsview")
	target := linkTarget(t, active)
	if !samePath(target, realSkill) {
		t.Fatalf("local skill links to %s, want the skill's real path %s", target, realSkill)
	}
	if fi, err := os.Lstat(target); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("local skill %s -> %s is a two-hop chain (err=%v)", active, target, err)
	}
}

// TestLinkSourceTargetParity cross-checks the memoized link-source fast path
// against the uncached full walk. On Linux the cache is live, so this covers the
// fast path itself; on darwin and windows linkSourceTarget always takes the full
// walk, so both sides agree by construction and only the parity contract holds.
func TestLinkSourceTargetParity(t *testing.T) {
	base := resolvedTempDir(t)
	realParent := filepath.Join(base, "real-parent")
	dirA := filepath.Join(realParent, "dir-a")
	fileA := filepath.Join(realParent, "file-a")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileA, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	symParent := filepath.Join(base, "sym-parent")
	if err := os.Symlink(realParent, symParent); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}
	symLeaf := filepath.Join(realParent, "sym-leaf")
	if err := os.Symlink(dirA, symLeaf); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}
	deepDir := filepath.Join(base, "deep", "nested")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	otherDir := filepath.Join(base, "other-dir")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	deepOtherDir := filepath.Join(base, "deep", "other-dir")
	if err := os.MkdirAll(deepOtherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	symDeep := filepath.Join(base, "sym-deep")
	if err := os.Symlink(deepDir, symDeep); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}

	sep := string(filepath.Separator)
	cases := []struct {
		name string
		src  string
	}{
		{name: "dir via symlink parent", src: filepath.Join(symParent, "dir-a")},
		{name: "dir with trailing separator", src: filepath.Join(symParent, "dir-a") + sep},
		{name: "regular file with trailing separator", src: filepath.Join(symParent, "file-a") + sep},
		{name: "symlink leaf via symlink parent", src: filepath.Join(symParent, "sym-leaf")},
		{name: "symlink leaf with trailing separator", src: filepath.Join(symParent, "sym-leaf") + sep},
		{name: "non-clean dotdot through symlink leaf", src: symLeaf + sep + ".." + sep + "file-a"},
		{name: "non-clean dotdot through symlink deep to other-dir with trailing separator", src: symDeep + sep + ".." + sep + "other-dir" + sep},
		{name: "non-clean dotdot through symlink deep with trailing separator", src: symDeep + sep + ".." + sep},
		{name: "non-clean dotdot through missing with trailing separator", src: filepath.Join(base, "missing") + sep + ".." + sep + "other-dir" + sep},
		{name: "missing path with trailing separator", src: filepath.Join(symParent, "missing") + sep},
		{name: "root path", src: sep},
	}

	cache := newResourceResolveCache()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := linkSourceTarget(tc.src, nil)
			got := linkSourceTarget(tc.src, cache)
			if got != want {
				t.Fatalf("linkSourceTarget(%q) = %q, want %q with cache", tc.src, got, want)
			}
		})
	}
}

// TestLinkSourceTargetTrailingSlashSymlinkParent pins the lexical
// collapse regression: filepath.Clean rewrites "<sub>/link/../real/" to
// "<sub>/real", but when "link" is a symlink the kernel resolves ".." inside
// the link's target, so the cached fast path must defer to the full walk.
// Like TestLinkSourceTargetParity it exercises the fast path on Linux only and
// checks parity everywhere else.
func TestLinkSourceTargetTrailingSlashSymlinkParent(t *testing.T) {
	base := resolvedTempDir(t)
	sub := filepath.Join(base, "sub")
	other := filepath.Join(sub, "other")
	realDir := filepath.Join(sub, "real")
	deepOther := filepath.Join(other, "deeper")
	for _, dir := range []string{other, realDir, deepOther} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("other", filepath.Join(sub, "link")); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}
	deepLink := filepath.Join(sub, "deep-link")
	if err := os.Symlink(filepath.Join("other", "deeper"), deepLink); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}

	sep := string(filepath.Separator)
	link := filepath.Join(sub, "link")
	cases := []string{
		// The reported repro: "link/../real/" must not collapse to "sub/real".
		link + sep + ".." + sep + "real" + sep,
		link + sep + ".." + sep,
		// The distinguishing case: the link target is one level below the
		// symlink's directory, so lexical collapse names a different path.
		deepLink + sep + ".." + sep,
		deepLink + sep + ".." + sep + "real" + sep,
	}
	cache := newResourceResolveCache()
	for _, src := range cases {
		want := linkSourceTarget(src, nil)
		if got := linkSourceTarget(src, cache); got != want {
			t.Fatalf("linkSourceTarget(%q) = %q, want %q with cache, %q without", src, got, want, src)
		}
	}
}
