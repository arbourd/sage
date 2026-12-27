package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenRevealCommandNeverLaunches(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"X.app", "x.command", "x.bat"} {
		target := filepath.Join(dir, name)
		if name == "X.app" {
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(target, []byte("echo hi\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}

		macBin, macArgs := openRevealCommand("darwin", target)
		if macBin != "open" || len(macArgs) != 2 || macArgs[0] != "-R" || macArgs[1] != target {
			t.Errorf("%s on darwin = (%q, %v), want (open, [-R %s])", name, macBin, macArgs, target)
		}

		linBin, linArgs := openRevealCommand("linux", target)
		if linBin != "xdg-open" || len(linArgs) != 1 {
			t.Errorf("%s on linux = (%q, %v), want xdg-open <dir>", name, linBin, linArgs)
		}
		if name != "X.app" && linArgs[0] != dir {
			t.Errorf("%s on linux passed file %q instead of parent dir %q", name, linArgs[0], dir)
		}
	}
}

func TestNoCmdExecInProdGo(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		src := string(data)
		if strings.Contains(src, "mklink") {
			t.Errorf("%s contains forbidden mklink reference", name)
		}
		if strings.Contains(src, `"/c"`) {
			t.Errorf("%s contains forbidden cmd /c invocation", name)
		}
	}
}

func TestEnsureOMPSkillsLinkRefusesRegularFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "agents-skills")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	ompSkills := filepath.Join(dir, "omp-skills")
	const sentinel = "precious user file"
	if err := os.WriteFile(ompSkills, []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	err := ensureOMPSkillsLink(target, ompSkills)
	if err == nil {
		t.Fatal("expected error refusing regular file at ompSkills, got nil")
	}
	got, rerr := os.ReadFile(ompSkills)
	if rerr != nil {
		t.Fatalf("regular file was deleted or unreadable: %v", rerr)
	}
	if string(got) != sentinel {
		t.Errorf("file content = %q, want %q", got, sentinel)
	}
}

func isUntrustedMountPointErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "untrusted mount point")
}

// requireLinkTraversal skips tests that must read through a newly created link
// when the environment refuses to traverse non-admin mount points.
func requireLinkTraversal(t *testing.T) {
	t.Helper()
	base := t.TempDir()
	src := filepath.Join(base, "src")
	dst := filepath.Join(base, "dst")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createLink(src, dst); err != nil {
		t.Skipf("links unavailable in this environment: %v", err)
	}
	if _, err := os.Stat(dst); isUntrustedMountPointErr(err) {
		t.Skipf("environment refuses traversing newly created mount point: %v", err)
	}
}

func TestEnsureOMPSkillsLinkFailsClosedOnMigrationError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod read-only restrictions are not enforced on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("chmod restrictions are bypassed by root")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target-skills")
	if err := os.MkdirAll(target, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(target, 0o755) })

	ompSkills := filepath.Join(dir, "omp-skills")
	skillDir := filepath.Join(ompSkills, "keep-me")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ensureOMPSkillsLink(target, ompSkills); err == nil {
		t.Fatal("expected error when migration into read-only target fails, got nil")
	}
	got, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("existing skill was lost after failed migration: %v", err)
	}
	if string(got) != "keep" {
		t.Errorf("content = %q, want keep", got)
	}
}

func TestEnsureOMPSkillsLinkFailsClosedOnReadDirError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0000 restrictions are not enforced on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("chmod restrictions are bypassed by root")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target-skills")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	ompSkills := filepath.Join(dir, "omp-skills")
	skillDir := filepath.Join(ompSkills, "keep-me")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ompSkills, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ompSkills, 0o755) })

	if err := ensureOMPSkillsLink(target, ompSkills); err == nil {
		t.Fatal("expected error when ReadDir fails, got nil")
	}
	if err := os.Chmod(ompSkills, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		t.Fatalf("skill was destroyed after ReadDir failure: %v", err)
	}
}

func TestGlobalProfileClearPreservesUnprofiledResources(t *testing.T) {
	requireLinkTraversal(t)
	globalDir := t.TempDir()
	home := filepath.Dir(globalDir)
	t.Setenv("HOME", home)
	// Seed an unprofiled skill in both active and catalog locations with no KnownProfiles.
	skillDir := filepath.Join(globalDir, "skills", "unprofiled")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: unprofiled\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "unprofiled", LocalPath: "", Repo: "https://example.invalid/repo", Path: "unprofiled"},
		},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := executeGlobalProfileClearQuiet(globalDir, cfg, false, false, false, &out); err != nil {
		t.Fatalf("executeGlobalProfileClearQuiet: %v", err)
	}
	if _, err := os.Stat(filepath.Join(globalDir, "skills", "unprofiled", "SKILL.md")); err != nil {
		t.Fatalf("unprofiled skill was pruned by clear --global: %v", err)
	}
}

