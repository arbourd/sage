package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncMirrorsExistingAgentsSkillsToGemini(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}
	mkFile(t, agentsDir, "skills/legacy/SKILL.md", "legacy skill")

	if err := syncCmd.RunE(syncCmd, nil); err != nil {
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
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}
	mkFile(t, agentsDir, "skills/legacy/SKILL.md", "legacy skill")

	// Create .gemini with a symlinked skills directory pointing outside
	outside := t.TempDir()
	geminiSkills := filepath.Join(home, ".gemini", "config", "skills")
	if err := os.MkdirAll(filepath.Dir(geminiSkills), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, geminiSkills); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	if err := mirrorExistingSkills(agentsDir); err == nil {
		t.Fatal("expected mirrorExistingSkills to fail on symlink ancestor, got nil")
	}

	err := syncCmd.RunE(syncCmd, nil)
	if err == nil {
		t.Fatal("expected syncCmd to fail when destination has symlinked ancestor, got nil")
	}
	if !strings.Contains(err.Error(), "failed to sync") {
		t.Errorf("expected 'failed to sync' error, got: %v", err)
	}
}

func TestSyncSkipsUnportableSkillWithWarningAndMirrorsValidSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}
	// Legitimate legacy valid skill directory
	mkFile(t, agentsDir, "skills/legacy-valid/SKILL.md", "valid legacy skill")
	// Unportable legacy directory (leading space) that predates name validation
	mkFile(t, agentsDir, "skills/ legacy/SKILL.md", "legacy with leading space")
	if err := syncCmd.RunE(syncCmd, nil); err != nil {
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
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	// New valid skill in the local source directory
	mkFile(t, source, "new-valid/SKILL.md", "---\nname: new-valid\n---\nnew valid skill")
	// Unportable directory in the local source directory (leading space)
	mkFile(t, source, " legacy/SKILL.md", "---\nname: legacy\n---\nunportable local skill")

	if err := syncCmd.RunE(syncCmd, nil); err != nil {
		t.Fatalf("sync failed due to unportable local skill: %v", err)
	}

	// The valid new skill must be linked
	newValidLink := filepath.Join(agentsDir, "skills", "new-valid")
	if _, err := os.Stat(newValidLink); err != nil {
		t.Errorf("expected new-valid to be linked at %s: %v", newValidLink, err)
	}

	// The unportable skill must not be linked
	unportableLink := filepath.Join(agentsDir, "skills", " legacy")
	if _, err := os.Stat(unportableLink); !os.IsNotExist(err) {
		t.Errorf("expected unportable skill to not be linked at %s", unportableLink)
	}

	// The manifest must have recorded new-valid, but not " legacy"
	cfg, err := LoadConfig(agentsDir)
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
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	source := t.TempDir()
	mkFile(t, source, "tracked/SKILL.md", "---\nname: tracked\n---\ntracked skill")
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{{Name: "tracked", LocalPath: source, Path: "tracked"}}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	// The first install root (~/.agents) is occupied by a real directory, so the
	// mirror root (~/.gemini) still installs.
	mkFile(t, source, "partial/SKILL.md", "---\nname: partial\n---\npartial skill")
	if err := os.MkdirAll(filepath.Join(agentsDir, "skills", "partial"), 0755); err != nil {
		t.Fatal(err)
	}

	_ = syncCmd.RunE(syncCmd, nil)

	mirror := filepath.Join(home, ".gemini", "config", "skills", "partial")
	if _, err := os.Lstat(mirror); err != nil {
		t.Fatalf("expected the mirror root install to be kept: %v", err)
	}
	if _, err := os.Lstat(mirror + ".sage-backup"); !os.IsNotExist(err) {
		t.Fatalf("mirror backup left behind after commit (err=%v)", err)
	}

	cfg, err := LoadConfig(agentsDir)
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
