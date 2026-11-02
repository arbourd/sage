package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// initPreviewRepo creates a committed git repository at dir holding the given
// slash-separated files, mirroring the go-git fixture pattern in clone_test.go.
func initPreviewRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := wt.Add(rel); err != nil {
			t.Fatalf("Add(%s): %v", rel, err)
		}
	}
	if _, err := wt.Commit("fixture", &git.CommitOptions{Author: &object.Signature{
		Name: "tester", Email: "tester@example.com", When: time.Now(),
	}}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

// previewFileURL renders dir as a file:// URL accepted by cloneRepo on every
// platform (Windows drive letters and POSIX paths alike).
func previewFileURL(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	// Three slashes: "file://" + the absolute path. TrimPrefix removes the
	// POSIX root slash (Windows ToSlash paths carry no leading slash).
	return "file:///" + strings.TrimPrefix(filepath.ToSlash(abs), "/")
}

// withAddFlags sets the add flag globals for a test and restores them after.
func withAddFlags(t *testing.T, preview bool, name, path, ref string) {
	t.Helper()
	prevPreview, prevName, prevPath, prevRef := addPreview, addName, addPath, addRef
	prevJSON := addPreviewJSON
	addPreview, addName, addPath, addRef = preview, name, path, ref
	addPreviewJSON = false
	t.Cleanup(func() {
		addPreview, addName, addPath, addRef = prevPreview, prevName, prevPath, prevRef
		addPreviewJSON = prevJSON
	})
}

// assertDirEmpty fails if dir holds any entry.
func assertDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("preview mutated %s; entries: %v", dir, names)
	}
}

const previewTrailer = "Preview only"

// TestAddPreviewRemotePlanNoMutation clones a fixture repo and asserts the
// preview plan text while proving nothing on disk changed.
func TestAddPreviewRemotePlanNoMutation(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")

	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha\n---\n",
		"agents/beta/agent.md":  "agent body\n",
	})
	repoURL := previewFileURL(t, repoDir)

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{repoURL})
	})
	if runErr != nil {
		t.Fatalf("addCmd preview returned error: %v", runErr)
	}

	for _, want := range []string{
		"Cloning " + repoURL,
		`skill "alpha"`,
		`agent "beta"`,
		filepath.Join(agentsDir, "skills", "alpha"),
		filepath.Join(agentsDir, "agents", "beta"),
		"copy from " + repoURL,
		"path: skills/alpha",
		"ref: default",
		"2 resource(s) would be installed. " + previewTrailer,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q\n---\n%s", want, out)
		}
	}

	// No manifest written and no destination directories created.
	if _, err := os.Stat(filepath.Join(agentsDir, "sage.yaml")); !os.IsNotExist(err) {
		t.Errorf("preview wrote sage.yaml (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "skills", "alpha")); !os.IsNotExist(err) {
		t.Errorf("preview created skill destination (err=%v)", err)
	}
	assertDirEmpty(t, agentsDir)
}

// TestAddPreviewSinglePathRemote asserts the --path plan branch of a remote add.
func TestAddPreviewSinglePathRemote(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "skills/alpha", "")

	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\n"})
	repoURL := previewFileURL(t, repoDir)

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{repoURL})
	})
	if runErr != nil {
		t.Fatalf("addCmd preview returned error: %v", runErr)
	}
	for _, want := range []string{
		`skill "alpha"`,
		filepath.Join(agentsDir, "skills", "alpha"),
		"path: skills/alpha",
		"1 resource(s) would be installed. " + previewTrailer,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q\n---\n%s", want, out)
		}
	}
	assertDirEmpty(t, agentsDir)
}

// TestAddPreviewLocalPlanNoMutation asserts a local directory previews a
// symlink plan and creates no symlink or manifest entry.
func TestAddPreviewLocalPlanNoMutation(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")

	srcDir := t.TempDir()
	mkFile(t, srcDir, "skills/gamma/SKILL.md", "---\nname: gamma\n---\n")

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{srcDir})
	})
	if runErr != nil {
		t.Fatalf("addCmd preview returned error: %v", runErr)
	}

	src := filepath.Join(srcDir, "skills", "gamma")
	for _, want := range []string{
		`skill "gamma"`,
		filepath.Join(agentsDir, "skills", "gamma"),
		"symlink → " + src,
		"1 resource(s) would be installed. " + previewTrailer,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q\n---\n%s", want, out)
		}
	}

	if fi, err := os.Lstat(filepath.Join(agentsDir, "skills", "gamma")); !os.IsNotExist(err) {
		t.Errorf("preview created a symlink (fi=%v err=%v)", fi, err)
	}
	assertDirEmpty(t, agentsDir)
}