func TestSeedCatalogFromActiveRepairsBrokenCatalogLink(t *testing.T) {
	requireLinkTraversal(t)
	globalDir := t.TempDir()
	catLink := filepath.Join(globalDir, "catalog", "skills", "foo")
	if err := os.MkdirAll(filepath.Dir(catLink), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(globalDir, "nonexistent"), catLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	activeDir := filepath.Join(globalDir, "skills", "foo")
	if err := os.MkdirAll(activeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(activeDir, "SKILL.md"), []byte("alive"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		Profiles:       map[string]ProfileSpec{"core": {Description: "core"}},
		ActiveProfiles: []string{"core"},
		Skills:         []Resource{{Name: "foo", Profiles: []string{"core"}}},
	}
	if err := seedCatalogFromActive(globalDir, cfg); err != nil {
		t.Fatalf("seedCatalogFromActive: %v", err)
	}
	if _, err := reconcileGlobalActiveProfiles(globalDir, cfg, false, false); err != nil {
		t.Fatalf("reconcileGlobalActiveProfiles: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(activeDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("active skill lost after broken catalog link: %v", err)
	}
	if string(got) != "alive" {
		t.Errorf("content = %q, want alive", got)
	}
}

func TestApplyProfileActivationSkipsSelfLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "skills", "self")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := applyProfileActivation([]profileAction{
		{Action: "link", Kind: KindSkill, Name: "self", Source: target, Target: target},
	})
	if err != nil {
		t.Fatalf("applyProfileActivation: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
	if err != nil {
		t.Fatalf("self-link destroyed target: %v", err)
	}
	if string(got) != "keep" {
		t.Errorf("content = %q, want keep", got)
	}
}

func TestApplyProfileActivationRollsBackOnLinkFailure(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "keep.txt"), []byte("prior"), 0o644); err != nil {
		t.Fatal(err)
	}

	orig := symlinkFn
	origJunction := junctionFn
	symlinkFn = func(_, _ string) error { return errors.New("boom") }
	junctionFn = func(_, _ string) error { return errors.New("boom") }
	t.Cleanup(func() {
		symlinkFn = orig
		junctionFn = origJunction
	})

	err := applyProfileActivation([]profileAction{
		{Action: "link", Kind: KindSkill, Name: "s", Source: src, Target: dst},
	})
	if err == nil {
		t.Fatal("expected error from failing symlinkFn")
	}
	got, rerr := os.ReadFile(filepath.Join(dst, "keep.txt"))
	if rerr != nil {
		t.Fatalf("prior dst not rolled back after createLink failure: %v", rerr)
	}
	if string(got) != "prior" {
		t.Errorf("content = %q, want prior", got)
	}
}

func TestExecuteLocalProfileUseRollsBackOnLinkFailure(t *testing.T) {
	globalDir := t.TempDir()
	localDir := t.TempDir()
	srcNew := filepath.Join(globalDir, "catalog", "skills", "s")
	srcOld := filepath.Join(t.TempDir(), "old-skill")
	for _, d := range []string{srcNew, srcOld} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(localDir, "skills", "s")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(srcOld, dst); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := writeProfileManagedMarker(localDir, []string{"skill:s"}); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {}},
		Skills:        []Resource{{Name: "s", Profiles: []string{"core"}}},
	}

	orig := symlinkFn
	origJunction := junctionFn
	symlinkFn = func(_, _ string) error { return errors.New("boom") }
	junctionFn = func(_, _ string) error { return errors.New("boom") }
	t.Cleanup(func() {
		symlinkFn = orig
		junctionFn = origJunction
	})

	var out bytes.Buffer
	err := executeLocalProfileUse(globalDir, cfg, localDir, []string{"core"}, false, false, false, &out)
	if err == nil {
		t.Fatal("expected error when createLink fails")
	}
	got, rerr := os.Readlink(dst)
	if rerr != nil {
		t.Fatalf("prior symlink lost after createLink failure: %v", rerr)
	}
	if !samePath(got, srcOld) {
		t.Errorf("restored link target = %q, want %q", got, srcOld)
	}
}

func TestExecuteLocalProfileUsePreservesUserRealDir(t *testing.T) {
	globalDir := t.TempDir()
	localDir := t.TempDir()
	catSkill := filepath.Join(globalDir, "catalog", "skills", "my-skill")
	if err := os.MkdirAll(catSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catSkill, "SKILL.md"), []byte("catalog"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Previously managed in marker, but user replaced it with a real directory.
	if err := writeProfileManagedMarker(localDir, []string{"skill:my-skill"}); err != nil {
		t.Fatal(err)
	}
	userDir := filepath.Join(localDir, "skills", "my-skill")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "custom.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {}},
		Skills:        []Resource{{Name: "my-skill", Profiles: []string{"core"}}},
	}
	var out bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localDir, []string{"core"}, false, false, false, &out); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(userDir, "custom.md"))
	if err != nil {
		t.Fatalf("user-authored directory was overwritten: %v", err)
	}
	if string(got) != "mine" {
		t.Errorf("content = %q, want mine", got)
	}
}

func TestReadOnlyCommandsDoNotRecoverAbandonedDirs(t *testing.T) {
	dir := setupTestAgentsDir(t)
	stageDir := filepath.Join(dir, "skills", "a.sage-stage")
	backupDir := filepath.Join(dir, "skills", "b.sage-backup")
	for _, d := range []string{stageDir, backupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := runCLI(t, "list"); err != nil {
		t.Fatalf("list: %v", err)
	}
	if _, _, err := runCLI(t, "sync", "--preview"); err != nil {
		t.Fatalf("sync --preview: %v", err)
	}
	if _, err := os.Stat(stageDir); err != nil {
		t.Errorf("read-only command removed stage dir: %v", err)
	}
	if _, err := os.Stat(backupDir); err != nil {
		t.Errorf("read-only command removed backup dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".sage.lock")); err == nil {
		t.Errorf("read-only command created .sage.lock")
	}
}

// isolateAgentsLockEnv points every per-user lock/cache directory variable at
// a temp dir so tests never write sage-lock-* files into the developer's real
// cache or runtime dirs.
func isolateAgentsLockEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR", "LOCALAPPDATA"} {
		t.Setenv(key, dir)
	}
}

