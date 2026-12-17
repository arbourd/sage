package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncMirrorsExistingAgentsSkillsToGemini(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(dir); err != nil {
		t.Fatal(err)
	}
	mkFile(t, dir, "skills/legacy/SKILL.md", "legacy skill")

	if _, _, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v", err)
	}

	geminiLegacy := filepath.Join(home, ".gemini", "config", "skills", "legacy", "SKILL.md")
	contents, err := os.ReadFile(geminiLegacy)
	if err != nil {
		t.Fatalf("reading mirrored legacy Gemini skill: %v", err)
	}
	if string(contents) != "legacy skill" {
		t.Errorf("Gemini legacy skill contents = %q, want %q", contents, "legacy skill")
	}
}

func TestSyncMirrorFailsOnAncestorSymlink(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(dir); err != nil {
		t.Fatal(err)
	}
	mkFile(t, dir, "skills/legacy/SKILL.md", "legacy skill")

	// Create .gemini with a symlinked skills directory pointing outside
	outside := t.TempDir()
	geminiSkills := filepath.Join(home, ".gemini", "config", "skills")
	if err := os.MkdirAll(filepath.Dir(geminiSkills), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, geminiSkills); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	if err := mirrorExistingSkills(dir); err == nil {
		t.Fatal("expected mirrorExistingSkills to fail on symlink ancestor, got nil")
	}

	_, _, err := runCLI(t, "sync")
	if err == nil {
		t.Fatal("expected sync to fail when destination has symlinked ancestor, got nil")
	}
	if !strings.Contains(err.Error(), "failed to sync") {
		t.Errorf("expected 'failed to sync' error, got: %v", err)
	}
}

// TestMirrorExistingSkillsSkipsUnreadableSkill pins the per-skill failure
// contract: one unreadable skill is warned and skipped while every other skill
// still mirrors, and the function reports success. The fixture is a
// self-referential symlink, which no platform can stat, standing in for a
// skill behind a Windows junction that reports "The path cannot be traversed".
func TestMirrorExistingSkillsSkipsUnreadableSkill(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	mkFile(t, dir, "skills/good/SKILL.md", "good skill")
	if err := os.Symlink("bad", filepath.Join(dir, "skills", "bad")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	var errOut bytes.Buffer
	if err := mirrorExistingSkillsContext(context.Background(), dir, &errOut); err != nil {
		t.Fatalf("one unreadable skill must not void the mirror: %v", err)
	}

	geminiGood := filepath.Join(home, ".gemini", "config", "skills", "good", "SKILL.md")
	contents, err := os.ReadFile(geminiGood)
	if err != nil {
		t.Fatalf("good skill was not mirrored: %v", err)
	}
	if string(contents) != "good skill" {
		t.Errorf("mirrored good skill contents = %q, want %q", string(contents), "good skill")
	}

	geminiBad := filepath.Join(home, ".gemini", "config", "skills", "bad")
	if _, err := os.Lstat(geminiBad); !os.IsNotExist(err) {
		t.Errorf("unreadable skill must not be mirrored, Lstat(%s) err = %v", geminiBad, err)
	}

	out := errOut.String()
	if !strings.Contains(out, `skipping skill "bad"`) {
		t.Errorf("warning must name the skipped skill, got %q", out)
	}
	if !strings.Contains(out, "mirrored 1 skill(s) to Gemini, skipped 1") {
		t.Errorf("summary must report mirrored and skipped counts, got %q", out)
	}
}

// TestMirrorExistingSkillsReportsWholeMirrorFailure keeps the whole-mirror
// contract: an unusable destination root is still an error, not a skip.
func TestMirrorExistingSkillsReportsWholeMirrorFailure(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	mkFile(t, dir, "skills/good/SKILL.md", "good skill")
	// A regular file where the Gemini skills root belongs: no per-skill skip can
	// repair that, so the mirror must fail rather than report a clean run.
	mkFile(t, home, ".gemini/config/skills", "not a directory")

	var errOut bytes.Buffer
	if err := mirrorExistingSkillsContext(context.Background(), dir, &errOut); err == nil {
		t.Fatal("expected an error when the destination root is not a directory, got nil")
	}
}

func TestSyncSkipsUnportableSkillWithWarningAndMirrorsValidSkills(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(dir); err != nil {
		t.Fatal(err)
	}
	// Legitimate legacy valid skill directory
	mkFile(t, dir, "skills/legacy-valid/SKILL.md", "valid legacy skill")
	// Unportable legacy directory (leading space) that predates name validation
	mkFile(t, dir, "skills/ legacy/SKILL.md", "legacy with leading space")
	if _, _, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync failed due to unportable legacy skill: %v", err)
	}

	// The valid legacy skill must be mirrored to Gemini
	geminiValid := filepath.Join(home, ".gemini", "config", "skills", "legacy-valid", "SKILL.md")
	contents, err := os.ReadFile(geminiValid)
	if err != nil {
		t.Fatalf("reading mirrored legacy Gemini skill: %v", err)
	}
	if string(contents) != "valid legacy skill" {
		t.Errorf("Gemini legacy skill contents = %q, want %q", contents, "valid legacy skill")
	}

	// The unportable skill must not be mirrored
	geminiUnportable := filepath.Join(home, ".gemini", "config", "skills", " legacy")
	if _, err := os.Stat(geminiUnportable); !os.IsNotExist(err) {
		t.Errorf("expected unportable skill to not be mirrored at %s", geminiUnportable)
	}
}