// TestAddPreviewNameOverride asserts a valid --name is shown in the plan and an
// invalid one errors exactly as it does on install, with no mutation.
func TestAddPreviewNameOverride(t *testing.T) {
	t.Run("valid name shown", func(t *testing.T) {
		agentsDir := setupTestAgentsDir(t)
		withAddFlags(t, true, "renamed", "", "")

		srcDir := t.TempDir()
		mkFile(t, srcDir, "skills/gamma/SKILL.md", "---\nname: gamma\n---\n")

		var runErr error
		out := captureStdout(t, func() {
			runErr = addCmd.RunE(addCmd, []string{srcDir})
		})
		if runErr != nil {
			t.Fatalf("addCmd preview returned error: %v", runErr)
		}
		if !strings.Contains(out, `skill "renamed"`) {
			t.Errorf("preview output missing overridden name\n---\n%s", out)
		}
		if !strings.Contains(out, filepath.Join(agentsDir, "skills", "renamed")) {
			t.Errorf("preview output missing overridden destination\n---\n%s", out)
		}
		assertDirEmpty(t, agentsDir)
	})

	t.Run("invalid name rejected", func(t *testing.T) {
		agentsDir := setupTestAgentsDir(t)
		withAddFlags(t, true, "bad:name", "", "")

		srcDir := t.TempDir()
		mkFile(t, srcDir, "skills/gamma/SKILL.md", "---\nname: gamma\n---\n")

		var runErr error
		_ = captureStdout(t, func() {
			runErr = addCmd.RunE(addCmd, []string{srcDir})
		})
		if runErr == nil {
			t.Fatal("expected invalid --name to be rejected in preview")
		}
		assertDirEmpty(t, agentsDir)
	})
}

// TestAddPreviewAlreadyTrackedSucceeds asserts previewing an already-tracked
// resource succeeds (exit 0) and reports it rather than failing.
func TestAddPreviewAlreadyTrackedSucceeds(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")

	manifest := "schema_version: 1\nskills:\n  - name: alpha\n    repo: https://example.com/repo\n    path: skills/alpha\n"
	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\n"})
	repoURL := previewFileURL(t, repoDir)

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{repoURL})
	})
	if runErr != nil {
		t.Fatalf("preview of already-tracked resource failed: %v", runErr)
	}
	if !strings.Contains(out, `skill "alpha"`) || !strings.Contains(out, "(already tracked)") {
		t.Errorf("preview output missing already-tracked annotation\n---\n%s", out)
	}

	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != manifest {
		t.Errorf("preview mutated manifest:\ngot:\n%s\nwant:\n%s", after, manifest)
	}
}

// TestAddPreviewLocalCollisionSucceeds asserts a local-directory preview whose
// scanned resource collides with a tracked resource from a different source
// still prints the plan (annotated) and exits 0 instead of failing collision
// validation.
func TestAddPreviewLocalCollisionSucceeds(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")

	manifest := "schema_version: 1\nskills:\n  - name: alpha\n    repo: https://example.com/repo\n    path: skills/alpha\n"
	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	srcDir := t.TempDir()
	mkFile(t, srcDir, "skills/alpha/SKILL.md", "---\nname: alpha\n---\n")

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{srcDir})
	})
	if runErr != nil {
		t.Fatalf("local preview with colliding tracked resource failed: %v", runErr)
	}
	for _, want := range []string{
		`skill "alpha"`,
		"(already tracked)",
		"1 resource(s) would be installed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preview output missing %q\n---\n%s", want, out)
		}
	}

	if _, err := os.Lstat(filepath.Join(agentsDir, "skills", "alpha")); !os.IsNotExist(err) {
		t.Errorf("preview created a symlink (err=%v)", err)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != manifest {
		t.Errorf("preview mutated manifest:\ngot:\n%s\nwant:\n%s", after, manifest)
	}
}

// withLatestTag sets the addLatestTag global for a test and restores it after.
func withLatestTag(t *testing.T, v bool) {
	t.Helper()
	prev := addLatestTag
	addLatestTag = v
	t.Cleanup(func() { addLatestTag = prev })
}

// fixtureCommit is one commit in a scripted repository fixture.
type fixtureCommit struct {
	content string
	tag     string
	when    time.Time
}