func TestAcquireAgentsLockSerializesConcurrentCallers(t *testing.T) {
	isolateAgentsLockEnv(t)
	dir := t.TempDir()
	var inCrit atomic.Int32
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			unlock, err := acquireAgentsLock(dir)
			if err != nil {
				t.Errorf("acquireAgentsLock: %v", err)
				return
			}
			defer unlock()
			if inCrit.Add(1) > 1 {
				overlap.Store(true)
			}
			time.Sleep(15 * time.Millisecond)
			inCrit.Add(-1)
		})
	}
	wg.Wait()
	if overlap.Load() {
		t.Fatal("concurrent callers overlapped inside agents lock")
	}
}

func TestAddLocalTakesAgentsLock(t *testing.T) {
	isolateAgentsLockEnv(t)
	home := resolvedTempDir(t)
	setTestHome(t, home)
	agentsDir := filepath.Join(home, ".agents")

	srcDir := filepath.Join(t.TempDir(), "added-skill")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "SKILL.md"), []byte("---\nname: added-skill\ndescription: a local skill\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	unlock, err := acquireAgentsLock(agentsDir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	released := false
	defer func() {
		if !released {
			unlock()
		}
	}()

	done := make(chan struct{})
	var addErr error
	go func() {
		_, _, addErr = runCLIContext(t.Context(), "--agents-dir", agentsDir, "add", srcDir)
		close(done)
	}()

	select {
	case <-done:
		t.Fatalf("sage add completed while the agents lock was held (err=%v)", addErr)
	case <-time.After(150 * time.Millisecond):
	}

	unlock()
	released = true
	select {
	case <-done:
		if addErr != nil {
			t.Fatalf("sage add after lock release: %v", addErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sage add did not complete after lock release")
	}
	if _, err := os.Lstat(filepath.Join(agentsDir, "skills", "added-skill")); err != nil {
		t.Fatalf("sage add did not install the local skill: %v", err)
	}
}

func TestSparseCloneTerminatesOptionsBeforePatterns(t *testing.T) {
	isolatedTmpDir(t)
	gitBin, audit := sparseStepStub(t, "")
	useGitStub(t, gitBin)

	dir, err := sparseCloneContext(context.Background(), "https://example.invalid/repo.git", "", []string{"-weird"})
	if err != nil {
		t.Fatalf("sparseCloneContext: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	raw, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("reading git argv: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("recorded %d git steps, want 3:\n%s", len(lines), raw)
	}
	if !strings.Contains(lines[1], "sparse-checkout set --no-cone -- -weird") {
		t.Errorf("sparse step missing -- separator: %q", lines[1])
	}
}

type stubFileInfo struct {
	mode fs.FileMode
}

func (s stubFileInfo) Name() string       { return "x" }
func (s stubFileInfo) Size() int64        { return 0 }
func (s stubFileInfo) Mode() fs.FileMode  { return s.mode }
func (s stubFileInfo) ModTime() time.Time { return time.Time{} }
func (s stubFileInfo) IsDir() bool        { return s.mode.IsDir() }
func (s stubFileInfo) Sys() any           { return nil }

func TestIsLinkOrJunction(t *testing.T) {
	if !isLinkOrJunction(stubFileInfo{mode: os.ModeSymlink}) {
		t.Error("expected true for ModeSymlink")
	}
	if !isLinkOrJunction(stubFileInfo{mode: os.ModeIrregular}) {
		t.Error("expected true for ModeIrregular (Windows junction)")
	}
	if isLinkOrJunction(stubFileInfo{mode: os.ModeIrregular | os.ModeDir}) {
		t.Error("expected false for ModeIrregular|ModeDir (cloud-placeholder directory)")
	}
	if isLinkOrJunction(stubFileInfo{mode: os.ModeDir}) {
		t.Error("expected false for real directory")
	}
	if isLinkOrJunction(stubFileInfo{mode: 0}) {
		t.Error("expected false for regular file")
	}
}

func TestResolveManagedKeyDestinationRejectsSymlinkedAgentsDir(t *testing.T) {
	localDir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(localDir, "agents")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, _, _, err := resolveManagedKeyDestination(localDir, "agent-md:evil"); err == nil {
		t.Fatal("expected symlinked agents dir to be rejected for agent-md")
	}
}

func TestCompareRemoteResourceTreatsSymlinkAsChanged(t *testing.T) {
	agentsDir := t.TempDir()
	srcRepo := t.TempDir()
	skillSrc := filepath.Join(srcRepo, "my-skill")
	if err := os.MkdirAll(skillSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillSrc, "SKILL.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	dstDir := filepath.Join(agentsDir, "skills", "my-skill")
	if err := os.MkdirAll(filepath.Dir(dstDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(skillSrc, dstDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	status, err := compareRemoteResource(agentsDir, KindSkill, Resource{Name: "my-skill", Path: "my-skill"}, srcRepo)
	if err != nil {
		t.Fatalf("compareRemoteResource: %v", err)
	}
	if status != syncPlanChanged {
		t.Errorf("status = %q, want %q", status, syncPlanChanged)
	}
}

func TestCompareInstalledToSourceNormalizesUmask(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root mode checks not representative")
	}
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "SKILL.md")
	dstFile := filepath.Join(dstDir, "SKILL.md")
	if err := os.WriteFile(srcFile, []byte("same"), 0o664); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(srcFile, 0o664)
	if err := os.WriteFile(dstFile, []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dstFile, 0o644)

	status, err := compareInstalledToSource(srcDir, dstDir, KindSkill)
	if err != nil {
		t.Fatalf("compareInstalledToSource: %v", err)
	}
	if status != syncPlanIdentical {
		t.Errorf("status = %q, want %q (0664 source vs 0644 installed)", status, syncPlanIdentical)
	}
}

func TestExportImportRoundTripSubpathRepo(t *testing.T) {
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: alpha\n---\nbody\n",
	})
	repoURL := previewFileURL(t, repoDir)

	srcCfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills: []Resource{
			{Name: "alpha", Repo: repoURL, Path: "skills/alpha"},
		},
	}

	// Shell round-trip
	shellData := []byte(strings.Join(buildExportLines(srcCfg), "\n") + "\n")
	shellSources, err := parseImportSources(shellData)
	if err != nil {
		t.Fatalf("parseImportSources shell: %v", err)
	}
	destShell := t.TempDir()
	rootShell := &rootOptions{agentsDir: destShell, out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	if err := runImport(t.Context(), rootShell, shellSources); err != nil {
		t.Fatalf("runImport shell failed: %v (lines=%q)", err, string(shellData))
	}
	if _, err := os.Stat(filepath.Join(destShell, "skills", "alpha", "SKILL.md")); err != nil {
		t.Fatalf("shell import did not install alpha: %v", err)
	}

	// JSON round-trip
	entries := exportEntries(srcCfg)
	rawJSON, err := json.Marshal(map[string]any{"entries": entries, "count": len(entries)})
	if err != nil {
		t.Fatal(err)
	}
	jsonSources, err := parseImportSources(rawJSON)
	if err != nil {
		t.Fatalf("parseImportSources JSON: %v", err)
	}
	destJSON := t.TempDir()
	rootJSON := &rootOptions{agentsDir: destJSON, out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	if err := runImport(t.Context(), rootJSON, jsonSources); err != nil {
		t.Fatalf("runImport JSON failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destJSON, "skills", "alpha", "SKILL.md")); err != nil {
		t.Fatalf("JSON import did not install alpha: %v", err)
	}
}

func TestKindAddPreviewHonorsSpecKind(t *testing.T) {
	dir := setupTestAgentsDir(t)
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"skills/foo/SKILL.md": "---\nname: foo\n---\n",
	})
	repoURL := previewFileURL(t, repoDir)

	out, _, err := runCLI(t, "--agents-dir", dir, "agents", "add", repoURL, "--path", "skills/foo", "--preview", "--json")
	if err != nil {
		t.Fatalf("agents add --preview --json: %v", err)
	}
	var doc addPreviewJSONOutput
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Kind != KindAgent || doc.Entries[0].Name != "foo" {
		t.Errorf("got entries %+v, want kind=agent name=foo", doc.Entries)
	}
}

func TestRemovePreviewSeparatesSkipped(t *testing.T) {
	dir := t.TempDir()
	unmanaged := filepath.Join(dir, "skills", "mine")
	if err := os.MkdirAll(unmanaged, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Skills:        []Resource{{Name: "mine", LocalPath: "/nonexistent/src", Path: "."}},
	}
	plan, err := buildRemovePlan(dir, cfg, KindSkill, "mine")
	if err != nil {
		t.Fatalf("buildRemovePlan: %v", err)
	}
	if len(plan.Dests) != 0 {
		t.Errorf("Dests = %v, want empty (unmanaged path belongs in Skipped)", plan.Dests)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0] != unmanaged {
		t.Errorf("Skipped = %v, want [%s]", plan.Skipped, unmanaged)
	}
	var buf bytes.Buffer
	printRemovePreviewTo(&buf, plan)
	out := buf.String()
	if !strings.Contains(out, "would leave in place") {
		t.Errorf("output missing 'would leave in place': %q", out)
	}
	if strings.Contains(out, "would remove "+unmanaged) {
		t.Errorf("output falsely claimed it would remove unmanaged path: %q", out)
	}
}

func TestGitHardenedConfigArgs(t *testing.T) {
	isolatedTmpDir(t)
	gitBin, audit := sparseStepStub(t, "")
	useGitStub(t, gitBin)

	dir, err := cloneWithGitCLI(context.Background(), "https://example.invalid/repo.git", "")
	if err != nil {
		t.Fatalf("cloneWithGitCLI: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	raw, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("reading git argv: %v", err)
	}
	wantPrefix := strings.Join(gitHardenedConfigArgs, " ") + " "
	if !strings.HasPrefix(string(raw), wantPrefix) {
		t.Errorf("cloneWithGitCLI argv = %q, want prefix %q", string(raw), wantPrefix)
	}
}

func TestSparseCloneChecksOutLeadingDashPath(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"--stdin/SKILL.md": "---\nname: stdin-skill\n---\nbody\n",
		"other/SKILL.md":   "---\nname: other\n---\n",
	})
	repoURL := previewFileURL(t, repoDir)
	cloned, err := sparseCloneContext(t.Context(), repoURL, "", []string{"--stdin"})
	if err != nil {
		t.Fatalf("sparseCloneContext(--stdin): %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cloned) })
	got, err := os.ReadFile(filepath.Join(cloned, "--stdin", "SKILL.md"))
	if err != nil {
		t.Fatalf("--stdin/SKILL.md was not checked out: %v", err)
	}
	if !strings.Contains(string(got), "stdin-skill") {
		t.Errorf("unexpected content: %q", string(got))
	}
}

func TestProfileUseAndClearPreserveOutsideAgentsSymlink(t *testing.T) {
	globalDir := t.TempDir()
	localDir := t.TempDir()
	outside := t.TempDir()
	realTarget := filepath.Join(outside, "target.md")
	if err := os.WriteFile(realTarget, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outside, "evil.md")
	if err := os.Symlink(realTarget, victim); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(localDir, "agents")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := writeProfileManagedMarker(localDir, []string{"agent-md:evil"}); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {}},
	}
	var out bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localDir, []string{"core"}, false, false, false, &out); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	if _, err := os.Lstat(victim); err != nil {
		t.Fatalf("profile use removed outside symlink via symlinked agents dir: %v", err)
	}
	if err := writeProfileManagedMarker(localDir, []string{"agent-md:evil"}); err != nil {
		t.Fatal(err)
	}
	if err := executeLocalProfileClearQuiet(localDir, false, false, false, &out); err != nil {
		t.Fatalf("executeLocalProfileClearQuiet: %v", err)
	}
	if _, err := os.Lstat(victim); err != nil {
		t.Fatalf("profile clear removed outside symlink via symlinked agents dir: %v", err)
	}
}

func TestGitCLIHooksDisabledAndEnvStripped(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"skills/a/SKILL.md": "---\nname: a\n---\n",
	})
	repoURL := previewFileURL(t, repoDir)

	// Set global core.hooksPath to a hook that writes a marker file.
	hookDir := t.TempDir()
	marker := filepath.Join(hookDir, "ran")
	hookScript := "#!/bin/sh\necho ran > " + marker + "\n"
	for _, hookName := range []string{"post-checkout", "reference-transaction", "prepare-commit-msg"} {
		hp := filepath.Join(hookDir, hookName)
		if err := os.WriteFile(hp, []byte(hookScript), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeHome, ".gitconfig"), []byte("[core]\n\thooksPath = "+filepath.ToSlash(hookDir)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	// Set GIT_DIR pointing to an unrelated repo and verify its config is untouched.
	otherRepo := t.TempDir()
	initPreviewRepo(t, otherRepo, map[string]string{"README.md": "other\n"})
	otherCfgPath := filepath.Join(otherRepo, ".git", "config")
	beforeCfg, err := os.ReadFile(otherCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(otherRepo, ".git"))
	t.Setenv("GIT_WORK_TREE", otherRepo)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(otherRepo, ".git", "index"))
	t.Setenv("GIT_COMMON_DIR", filepath.Join(otherRepo, ".git"))

	// Path 1: cloneWithGitCLI
	d1, err := cloneWithGitCLI(t.Context(), repoURL, "")
	if err != nil {
		t.Fatalf("cloneWithGitCLI: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d1) })

	// Path 2: sparseCloneContext
	d2, err := sparseCloneContext(t.Context(), repoURL, "", []string{"skills/a"})
	if err != nil {
		t.Fatalf("sparseCloneContext: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d2) })

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("global core.hooksPath hook executed during git CLI clone")
	}
	afterCfg, err := os.ReadFile(otherCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeCfg) != string(afterCfg) {
		t.Fatalf("caller GIT_DIR repo config changed:\nbefore:\n%s\nafter:\n%s", beforeCfg, afterCfg)
	}

	// Verify GIT_LFS_SKIP_SMUDGE=1 and stripped GIT_* vars in gitCLIEnv().
	env := strings.Join(gitCLIEnv(), "\n")
	for _, stripped := range []string{"\nGIT_DIR=", "\nGIT_WORK_TREE=", "\nGIT_INDEX_FILE=", "\nGIT_COMMON_DIR="} {
		if strings.Contains("\n"+env, stripped) {
			t.Errorf("gitCLIEnv kept %s", strings.TrimSpace(stripped))
		}
	}
	if !strings.Contains("\n"+env+"\n", "\nGIT_LFS_SKIP_SMUDGE=1\n") {
		t.Errorf("gitCLIEnv missing GIT_LFS_SKIP_SMUDGE=1")
	}
}

func TestSyncOMPModelsYMLSkipsComments(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "models.yml")
	dst := filepath.Join(root, "out-models.yml")
	t.Setenv("FAKE", "expanded_val")
	t.Setenv("SECRET_KEY", "supersecret")
	content := "# ${FAKE}\n# example: apiKey: $SECRET_KEY\na: ${FAKE}\napiKey: $SECRET_KEY\n"
	if err := os.WriteFile(src, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncOMPModelsYML(root, src, dst); err != nil {
		t.Fatalf("syncOMPModelsYML: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	if !strings.Contains(out, "# ${FAKE}\n") {
		t.Errorf("comment # ${FAKE} was expanded: %q", out)
	}
	if !strings.Contains(out, "# example: apiKey: $SECRET_KEY\n") {
		t.Errorf("comment line was expanded: %q", out)
	}
	if !strings.Contains(out, "a: expanded_val\n") {
		t.Errorf("a: ${FAKE} was not expanded: %q", out)
	}
	if !strings.Contains(out, "apiKey: supersecret\n") {
		t.Errorf("value line was not expanded: %q", out)
	}
}

func TestEnsureOMPSkillsLinkBrokenDestLinkPreservesSource(t *testing.T) {
	requireLinkTraversal(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "target-skills")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	brokenDst := filepath.Join(target, "my-skill")
	if err := os.Symlink(filepath.Join(dir, "does-not-exist"), brokenDst); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ompSkills := filepath.Join(dir, "omp-skills")
	srcSkill := filepath.Join(ompSkills, "my-skill")
	if err := os.MkdirAll(srcSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcSkill, "SKILL.md"), []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureOMPSkillsLink(target, ompSkills); err != nil {
		t.Fatalf("ensureOMPSkillsLink: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(target, "my-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("source skill was lost behind broken dest symlink: %v", err)
	}
	if string(got) != "keep-me" {
		t.Errorf("content = %q, want keep-me", got)
	}
}

func TestEnsureOMPSkillsLinkRefusesCollision(t *testing.T) {
	t.Run("real directory collision", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "target-skills")
		ompSkills := filepath.Join(dir, "omp-skills")

		targetMy := filepath.Join(target, "my-skill")
		ompMy := filepath.Join(ompSkills, "my-skill")
		ompOther := filepath.Join(ompSkills, "other-skill")
		for _, d := range []string{targetMy, ompMy, ompOther} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(targetMy, "SKILL.md"), []byte("target-version"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ompMy, "SKILL.md"), []byte("local-edit"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ompOther, "SKILL.md"), []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := ensureOMPSkillsLink(target, ompSkills)
		if err == nil {
			t.Fatal("expected collision error, got nil")
		}
		if !strings.Contains(err.Error(), "my-skill") || !strings.Contains(err.Error(), target) {
			t.Errorf("error %q should name colliding entry my-skill and target %q", err.Error(), target)
		}
		fi, lerr := os.Lstat(ompSkills)
		if lerr != nil || isLinkOrJunction(fi) || !fi.IsDir() {
			t.Fatalf("ompSkills should remain a real directory (fi=%v, err=%v)", fi, lerr)
		}
		if got, rerr := os.ReadFile(filepath.Join(ompMy, "SKILL.md")); rerr != nil || string(got) != "local-edit" {
			t.Fatalf("ompSkills/my-skill lost or altered: got=%q err=%v", got, rerr)
		}
		if got, rerr := os.ReadFile(filepath.Join(ompOther, "SKILL.md")); rerr != nil || string(got) != "other" {
			t.Fatalf("ompSkills/other-skill should stay untouched on collision: got=%q err=%v", got, rerr)
		}
		if got, rerr := os.ReadFile(filepath.Join(targetMy, "SKILL.md")); rerr != nil || string(got) != "target-version" {
			t.Fatalf("target/my-skill altered: got=%q err=%v", got, rerr)
		}
		if _, serr := os.Lstat(filepath.Join(target, "other-skill")); !os.IsNotExist(serr) {
			t.Fatalf("non-colliding other-skill was migrated despite collision (err=%v)", serr)
		}
	})

	t.Run("valid link collision", func(t *testing.T) {
		requireLinkTraversal(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "target-skills")
		realTarget := filepath.Join(dir, "real-my-skill")
		ompSkills := filepath.Join(dir, "omp-skills")
		ompMy := filepath.Join(ompSkills, "my-skill")
		for _, d := range []string{target, realTarget, ompMy} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(realTarget, "SKILL.md"), []byte("linked-target"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realTarget, filepath.Join(target, "my-skill")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if err := os.WriteFile(filepath.Join(ompMy, "SKILL.md"), []byte("local-edit"), 0o644); err != nil {
			t.Fatal(err)
		}

		err := ensureOMPSkillsLink(target, ompSkills)
		if err == nil {
			t.Fatal("expected collision error for valid link, got nil")
		}
		if !strings.Contains(err.Error(), "my-skill") || !strings.Contains(err.Error(), target) {
			t.Errorf("error %q should name colliding entry my-skill and target %q", err.Error(), target)
		}
		if got, rerr := os.ReadFile(filepath.Join(ompMy, "SKILL.md")); rerr != nil || string(got) != "local-edit" {
			t.Fatalf("ompSkills/my-skill lost or altered: got=%q err=%v", got, rerr)
		}
		fi, lerr := os.Lstat(ompSkills)
		if lerr != nil || isLinkOrJunction(fi) || !fi.IsDir() {
			t.Fatalf("ompSkills should remain a real directory (fi=%v, err=%v)", fi, lerr)
		}
	})
}

func TestGitCLIEnvStripsCaseInsensitive(t *testing.T) {
	t.Setenv("git_dir", "/tmp/bad")
	t.Setenv("Git_Work_Tree", "/tmp/bad-wt")
	t.Setenv("git_index_file", "/tmp/bad-idx")
	t.Setenv("GIT_common_dir", "/tmp/bad-cd")

	for _, kv := range gitCLIEnv() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR":
			t.Errorf("gitCLIEnv leaked %q", kv)
		}
	}
}

func TestParseImportShellLineValidation(t *testing.T) {
	for _, line := range []string{
		"sage add --path",
		"sage add https://example.invalid/repo --path",
		"sage add https://example.invalid/repo --ref",
		"sage add --unknown-flag",
		"sage add -x https://example.invalid/repo",
	} {
		if _, err := parseImportSources([]byte(line + "\n")); err == nil {
			t.Errorf("expected error for malformed bootstrap line %q, got nil", line)
		}
	}
}

func TestProfileGlobalReloadsUnderLock(t *testing.T) {
	isolateAgentsLockEnv(t)
	home := resolvedTempDir(t)
	setTestHome(t, home)
	globalDir := filepath.Join(home, ".agents")
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {}},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}
	// Verify both --global use and clear succeed cleanly via CLI (and reload path).
	if _, _, err := runCLI(t, "--agents-dir", globalDir, "profile", "use", "core", "--global"); err != nil {
		t.Fatalf("profile use --global: %v", err)
	}
	if _, _, err := runCLI(t, "--agents-dir", globalDir, "profile", "clear", "--global"); err != nil {
		t.Fatalf("profile clear --global: %v", err)
	}
}

