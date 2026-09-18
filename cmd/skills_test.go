package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillsRemoveRemovesGeminiMirror(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	r := Resource{Name: "cobra-viper", Repo: "https://example.com/skills", Path: "cobra-viper"}
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{r}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	agentsSkill := filepath.Join(agentsDir, "skills", r.Name, "SKILL.md")
	geminiSkill := filepath.Join(home, ".gemini", "skills", r.Name, "SKILL.md")
	mkFile(t, agentsDir, filepath.Join("skills", r.Name, "SKILL.md"), "skill instructions")
	mkFile(t, filepath.Join(home, ".gemini"), filepath.Join("skills", r.Name, "SKILL.md"), "skill instructions")

	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{r.Name}); err != nil {
		t.Fatalf("skills remove: %v", err)
	}

	for _, path := range []string{agentsSkill, geminiSkill} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("skill remains at %s, stat error = %v", path, err)
		}
	}
}

func TestSkillsRemoveLegacyInvalidEntryEscapeHatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Write a manifest directly with two legacy-invalid entries and one valid entry.
	manifest := "skills:\n  - name: aux\n    repo: https://example.com/aux\n    path: .\n  - name: \"bad:skill\"\n    repo: https://example.com/bad\n    path: .\n  - name: good-skill\n    repo: https://example.com/good\n    path: .\n"
	manifestPath := filepath.Join(agentsDir, "sage.yaml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Normal LoadConfig must fail-closed, naming both manifest path and the offending entry.
	_, err := LoadConfig(agentsDir)
	if err == nil {
		t.Fatal("expected LoadConfig to fail on manifest with invalid entries, got nil")
	}
	if !strings.Contains(err.Error(), manifestPath) {
		t.Errorf("expected error to contain manifest path %q, got: %v", manifestPath, err)
	}
	if !strings.Contains(err.Error(), `"aux"`) {
		t.Errorf("expected error to name offending entry \"aux\", got: %v", err)
	}

	// 2. Remove the first invalid entry ("aux") via CLI command.
	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"aux"}); err != nil {
		t.Fatalf("skills remove aux failed: %v", err)
	}

	// 3. LoadConfig must still fail-closed because "bad:skill" is still present,
	// naming the manifest path and "bad:skill".
	_, err = LoadConfig(agentsDir)
	if err == nil {
		t.Fatal("expected LoadConfig to fail while bad:skill remains, got nil")
	}
	if !strings.Contains(err.Error(), manifestPath) {
		t.Errorf("expected error to contain manifest path %q, got: %v", manifestPath, err)
	}
	if !strings.Contains(err.Error(), `"bad:skill"`) {
		t.Errorf("expected error to name offending entry \"bad:skill\", got: %v", err)
	}

	// 4. Remove the second invalid entry ("bad:skill") via CLI command.
	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"bad:skill"}); err != nil {
		t.Fatalf("skills remove bad:skill failed: %v", err)
	}

	// 5. All invalid entries have been removed via CLI. Now LoadConfig must succeed!
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("expected LoadConfig to succeed after removing invalid entries, got: %v", err)
	}
	if len(cfg.Skills) != 1 || cfg.Skills[0].Name != "good-skill" {
		t.Errorf("expected only good-skill to remain, got: %+v", cfg.Skills)
	}

	// 6. Normal CLI command (list) must succeed now.
	if err := skillsListCmd.RunE(skillsListCmd, nil); err != nil {
		t.Fatalf("skills list failed after repair: %v", err)
	}
}