// initCommitRepo builds a repository whose skills/alpha/SKILL.md changes at
// every commit, so the ref an add selected is visible in the installed bytes.
func initCommitRepo(t *testing.T, commits []fixtureCommit) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	const rel = "skills/alpha/SKILL.md"
	for i, c := range commits {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(full, []byte(c.content), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := wt.Add(rel); err != nil {
			t.Fatalf("Add: %v", err)
		}
		h, err := wt.Commit(fmt.Sprintf("commit %d", i), &git.CommitOptions{Author: &object.Signature{
			Name: "tester", Email: "tester@example.com", When: c.when,
		}})
		if err != nil {
			t.Fatalf("Commit: %v", err)
		}
		if c.tag != "" {
			if _, err := repo.CreateTag(c.tag, h, nil); err != nil {
				t.Fatalf("CreateTag(%s): %v", c.tag, err)
			}
		}
	}
	return dir
}

// readInstalledSkill returns the installed skills/alpha/SKILL.md bytes.
func readInstalledSkill(t *testing.T, agentsDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(agentsDir, "skills", "alpha", "SKILL.md"))
	if err != nil {
		t.Fatalf("reading installed skill: %v", err)
	}
	return string(data)
}

// readTrackedRef returns the Ref recorded for skill "alpha".
func readTrackedRef(t *testing.T, agentsDir string) string {
	t.Helper()
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	for _, s := range cfg.Skills {
		if s.Name == "alpha" {
			return s.Ref
		}
	}
	t.Fatal("skill alpha not tracked in manifest")
	return ""
}

// TestAddLatestTagConflictsWithExplicitRef asserts --latest-tag is refused with
// --ref or an "@ref" selector before any clone or filesystem change.
func TestAddLatestTagConflictsWithExplicitRef(t *testing.T) {
	cases := []struct {
		name string
		arg  string
		ref  string
	}{
		{name: "@ref selector", arg: "owner/repo/skill@v1", ref: ""},
		{name: "--ref flag", arg: "owner/repo/skill", ref: "v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			agentsDir := setupTestAgentsDir(t)
			withAddFlags(t, false, "", "", tc.ref)
			withLatestTag(t, true)

			var runErr error
			_ = captureStdout(t, func() {
				runErr = addCmd.RunE(addCmd, []string{tc.arg})
			})
			if runErr == nil || !strings.Contains(runErr.Error(), "cannot combine --latest-tag with an explicit ref") {
				t.Fatalf("expected conflict error, got: %v", runErr)
			}
			assertDirEmpty(t, agentsDir)
		})
	}
}

// TestAddRefSugarInstallsTag asserts add <url>@<tag> records the tag and installs
// the tagged bytes rather than the default branch.
func TestAddRefSugarInstallsTag(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, false, "", "", "")

	dir := initCommitRepo(t, []fixtureCommit{
		{content: "---\nname: alpha\n---\ntagged\n", tag: "v1.2.0", when: time.Now().Add(-time.Hour)},
		{content: "---\nname: alpha\n---\nhead\n", when: time.Now()},
	})
	url := previewFileURL(t, dir) + "@v1.2.0"

	var runErr error
	_ = captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{url})
	})
	if runErr != nil {
		t.Fatalf("add @ref returned error: %v", runErr)
	}
	if got := readTrackedRef(t, agentsDir); got != "v1.2.0" {
		t.Errorf("tracked ref = %q, want v1.2.0", got)
	}
	if got := readInstalledSkill(t, agentsDir); !strings.Contains(got, "tagged") {
		t.Errorf("installed content = %q, want tagged bytes", got)
	}
}

// TestAddBareArgRecordsNoRef asserts a bare arg (no @, no --ref) still tracks
// mutable HEAD and records an empty Ref.
func TestAddBareArgRecordsNoRef(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, false, "", "", "")

	dir := initCommitRepo(t, []fixtureCommit{
		{content: "---\nname: alpha\n---\ntagged\n", tag: "v1.2.0", when: time.Now().Add(-time.Hour)},
		{content: "---\nname: alpha\n---\nhead\n", when: time.Now()},
	})

	var runErr error
	_ = captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{previewFileURL(t, dir)})
	})
	if runErr != nil {
		t.Fatalf("bare add returned error: %v", runErr)
	}
	if got := readTrackedRef(t, agentsDir); got != "" {
		t.Errorf("tracked ref = %q, want empty", got)
	}
	if got := readInstalledSkill(t, agentsDir); !strings.Contains(got, "head") {
		t.Errorf("installed content = %q, want head bytes", got)
	}
}