func TestKindAddPreviewValidatesRepoAndPath(t *testing.T) {
	dir := setupTestAgentsDir(t)
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"no-marker/README.md": "not a skill\n",
	})
	repoURL := previewFileURL(t, repoDir)

	if _, _, err := runCLI(t, "--agents-dir", dir, "agents", "add", "file:///nonexistent-sage-preview-repo", "--path", "a", "--preview", "--json"); err == nil {
		t.Error("expected error for bad repo URL in preview, got nil")
	}
	if _, _, err := runCLI(t, "--agents-dir", dir, "agents", "add", repoURL, "--path", "missing/path", "--preview", "--json"); err == nil {
		t.Error("expected error for missing path in preview, got nil")
	}
	// Preview and real apply must agree on a markerless directory passed via --path.
	out, _, err := runCLI(t, "--agents-dir", dir, "skills", "add", repoURL, "--path", "no-marker", "--preview", "--json")
	if err != nil {
		t.Fatalf("skills add --path no-marker --preview --json: %v", err)
	}
	var doc addPreviewJSONOutput
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Kind != KindSkill || doc.Entries[0].Name != "no-marker" {
		t.Errorf("preview entries = %+v, want kind=skill name=no-marker", doc.Entries)
	}
	if _, _, err := runCLI(t, "--agents-dir", dir, "skills", "add", repoURL, "--path", "no-marker"); err != nil {
		t.Fatalf("real skills add --path no-marker failed while preview succeeded: %v", err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if _, ok := findConfigResource(cfg, KindSkill, "no-marker"); !ok {
		t.Errorf("real skills add did not record no-marker as a skill")
	}
}

func TestImportStructuredJSONSkipsLocalRepoPath(t *testing.T) {
	dir := setupTestAgentsDir(t)
	localRepo := t.TempDir()
	data := []byte(`{"entries":[{"repo":"` + filepath.ToSlash(localRepo) + `"}],"count":1}`)
	sources, err := parseImportSources(data)
	if err != nil {
		t.Fatalf("parseImportSources: %v", err)
	}
	var out bytes.Buffer
	root := &rootOptions{agentsDir: dir, out: &out, err: &bytes.Buffer{}}
	if err := runImportPreview(t.Context(), root, sources, true); err != nil {
		t.Fatalf("runImportPreview: %v", err)
	}
	var doc struct {
		Entries []importPreviewEntry `json:"entries"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Status != "skipped_local" {
		t.Fatalf("got entries %+v, want status=skipped_local", doc.Entries)
	}
	if err := runImport(t.Context(), root, sources); err != nil {
		t.Fatalf("runImport should skip local repo field cleanly, got: %v", err)
	}
}

func TestSyncLocalProfileReloadsUnderLock(t *testing.T) {
	isolateAgentsLockEnv(t)
	home := resolvedTempDir(t)
	setTestHome(t, home)
	globalDir := filepath.Join(home, ".agents")
	globalCfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles:      map[string]ProfileSpec{"core": {}},
	}
	if err := globalCfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}

	localDir := filepath.Join(t.TempDir(), ".agents")
	localCfg := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
	}
	if err := localCfg.Save(localDir); err != nil {
		t.Fatal(err)
	}

	// Prepare a local skill that another writer adds to sage.yaml while we hold the lock.
	skillSrc := filepath.Join(t.TempDir(), "added-skill")
	if err := os.MkdirAll(skillSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillSrc, "SKILL.md"), []byte("---\nname: added-skill\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	unlock, err := acquireAgentsLock(localDir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		root := &rootOptions{agentsDir: localDir, local: true, out: &bytes.Buffer{}, err: &bytes.Buffer{}}
		errCh <- runSync(t.Context(), root, nil, false, false)
	}()
	// Give runSync time to load the empty config and block on the advisory lock.
	time.Sleep(100 * time.Millisecond)

	updated := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
		Skills:         []Resource{{Name: "added-skill", LocalPath: skillSrc, Path: "."}},
	}
	if err := updated.Save(localDir); err != nil {
		unlock()
		t.Fatal(err)
	}
	unlock()

	if err := <-errCh; err != nil {
		t.Fatalf("runSync: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(localDir, "skills", "added-skill")); err != nil {
		t.Fatalf("expected runSync to reload cfg under lock and install added-skill: %v", err)
	}
}

func TestAcquireAgentsLockDoesNotCreateAgentsDir(t *testing.T) {
	isolateAgentsLockEnv(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "not-yet-created")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(parent); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	unlock, err := acquireAgentsLock(dir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	if _, statErr := os.Lstat(dir); !os.IsNotExist(statErr) {
		unlock()
		t.Fatalf("acquireAgentsLock created agentsDir %s (err=%v)", dir, statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(dir, ".sage.lock")); !os.IsNotExist(statErr) {
		unlock()
		t.Fatalf("acquireAgentsLock created .sage.lock inside %s (err=%v)", dir, statErr)
	}
	unlock()

	// Equivalent spellings (absolute, trailing slash, relative) must serialize on the same lock.
	spellings := []string{
		dir,
		dir + string(filepath.Separator),
		"not-yet-created",
		filepath.Join(".", "not-yet-created") + string(filepath.Separator),
	}
	var inCrit atomic.Int32
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for _, s := range spellings {
		wg.Go(func() {
			u, lerr := acquireAgentsLock(s)
			if lerr != nil {
				t.Errorf("acquireAgentsLock(%q): %v", s, lerr)
				return
			}
			defer u()
			if inCrit.Add(1) > 1 {
				overlap.Store(true)
			}
			time.Sleep(15 * time.Millisecond)
			inCrit.Add(-1)
		})
	}
	wg.Wait()
	if overlap.Load() {
		t.Fatal("equivalent spellings of agentsDir did not serialize on the same lock")
	}
	if _, statErr := os.Lstat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("concurrent locking created agentsDir %s (err=%v)", dir, statErr)
	}
}

func TestRefusedCollidingLocalAddCreatesNoAgentsDir(t *testing.T) {
	isolateAgentsLockEnv(t)
	home := t.TempDir()
	setTestHome(t, home)
	srcDir := t.TempDir()
	skillDir := filepath.Join(srcDir, "skills", "dup")
	memDir := filepath.Join(srcDir, "memories")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: dup\ndescription: colliding\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memDir, "dup.md"), []byte("a memory named dup\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, "add", srcDir); err == nil {
		t.Fatal("expected colliding batch add to fail, got nil")
	}
	agentsDir := filepath.Join(home, ".agents")
	if _, err := os.Lstat(agentsDir); !os.IsNotExist(err) {
		t.Fatalf("refused add created %s (err=%v)", agentsDir, err)
	}
	if _, err := os.Lstat(filepath.Join(agentsDir, ".sage.lock")); !os.IsNotExist(err) {
		t.Fatalf("refused add created .sage.lock in %s (err=%v)", agentsDir, err)
	}
}

func TestAgentsLockKeyResolvesSymlinkedAncestor(t *testing.T) {
	isolateAgentsLockEnv(t)
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	linkDir := filepath.Join(base, "link")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	viaLink := filepath.Join(linkDir, "not-yet-existing", "leaf")
	viaReal := filepath.Join(realDir, "not-yet-existing", "leaf")

	keyLinkBefore := agentsLockKey(viaLink)
	keyRealBefore := agentsLockKey(viaReal)
	if keyLinkBefore != keyRealBefore {
		t.Fatalf("pre-creation keys differ: link=%s real=%s", keyLinkBefore, keyRealBefore)
	}

	var inCrit atomic.Int32
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for _, p := range []string{viaLink, viaReal} {
		wg.Go(func() {
			u, err := acquireAgentsLock(p)
			if err != nil {
				t.Errorf("acquireAgentsLock(%q): %v", p, err)
				return
			}
			defer u()
			if inCrit.Add(1) > 1 {
				overlap.Store(true)
			}
			time.Sleep(15 * time.Millisecond)
			inCrit.Add(-1)
		})
	}
	wg.Wait()
	if overlap.Load() {
		t.Fatal("locks via symlinked ancestor and real path did not serialize")
	}

	if err := os.MkdirAll(viaReal, 0o755); err != nil {
		t.Fatal(err)
	}
	keyLinkAfter := agentsLockKey(viaLink)
	keyRealAfter := agentsLockKey(viaReal)
	if keyLinkAfter != keyRealAfter || keyLinkAfter != keyLinkBefore {
		t.Fatalf("post-creation keys drifted: before=%s link=%s real=%s", keyLinkBefore, keyLinkAfter, keyRealAfter)
	}
}

func TestAcquireAgentsLockRefusesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix /tmp lock path symlink test")
	}
	isolateAgentsLockEnv(t)
	agentsDir := filepath.Join(t.TempDir(), "agents")
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockPath := agentsLockPath(agentsDir)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(lockPath)
	if err := os.Symlink(victim, lockPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(lockPath) })

	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock followed symlink %s", lockPath)
	}
	got, err := os.ReadFile(victim)
	if err != nil {
		t.Fatalf("reading victim: %v", err)
	}
	if string(got) != "untouched" {
		t.Errorf("victim content = %q, want untouched", got)
	}
}

func TestRecoverAbandonedInRootsSkipsSymlinkedKindDir(t *testing.T) {
	agentsDir := t.TempDir()
	outside := t.TempDir()
	stage := filepath.Join(outside, "victim.sage-stage")
	backup := filepath.Join(outside, "victim.sage-backup")
	for _, d := range []string{stage, backup} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "keep.txt"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(agentsDir, "skills")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := recoverAbandonedInRoots(agentsDir); err != nil {
		t.Fatalf("recoverAbandonedInRoots: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stage, "keep.txt")); err != nil {
		t.Fatalf("recovery deleted outside stage dir through symlinked skills dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(backup, "keep.txt")); err != nil {
		t.Fatalf("recovery moved/deleted outside backup dir through symlinked skills dir: %v", err)
	}
}

func TestProfileClearSkipsMissingSourceWithoutDanglingLink(t *testing.T) {
	home := resolvedTempDir(t)
	setTestHome(t, home)
	globalDir := filepath.Join(home, ".agents")
	cfg := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
		Profiles:       map[string]ProfileSpec{"core": {}},
		Skills: []Resource{
			{Name: "ghost", LocalPath: filepath.Join(t.TempDir(), "deleted-src"), Path: ".", Profiles: []string{"core"}},
		},
	}
	if err := cfg.Save(globalDir); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := executeGlobalProfileClearQuiet(globalDir, cfg, false, true, false, &out); err != nil {
		t.Fatalf("executeGlobalProfileClearQuiet: %v", err)
	}
	var report ProfileUseReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid report JSON: %v\n%s", err, out.String())
	}
	if report.Linked != 0 {
		t.Errorf("report.Linked = %d, want 0", report.Linked)
	}
	if report.Skipped != 1 {
		t.Errorf("report.Skipped = %d, want 1", report.Skipped)
	}
	if len(report.Changes) != 1 || report.Changes[0].Action != "skip" || report.Changes[0].Name != "ghost" {
		t.Errorf("report.Changes = %+v, want single skip for ghost", report.Changes)
	}
	dst := filepath.Join(globalDir, "skills", "ghost")
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected %s to remain absent (no dangling link), got err=%v", dst, err)
	}
}

func TestParseImportShellLineExtraPositionalArg(t *testing.T) {
	if _, err := parseImportSources([]byte("sage add https://a/repo https://b/repo2\n")); err == nil {
		t.Fatal("expected usage error for two positional args, got nil")
	}
	// Single source with --path/--ref in either order must continue to parse.
	for _, line := range []string{
		"sage add https://a/repo --path p --ref r",
		"sage add --ref r --path p https://a/repo",
		"sage add --path=p https://a/repo --ref=r",
	} {
		srcs, err := parseImportSources([]byte(line + "\n"))
		if err != nil {
			t.Errorf("parseImportSources(%q): unexpected error: %v", line, err)
			continue
		}
		if len(srcs) != 1 || srcs[0].repo != "https://a/repo" || srcs[0].path != "p" || srcs[0].ref != "r" {
			t.Errorf("parseImportSources(%q) = %+v, want repo=https://a/repo path=p ref=r", line, srcs)
		}
	}
}