func TestSkillsRemoveCaseInsensitiveDeletesOnDiskDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	storedName := "Cobra-Viper"
	r := Resource{Name: storedName, Repo: "https://example.com/skills", Path: "Cobra-Viper"}
	if err := os.MkdirAll(agentsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Skills: []Resource{r}}).Save(agentsDir); err != nil {
		t.Fatal(err)
	}

	agentsSkill := filepath.Join(agentsDir, "skills", storedName, "SKILL.md")
	geminiSkill := filepath.Join(home, ".gemini", "skills", storedName, "SKILL.md")
	mkFile(t, agentsDir, filepath.Join("skills", storedName, "SKILL.md"), "skill instructions")
	mkFile(t, filepath.Join(home, ".gemini"), filepath.Join("skills", storedName, "SKILL.md"), "skill instructions")

	// Verify stored directories exist before removal
	agentsSkillDir := filepath.Join(agentsDir, "skills", storedName)
	geminiSkillDir := filepath.Join(home, ".gemini", "skills", storedName)
	if _, err := os.Stat(agentsSkillDir); err != nil {
		t.Fatalf("setup: expected %s to exist: %v", agentsSkillDir, err)
	}
	if _, err := os.Stat(geminiSkillDir); err != nil {
		t.Fatalf("setup: expected %s to exist: %v", geminiSkillDir, err)
	}

	// Remove using different casing: "cobra-viper"
	cliArg := strings.ToLower(storedName)
	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{cliArg}); err != nil {
		t.Fatalf("skills remove %q: %v", cliArg, err)
	}

	// 1. Assert manifest entry is gone
	cfg, err := LoadConfig(agentsDir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	for _, s := range cfg.Skills {
		if strings.EqualFold(s.Name, storedName) {
			t.Errorf("manifest still contains skill %q", s.Name)
		}
	}

	// 2. Assert on-disk directory is deleted (assert absence)
	for _, path := range []string{agentsSkill, geminiSkill} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("skill file remains at %s, stat error = %v", path, err)
		}
	}
	if _, err := os.Stat(agentsSkillDir); !os.IsNotExist(err) {
		t.Errorf("stored skill directory remains at %s, stat error = %v", agentsSkillDir, err)
	}
	if _, err := os.Stat(geminiSkillDir); !os.IsNotExist(err) {
		t.Errorf("gemini mirror skill directory remains at %s, stat error = %v", geminiSkillDir, err)
	}
}

func TestRemoveResourceReturnsStoredName(t *testing.T) {
	cfg := &Config{
		Skills:   []Resource{{Name: "Cobra-Viper"}},
		Agents:   []Resource{{Name: "Agent-007"}},
		Tasks:    []Resource{{Name: "My-Task"}},
		Memories: []Resource{{Name: "User-Prefs"}},
		Commands: []Resource{{Name: "Deploy-Cmd"}},
	}

	stored, ok := cfg.RemoveSkill("cobra-viper")
	if !ok || stored != "Cobra-Viper" {
		t.Errorf("RemoveSkill: got (%q, %v), want (%q, true)", stored, ok, "Cobra-Viper")
	}

	stored, ok = cfg.RemoveAgent("agent-007")
	if !ok || stored != "Agent-007" {
		t.Errorf("RemoveAgent: got (%q, %v), want (%q, true)", stored, ok, "Agent-007")
	}

	stored, ok = cfg.RemoveTask("my-task")
	if !ok || stored != "My-Task" {
		t.Errorf("RemoveTask: got (%q, %v), want (%q, true)", stored, ok, "My-Task")
	}

	stored, ok = cfg.RemoveMemory("user-prefs")
	if !ok || stored != "User-Prefs" {
		t.Errorf("RemoveMemory: got (%q, %v), want (%q, true)", stored, ok, "User-Prefs")
	}

	stored, ok = cfg.RemoveCommand("deploy-cmd")
	if !ok || stored != "Deploy-Cmd" {
		t.Errorf("RemoveCommand: got (%q, %v), want (%q, true)", stored, ok, "Deploy-Cmd")
	}

	stored, ok = cfg.RemoveSkill("nonexistent")
	if ok || stored != "" {
		t.Errorf("RemoveSkill nonexistent: got (%q, %v), want (\"\", false)", stored, ok)
	}
}

// TestSkillsRemoveValidatesAllRootsBeforeDeleting guards against partial
// deletion: when a later install root fails containment, nothing may have been
// removed from an earlier root yet.
func TestSkillsRemoveValidatesAllRootsBeforeDeleting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	previousAgentsDir := agentsDir
	agentsDir = filepath.Join(home, ".agents")
	t.Cleanup(func() { agentsDir = previousAgentsDir })

	skillDir := filepath.Join(agentsDir, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: my-skill\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	manifest := "skills:\n  - name: my-skill\n    repo: https://example.com/x\n    path: .\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "sage.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	// The Gemini mirror root is the second install root for skills; make its
	// "skills" directory an unexpected symlink so only that root fails.
	geminiDir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(geminiDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(geminiDir, "skills")); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}

	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"my-skill"}); err == nil {
		t.Fatal("expected remove to fail when a later install root fails containment")
	}
	if _, err := os.Stat(skillDir); err != nil {
		t.Fatalf("skill directory in the primary root was deleted despite the failure: %v", err)
	}
}