// TestAddLatestTagInstallsNewestSemver asserts --latest-tag pins the numerically
// newest semver tag and installs its bytes.
func TestAddLatestTagInstallsNewestSemver(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, false, "", "", "")
	withLatestTag(t, true)

	dir := initCommitRepo(t, []fixtureCommit{
		{content: "---\nname: alpha\n---\none\n", tag: "v1.0.0", when: time.Now().Add(-3 * time.Hour)},
		{content: "---\nname: alpha\n---\ntwo\n", tag: "v2.0.0", when: time.Now().Add(-2 * time.Hour)},
		{content: "---\nname: alpha\n---\nten\n", tag: "v10.0.0", when: time.Now().Add(-time.Hour)},
	})

	var runErr error
	_ = captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{previewFileURL(t, dir)})
	})
	if runErr != nil {
		t.Fatalf("add --latest-tag returned error: %v", runErr)
	}
	if got := readTrackedRef(t, agentsDir); got != "v10.0.0" {
		t.Errorf("tracked ref = %q, want v10.0.0", got)
	}
	if got := readInstalledSkill(t, agentsDir); !strings.Contains(got, "ten") {
		t.Errorf("installed content = %q, want ten bytes", got)
	}
	if got := readInstalledSkill(t, agentsDir); !strings.Contains(got, "ten") {
		t.Errorf("installed content = %q, want ten bytes", got)
	}
}

func TestAddPreviewJSONRequiresPreview(t *testing.T) {
	setupTestAgentsDir(t)
	addPreview = false
	addPreviewJSON = true
	t.Cleanup(func() { addPreviewJSON = false })
	if err := addCmd.RunE(addCmd, []string{"owner/repo/skill"}); err == nil || !strings.Contains(err.Error(), "--json requires --preview") {
		t.Fatalf("expected --json requires --preview, got: %v", err)
	}
}

func TestAddPreviewJSONEmitsMachineReadablePlan(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")
	addPreviewJSON = true
	t.Cleanup(func() { addPreviewJSON = false })

	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha\n---\n",
		"agents/beta/agent.md":  "agent body\n",
	})
	repoURL := previewFileURL(t, repoDir)

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{repoURL})
	})
	if runErr != nil {
		t.Fatalf("add --preview --json returned error: %v", runErr)
	}
	var doc addPreviewJSONOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if doc.Count != 2 || len(doc.Entries) != 2 {
		t.Fatalf("count=%d entries=%d, want 2", doc.Count, len(doc.Entries))
	}
	if doc.Entries[0].Kind != KindSkill || doc.Entries[0].Name != "alpha" {
		t.Errorf("first entry = %+v, want skill alpha", doc.Entries[0])
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "sage.yaml")); !os.IsNotExist(err) {
		t.Errorf("preview --json wrote sage.yaml (err=%v)", err)
	}
	assertDirEmpty(t, agentsDir)
}

func TestAddPreviewJSONAlreadyTracked(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")
	// Seed a tracked resource.
	repoDir := t.TempDir()
	initPreviewRepo(t, repoDir, map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\n"})
	repoURL := previewFileURL(t, repoDir)
	// Install for real, then preview the same source as JSON.
	prevPreview, prevJSON := addPreview, addPreviewJSON
	addPreview = false
	addPreviewJSON = false
	_ = captureStdout(t, func() { _ = addCmd.RunE(addCmd, []string{repoURL}) })
	addPreview = true
	addPreviewJSON = true
	t.Cleanup(func() { addPreview, addPreviewJSON = prevPreview, prevJSON })

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{repoURL})
	})
	if runErr != nil {
		t.Fatalf("preview --json of already-tracked returned error: %v", runErr)
	}
	var doc addPreviewJSONOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(doc.Entries) != 1 || !doc.Entries[0].AlreadyTracked {
		t.Fatalf("expected already_tracked=true, got %+v", doc.Entries)
	}
	_ = agentsDir
}

func TestAddPreviewJSONLocalDoesNotMutate(t *testing.T) {
	agentsDir := setupTestAgentsDir(t)
	withAddFlags(t, true, "", "", "")
	addPreviewJSON = true
	t.Cleanup(func() { addPreviewJSON = false })

	srcDir := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "my-skill"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "my-skill", "SKILL.md"), []byte("---\nname: x\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var runErr error
	out := captureStdout(t, func() {
		runErr = addCmd.RunE(addCmd, []string{srcDir})
	})
	if runErr != nil {
		t.Fatalf("local add --preview --json returned error: %v", runErr)
	}
	var doc addPreviewJSONOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if doc.Count != 1 {
		t.Fatalf("count=%d, want 1", doc.Count)
	}
	if _, err := os.Lstat(filepath.Join(agentsDir, "skills", "my-skill")); !os.IsNotExist(err) {
		t.Errorf("preview --json created symlink (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "sage.yaml")); !os.IsNotExist(err) {
		t.Errorf("preview --json wrote sage.yaml (err=%v)", err)
	}
}
