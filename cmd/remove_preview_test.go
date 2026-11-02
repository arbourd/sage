package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withRemoveFlags(t *testing.T, preview, asJSON bool) {
	t.Helper()
	oldPreview, oldJSON := removePreview, removePreviewJSON
	removePreview, removePreviewJSON = preview, asJSON
	t.Cleanup(func() { removePreview, removePreviewJSON = oldPreview, oldJSON })
}

func seedLocalSkillForRemove(t *testing.T, dir string) string {
	t.Helper()
	srcDir := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "SKILL.md"), []byte("---\nname: my-skill\ndescription: test\n---\n"), 0644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	r := Resource{Name: "my-skill", LocalPath: portableLocalPath(srcDir), Path: "."}
	if err := cfg.AddSkill(r); err != nil {
		t.Fatalf("AddSkill: %v", err)
	}
	txns, err := syncLocalResource(dir, KindSkill, r)
	if err != nil {
		t.Fatalf("syncLocalResource: %v", err)
	}
	if err := cfg.Save(dir); err != nil {
		_ = rollbackAll(txns)
		t.Fatalf("Save: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}
	return srcDir
}

func TestRemovePreviewDoesNotMutate(t *testing.T) {
	dir := t.TempDir()
	agentsDirBak := agentsDir
	agentsDir = dir
	t.Cleanup(func() { agentsDir = agentsDirBak })

	seedLocalSkillForRemove(t, dir)

	beforeCFG, _ := LoadConfig(dir)
	beforeYAML, _ := os.ReadFile(filepath.Join(dir, "sage.yaml"))
	skillDest := filepath.Join(dir, "skills", "my-skill")
	if _, err := os.Lstat(skillDest); err != nil {
		t.Fatalf("pre-preview dest missing: %v", err)
	}

	withRemoveFlags(t, true, false)
	out := captureStdout(t, func() {
		if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"my-skill"}); err != nil {
			t.Fatalf("remove --preview: %v", err)
		}
	})
	if !strings.Contains(out, "Preview only") {
		t.Errorf("preview output missing trailer, got %q", out)
	}
	if !strings.Contains(out, "Undo:") {
		t.Errorf("preview output missing Undo hint, got %q", out)
	}

	afterYAML, _ := os.ReadFile(filepath.Join(dir, "sage.yaml"))
	if string(beforeYAML) != string(afterYAML) {
		t.Errorf("preview mutated sage.yaml")
	}
	afterCFG, _ := LoadConfig(dir)
	if len(afterCFG.Skills) != len(beforeCFG.Skills) {
		t.Errorf("preview changed skill count: %d -> %d", len(beforeCFG.Skills), len(afterCFG.Skills))
	}
	if _, err := os.Lstat(skillDest); err != nil {
		t.Errorf("preview removed destination: %v", err)
	}
}

func TestRemovePreviewJSONDoesNotMutate(t *testing.T) {
	dir := t.TempDir()
	agentsDirBak := agentsDir
	agentsDir = dir
	t.Cleanup(func() { agentsDir = agentsDirBak })

	seedLocalSkillForRemove(t, dir)

	beforeYAML, _ := os.ReadFile(filepath.Join(dir, "sage.yaml"))

	withRemoveFlags(t, true, true)
	out := captureStdout(t, func() {
		if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"my-skill"}); err != nil {
			t.Fatalf("remove --preview --json: %v", err)
		}
	})
	var doc removePlanOutput
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if doc.Count != 1 || len(doc.Plans) != 1 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if doc.Plans[0].Kind != KindSkill || doc.Plans[0].Name != "my-skill" {
		t.Errorf("unexpected plan: %+v", doc.Plans[0])
	}

	afterYAML, _ := os.ReadFile(filepath.Join(dir, "sage.yaml"))
	if string(beforeYAML) != string(afterYAML) {
		t.Errorf("preview --json mutated sage.yaml")
	}
	if _, err := os.Lstat(filepath.Join(dir, "skills", "my-skill")); err != nil {
		t.Errorf("preview --json removed destination: %v", err)
	}
}

func TestRemovePreviewJSONRequiresPreview(t *testing.T) {
	withRemoveFlags(t, false, true)
	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"my-skill"}); err == nil || !strings.Contains(err.Error(), "--json requires --preview") {
		t.Fatalf("want --json requires --preview, got %v", err)
	}
}

func TestRemoveNonexistentReturnsError(t *testing.T) {
	dir := t.TempDir()
	agentsDirBak := agentsDir
	agentsDir = dir
	t.Cleanup(func() { agentsDir = agentsDirBak })

	withRemoveFlags(t, true, false)
	if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"nope"}); err == nil || !strings.Contains(err.Error(), "not found in manifest") {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestRemoveReceiptIncludesUndo(t *testing.T) {
	dir := t.TempDir()
	agentsDirBak := agentsDir
	agentsDir = dir
	t.Cleanup(func() { agentsDir = agentsDirBak })

	seedLocalSkillForRemove(t, dir)

	withRemoveFlags(t, false, false)
	out := captureStdout(t, func() {
		if err := skillsRemoveCmd.RunE(skillsRemoveCmd, []string{"my-skill"}); err != nil {
			t.Fatalf("remove: %v", err)
		}
	})
	if !strings.Contains(out, "Removed") {
		t.Errorf("missing Removed line, got %q", out)
	}
	if !strings.Contains(out, "Undo:") {
		t.Errorf("missing Undo hint, got %q", out)
	}
}

func TestRemovePreviewRegistered(t *testing.T) {
	if skillsRemoveCmd.Flags().Lookup("preview") == nil {
		t.Fatal("skills remove does not register --preview")
	}
	if skillsRemoveCmd.Flags().Lookup("json") == nil {
		t.Fatal("skills remove does not register --json")
	}
	if agentsRemoveCmd.Flags().Lookup("preview") == nil {
		t.Fatal("agents remove does not register --preview")
	}
	if tasksRemoveCmd.Flags().Lookup("preview") == nil {
		t.Fatal("tasks remove does not register --preview")
	}
	if memoriesRemoveCmd.Flags().Lookup("preview") == nil {
		t.Fatal("memories remove does not register --preview")
	}
	if skillsRemoveCmd.Flags().Lookup("dry-run") != nil {
		t.Fatal("must not expose --dry-run; the only preview spelling is --preview")
	}
}