func TestSyncSkipsUnportableLocalSourceWithWarning(t *testing.T) {
	dir := setupTestAgentsDir(t)

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(dir); err != nil {
		t.Fatal(err)
	}

	// New valid skill in the local source directory
	mkFile(t, source, "new-valid/SKILL.md", "---\nname: new-valid\n---\nnew valid skill")
	// Unportable directory in the local source directory (leading space)
	mkFile(t, source, " legacy/SKILL.md", "---\nname: legacy\n---\nunportable local skill")

	if _, _, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync failed due to unportable local skill: %v", err)
	}

	// The valid new skill must be linked
	newValidLink := filepath.Join(dir, "skills", "new-valid")
	if _, err := os.Stat(newValidLink); err != nil {
		t.Errorf("expected new-valid to be linked at %s: %v", newValidLink, err)
	}

	// The unportable skill must not be linked
	unportableLink := filepath.Join(dir, "skills", " legacy")
	if _, err := os.Stat(unportableLink); !os.IsNotExist(err) {
		t.Errorf("expected unportable skill to not be linked at %s", unportableLink)
	}

	// The manifest must have recorded new-valid, but not " legacy"
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	foundValid := false
	for _, s := range cfg.Skills {
		if s.Name == " legacy" {
			t.Errorf("unportable skill ' legacy' found in manifest")
		}
		if s.Name == "new-valid" {
			foundValid = true
		}
	}
	if !foundValid {
		t.Errorf("expected new-valid to be recorded in manifest")
	}
}

// TestSyncLocalRescanKeepsAndTracksPartialInstall covers the install roots'
// documented independence: when one root conflicts but another links
// successfully, the successful install is kept, finalized, and recorded in the
// manifest rather than being rolled back or orphaned.
func TestSyncLocalRescanKeepsAndTracksPartialInstall(t *testing.T) {
	dir := setupTestAgentsDir(t)
	home := filepath.Dir(dir)

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(dir); err != nil {
		t.Fatal(err)
	}

	// The first install root (~/.agents) is occupied by a real directory, so the
	// mirror root (~/.gemini) still installs.
	mkFile(t, source, "partial/SKILL.md", "---\nname: partial\n---\npartial skill")
	if err := os.MkdirAll(filepath.Join(dir, "skills", "partial"), 0755); err != nil {
		t.Fatal(err)
	}

	_, _, _ = runCLI(t, "sync")

	mirror := filepath.Join(home, ".gemini", "config", "skills", "partial")
	if _, err := os.Lstat(mirror); err != nil {
		t.Fatalf("expected the mirror root install to be kept: %v", err)
	}
	if _, err := os.Lstat(mirror + ".sage-backup"); !os.IsNotExist(err) {
		t.Fatalf("mirror backup left behind after commit (err=%v)", err)
	}

	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	found := false
	for _, s := range cfg.Skills {
		if s.Name == "partial" {
			found = true
		}
	}
	if !found {
		t.Error("expected the partially installed resource to be tracked in the manifest")
	}
}
