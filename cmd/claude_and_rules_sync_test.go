package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncClaudeGlobalSkillsPreservesSyncedAndPrunesStale(t *testing.T) {
	fakeHome := t.TempDir()
	agentsDir := filepath.Join(fakeHome, ".agents")
	claudeSkills := filepath.Join(fakeHome, ".claude", "skills")
	if err := os.MkdirAll(filepath.Join(claudeSkills, "synced", "cloud-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(agentsDir, "skills", "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "skills", "go", "SKILL.md"), []byte("---\nname: go\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Pre-create a stale symlink pointing into ~/.agents/skills/old-skill
	if err := os.Symlink(filepath.Join(agentsDir, "skills", "old-skill"), filepath.Join(claudeSkills, "old-skill")); err != nil {
		t.Fatal(err)
	}

	if err := syncClaudeGlobalSkills(agentsDir, fakeHome); err != nil {
		t.Fatalf("syncClaudeGlobalSkills: %v", err)
	}
	if _, err := os.Stat(filepath.Join(claudeSkills, "go", "SKILL.md")); err != nil {
		t.Fatalf("expected active skill linked in ~/.claude/skills/go: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(claudeSkills, "old-skill")); !os.IsNotExist(err) {
		t.Fatalf("expected stale symlink old-skill to be pruned")
	}
	if _, err := os.Stat(filepath.Join(claudeSkills, "synced", "cloud-skill")); err != nil {
		t.Fatalf("expected ~/.claude/skills/synced to be preserved: %v", err)
	}
}

func TestLocalProfileUseBridgesClaudeSkillsAndExcludesGit(t *testing.T) {
	globalDir, _ := setupProfileTestGlobalDir(t)
	projectDir := t.TempDir()
	// Simulate a git repository
	if err := os.MkdirAll(filepath.Join(projectDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	localAgents := filepath.Join(projectDir, ".agents")
	cfg, err := LoadConfig(globalDir)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := executeLocalProfileUse(globalDir, cfg, localAgents, []string{"go"}, false, true, false, &buf); err != nil {
		t.Fatalf("executeLocalProfileUse: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "go", "SKILL.md")); err != nil {
		t.Fatalf("expected .claude/skills/go/SKILL.md via bridge: %v", err)
	}
	excl, err := os.ReadFile(filepath.Join(projectDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("reading .git/info/exclude: %v", err)
	}
	if !strings.Contains(string(excl), ".claude/skills") {
		t.Fatalf("expected .claude/skills in .git/info/exclude, got %q", string(excl))
	}

	// Clearing profile removes bridge symlink cleanly.
	buf.Reset()
	if err := executeLocalProfileClear(localAgents, false, true, &buf); err != nil {
		t.Fatalf("executeLocalProfileClear: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(projectDir, ".claude", "skills")); !os.IsNotExist(err) {
		t.Fatalf("expected .claude/skills bridge symlink removed on clear")
	}
	excl, err = os.ReadFile(filepath.Join(projectDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("reading .git/info/exclude after clear: %v", err)
	}
	if strings.Contains(string(excl), ".claude/skills") {
		t.Fatalf("expected .claude/skills dropped from .git/info/exclude on clear, got %q", string(excl))
	}
}

func TestRemoveGitExcludeEntryFollowsWorktreeCommondir(t *testing.T) {
	projectDir := t.TempDir()
	commonDir := t.TempDir()
	worktreeGitDir := filepath.Join(commonDir, "worktrees", "wt")
	if err := os.MkdirAll(worktreeGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktreeGitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".git"), []byte("gitdir: "+worktreeGitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(commonDir, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("*.log\n.claude/skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeGitExcludeEntry(projectDir, ".claude/skills")
	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading common info/exclude: %v", err)
	}
	if strings.Contains(string(got), ".claude/skills") {
		t.Fatalf("expected .claude/skills removed from common info/exclude, got %q", string(got))
	}
	if !strings.Contains(string(got), "*.log") {
		t.Fatalf("expected unrelated exclude patterns preserved, got %q", string(got))
	}
}

func TestSyncScopedRulesRefusesToOverwriteUntrackedRule(t *testing.T) {
	fakeHome := t.TempDir()
	agentsDir := filepath.Join(fakeHome, ".agents")
	claudeRules := filepath.Join(fakeHome, ".claude", "rules")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeRules, 0o755); err != nil {
		t.Fatal(err)
	}
	goRule := "---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "rules", "go.md"), []byte(goRule), 0o644); err != nil {
		t.Fatal(err)
	}
	userRule := "# my hand-written go rules\n"
	if err := os.WriteFile(filepath.Join(claudeRules, "go.md"), []byte(userRule), 0o644); err != nil {
		t.Fatal(err)
	}

	err := syncScopedRules(agentsDir, fakeHome)
	if err == nil {
		t.Fatalf("expected syncScopedRules to refuse overwriting an untracked rule")
	}
	if !strings.Contains(err.Error(), "was not created by sage") {
		t.Fatalf("unexpected error: %v", err)
	}
	got, rerr := os.ReadFile(filepath.Join(claudeRules, "go.md"))
	if rerr != nil {
		t.Fatalf("reading user rule: %v", rerr)
	}
	if string(got) != userRule {
		t.Fatalf("user rule overwritten: got %q", string(got))
	}
}

func TestSyncScopedRulesEmitsClaudeAndAGYAndPrunesDeleted(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("SAGE_GEMINI_PLUGIN", "sage-agents")
	agentsDir := filepath.Join(fakeHome, ".agents")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".gemini", "config", "plugins", "sage-agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	goRule := "---\nglobs:\n  - \"**/*.go\"\n  - \"**/go.mod\"\n---\n# Go Rule\nRun go vet.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "rules", "go.md"), []byte(goRule), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "rules", "README.md"), []byte("# README\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("syncScopedRules: %v", err)
	}

	cRule, err := os.ReadFile(filepath.Join(fakeHome, ".claude", "rules", "go.md"))
	if err != nil {
		t.Fatalf("expected Claude rule: %v", err)
	}
	if !strings.Contains(string(cRule), "paths:\n  - \"**/*.go\"\n  - \"**/go.mod\"") {
		t.Fatalf("unexpected Claude rule format:\n%s", string(cRule))
	}

	aRule, err := os.ReadFile(filepath.Join(fakeHome, ".gemini", "config", "plugins", "sage-agents", "rules", "go.md"))
	if err != nil {
		t.Fatalf("expected AGY rule: %v", err)
	}
	if !strings.Contains(string(aRule), "trigger: glob\nglobs: \"**/*.go, **/go.mod\"") {
		t.Fatalf("unexpected AGY rule format:\n%s", string(aRule))
	}

	// Remove source rule -> pruned on next sync.
	if err := os.Remove(filepath.Join(agentsDir, "rules", "go.md")); err != nil {
		t.Fatal(err)
	}
	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("syncScopedRules prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fakeHome, ".claude", "rules", "go.md")); !os.IsNotExist(err) {
		t.Fatalf("expected removed rule pruned from ~/.claude/rules")
	}
	if _, err := os.Stat(filepath.Join(fakeHome, ".gemini", "config", "plugins", "sage-agents", "rules", "go.md")); !os.IsNotExist(err) {
		t.Fatalf("expected removed rule pruned from Gemini plugin rules")
	}
}

func TestSyncScopedRulesRefusesSymlinkDestinationWithMatchingBytes(t *testing.T) {
	fakeHome := t.TempDir()
	agentsDir := filepath.Join(fakeHome, ".agents")
	claudeRules := filepath.Join(fakeHome, ".claude", "rules")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeRules, 0o755); err != nil {
		t.Fatal(err)
	}
	goRule := "---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "rules", "go.md"), []byte(goRule), 0o644); err != nil {
		t.Fatal(err)
	}
	// A dotfiles symlink whose target already renders byte-identically.
	dotfiles := filepath.Join(fakeHome, "dotfiles", "claude-go.md")
	if err := os.MkdirAll(filepath.Dir(dotfiles), 0o755); err != nil {
		t.Fatal(err)
	}
	rendered := renderClaudeScopedRule(scopedRule{Name: "go.md", Globs: []string{"**/*.go"}, Body: "# Go Rule\nRun go vet.\n"})
	if err := os.WriteFile(dotfiles, rendered, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, filepath.Join(claudeRules, "go.md")); err != nil {
		t.Fatal(err)
	}

	err := syncScopedRules(agentsDir, fakeHome)
	if err == nil {
		t.Fatalf("expected syncScopedRules to refuse a symlinked rule destination")
	}
	if !strings.Contains(err.Error(), "was not created by sage") {
		t.Fatalf("unexpected error: %v", err)
	}
	fi, lerr := os.Lstat(filepath.Join(claudeRules, "go.md"))
	if lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected the user symlink to survive, lstat err=%v", lerr)
	}
}

func TestSyncScopedRulesRefreshesTrackedRule(t *testing.T) {
	fakeHome := t.TempDir()
	agentsDir := filepath.Join(fakeHome, ".agents")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(agentsDir, "rules", "go.md")
	if err := os.WriteFile(src, []byte("---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("first syncScopedRules: %v", err)
	}
	if err := os.WriteFile(src, []byte("---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet and go test.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("re-sync of a tracked rule must not refuse: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(fakeHome, ".claude", "rules", "go.md"))
	if err != nil {
		t.Fatalf("reading refreshed rule: %v", err)
	}
	if !strings.Contains(string(got), "Run go vet and go test.") {
		t.Fatalf("expected the tracked rule refreshed, got %q", string(got))
	}
}

func TestProfileClearKeepsExcludeWhileSiblingWorktreeBridgeLives(t *testing.T) {
	commonDir := t.TempDir()
	excludePath := filepath.Join(commonDir, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte(".claude/skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	makeWorktree := func(name string) string {
		root := filepath.Join(t.TempDir(), name)
		gitDir := filepath.Join(commonDir, "worktrees", name)
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// git records the path back to the worktree's .git file here.
		if err := os.WriteFile(filepath.Join(gitDir, "gitdir"), []byte(filepath.Join(root, ".git")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, ".agents", "skills"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".agents", localClaudeBridgeMarker), []byte("1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..", ".agents", "skills"), filepath.Join(root, ".claude", "skills")); err != nil {
			t.Fatal(err)
		}
		return root
	}
	rootA := makeWorktree("a")
	rootB := makeWorktree("b")

	removeLocalClaudeSkillsBridge(filepath.Join(rootA, ".agents"))
	kept, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude: %v", err)
	}
	if !strings.Contains(string(kept), ".claude/skills") {
		t.Fatalf("expected the shared exclude entry kept while worktree b keeps its bridge, got %q", string(kept))
	}

	removeLocalClaudeSkillsBridge(filepath.Join(rootB, ".agents"))
	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude after both cleared: %v", err)
	}
	if strings.Contains(string(got), ".claude/skills") {
		t.Fatalf("expected the exclude entry dropped once no bridge remains, got %q", string(got))
	}
}

func TestSyncScopedRulesAdoptsIdenticalUntrackedRule(t *testing.T) {
	fakeHome := t.TempDir()
	agentsDir := filepath.Join(fakeHome, ".agents")
	claudeRules := filepath.Join(fakeHome, ".claude", "rules")
	if err := os.MkdirAll(filepath.Join(agentsDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeRules, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(agentsDir, "rules", "go.md")
	if err := os.WriteFile(src, []byte("---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A pre-existing identical file with no manifest is adopted, matching
	// mirrorCommandsInto, so the upstream edit below must refresh it.
	identical := renderClaudeScopedRule(scopedRule{Name: "go.md", Globs: []string{"**/*.go"}, Body: "# Go Rule\nRun go vet.\n"})
	if err := os.WriteFile(filepath.Join(claudeRules, "go.md"), identical, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("adopting an identical untracked rule must not fail: %v", err)
	}
	if err := os.WriteFile(src, []byte("---\nglobs:\n  - \"**/*.go\"\n---\n# Go Rule\nRun go vet and go test.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncScopedRules(agentsDir, fakeHome); err != nil {
		t.Fatalf("re-sync after adoption must refresh, not refuse: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(claudeRules, "go.md"))
	if err != nil {
		t.Fatalf("reading adopted rule: %v", err)
	}
	if !strings.Contains(string(got), "Run go vet and go test.") {
		t.Fatalf("expected the adopted rule refreshed, got %q", string(got))
	}
}

func TestProfileClearDropsExcludeWhenBridgeReplacedByUserDir(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	if err := os.WriteFile(excludePath, []byte(".claude/skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, ".agents", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".agents", localClaudeBridgeMarker), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	userSkill := filepath.Join(projectDir, ".claude", "skills", "mine", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(userSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userSkill, []byte("---\nname: mine\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeLocalClaudeSkillsBridge(filepath.Join(projectDir, ".agents"))
	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude: %v", err)
	}
	if strings.Contains(string(got), ".claude/skills") {
		t.Fatalf("expected the stale exclude entry dropped, got %q", string(got))
	}
	if _, err := os.Stat(userSkill); err != nil {
		t.Fatalf("user-authored skill must survive clear: %v", err)
	}
}

func TestProfileClearKeepsUserAuthoredExcludeWithoutBridge(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	userLine := ".claude/skills\n"
	if err := os.WriteFile(excludePath, []byte(userLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, ".agents", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	userSkill := filepath.Join(projectDir, ".claude", "skills", "mine", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(userSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userSkill, []byte("---\nname: mine\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeLocalClaudeSkillsBridge(filepath.Join(projectDir, ".agents"))
	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude: %v", err)
	}
	if string(got) != userLine {
		t.Fatalf("a repo sage never bridged must keep its hand-authored exclude line, got %q", string(got))
	}
}

func TestProfileClearDropsExcludeForPremarkerBridge(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	if err := os.WriteFile(excludePath, []byte(".claude/skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, ".agents", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(projectDir, ".claude", "skills")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", ".agents", "skills"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	// A bridge installed before the marker existed still drops the line: the
	// removed sage-target symlink is itself the record.
	removeLocalClaudeSkillsBridge(filepath.Join(projectDir, ".agents"))
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("expected the sage bridge removed, err=%v", err)
	}
	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("reading exclude: %v", err)
	}
	if strings.Contains(string(got), ".claude/skills") {
		t.Fatalf("expected the exclude entry dropped for a pre-marker bridge, got %q", string(got))
	}
}
