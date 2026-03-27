package cmd

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestParseGitHubTreeURL(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantRepoURL   string
		wantRef       string
		wantSkillPath string
		wantOK        bool
	}{
		{
			name:          "standard tree URL",
			input:         "https://github.com/mattpocock/skills/tree/main/tdd",
			wantRepoURL:   "https://github.com/mattpocock/skills",
			wantRef:       "main",
			wantSkillPath: "tdd",
			wantOK:        true,
		},
		{
			name:          "tree URL with nested path",
			input:         "https://github.com/owner/repo/tree/dev/some/nested/skill",
			wantRepoURL:   "https://github.com/owner/repo",
			wantRef:       "dev",
			wantSkillPath: "some/nested/skill",
			wantOK:        true,
		},
		{
			name:          "trailing slash stripped",
			input:         "https://github.com/mattpocock/skills/tree/main/tdd/",
			wantRepoURL:   "https://github.com/mattpocock/skills",
			wantRef:       "main",
			wantSkillPath: "tdd",
			wantOK:        true,
		},
		{
			name:   "plain repo URL without tree",
			input:  "https://github.com/owner/repo",
			wantOK: false,
		},
		{
			name:   "shorthand — not a full URL",
			input:  "owner/repo/path",
			wantOK: false,
		},
		{
			name:   "empty string",
			input:  "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoURL, ref, skillPath, ok := parseGitHubTreeURL(tt.input)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if repoURL != tt.wantRepoURL {
				t.Errorf("repoURL = %q, want %q", repoURL, tt.wantRepoURL)
			}
			if ref != tt.wantRef {
				t.Errorf("ref = %q, want %q", ref, tt.wantRef)
			}
			if skillPath != tt.wantSkillPath {
				t.Errorf("skillPath = %q, want %q", skillPath, tt.wantSkillPath)
			}
		})
	}
}

func TestParseNpxInstallCommand(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantShorthand string
		wantOK        bool
	}{
		{
			name:          "npx skills@latest add owner/repo/path",
			input:         "npx skills@latest add mattpocock/skills/grill-me",
			wantShorthand: "mattpocock/skills/grill-me",
			wantOK:        true,
		},
		{
			name:          "npx with any package name and add subcommand",
			input:         "npx other-pkg@1.2.3 add owner/repo/path",
			wantShorthand: "owner/repo/path",
			wantOK:        true,
		},
		{
			name:          "npx without version tag",
			input:         "npx skills add owner/repo/path",
			wantShorthand: "owner/repo/path",
			wantOK:        true,
		},
		{
			name:          "npx nested skill path",
			input:         "npx skills@latest add owner/repo/some/nested/skill",
			wantShorthand: "owner/repo/some/nested/skill",
			wantOK:        true,
		},
		{
			name:   "not an npx command",
			input:  "owner/repo/path",
			wantOK: false,
		},
		{
			name:   "npx missing add subcommand — not matched",
			input:  "npx skills@latest owner/repo/path",
			wantOK: false,
		},
		{
			name:   "plain https URL",
			input:  "https://github.com/owner/repo/tree/main/tdd",
			wantOK: false,
		},
		{
			name:   "empty string",
			input:  "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shorthand, ok := parseNpxInstallCommand(tt.input)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if shorthand != tt.wantShorthand {
				t.Errorf("shorthand = %q, want %q", shorthand, tt.wantShorthand)
			}
		})
	}
}

func TestParseGitHubShorthand(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantRepoURL   string
		wantSkillPath string
		wantOK        bool
	}{
		{
			name:          "basic shorthand",
			input:         "mattpocock/skills/tdd",
			wantRepoURL:   "https://github.com/mattpocock/skills",
			wantSkillPath: "tdd",
			wantOK:        true,
		},
		{
			name:          "nested skill path",
			input:         "owner/repo/some/nested/skill",
			wantRepoURL:   "https://github.com/owner/repo",
			wantSkillPath: "some/nested/skill",
			wantOK:        true,
		},
		{
			name:   "full HTTPS URL rejected",
			input:  "https://github.com/owner/repo/tree/main/tdd",
			wantOK: false,
		},
		{
			name:   "only owner/repo — no path segment",
			input:  "owner/repo",
			wantOK: false,
		},
		{
			name:   "empty string",
			input:  "",
			wantOK: false,
		},
		{
			name:   "leading slash — empty owner",
			input:  "/owner/repo/path",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoURL, skillPath, ok := parseGitHubShorthand(tt.input)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if repoURL != tt.wantRepoURL {
				t.Errorf("repoURL = %q, want %q", repoURL, tt.wantRepoURL)
			}
			if skillPath != tt.wantSkillPath {
				t.Errorf("skillPath = %q, want %q", skillPath, tt.wantSkillPath)
			}
		})
	}
}

func TestParseRepoArg(t *testing.T) {
	tests := []struct {
		name     string
		arg      string
		flagRef  string
		flagPath string
		wantRepo string
		wantRef  string
		wantPath string
	}{
		{
			name:     "tree URL expands all three",
			arg:      "https://github.com/owner/repo/tree/main/skill-name",
			wantRepo: "https://github.com/owner/repo",
			wantRef:  "main",
			wantPath: "skill-name",
		},
		{
			name:     "tree URL flag ref wins over detected ref",
			arg:      "https://github.com/owner/repo/tree/main/skill-name",
			flagRef:  "dev",
			wantRepo: "https://github.com/owner/repo",
			wantRef:  "dev",
			wantPath: "skill-name",
		},
		{
			name:     "tree URL flag path wins over detected path",
			arg:      "https://github.com/owner/repo/tree/main/skill-name",
			flagPath: "other",
			wantRepo: "https://github.com/owner/repo",
			wantRef:  "main",
			wantPath: "other",
		},
		{
			name:     "shorthand owner/repo/path",
			arg:      "spf13/go-skills/go",
			wantRepo: "https://github.com/spf13/go-skills",
			wantRef:  "",
			wantPath: "go",
		},
		{
			name:     "npx command extracts shorthand",
			arg:      "npx skills@latest add spf13/go-skills/cobra-viper",
			wantRepo: "https://github.com/spf13/go-skills",
			wantRef:  "",
			wantPath: "cobra-viper",
		},
		{
			name:     "plain URL passthrough",
			arg:      "https://github.com/owner/repo.git",
			wantRepo: "https://github.com/owner/repo.git",
			wantRef:  "",
			wantPath: "",
		},
		{
			name:     "plain URL with flag path",
			arg:      "https://github.com/owner/repo.git",
			flagPath: "my-skill",
			wantRepo: "https://github.com/owner/repo.git",
			wantRef:  "",
			wantPath: "my-skill",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, ref, path := parseRepoArg(tt.arg, tt.flagRef, tt.flagPath)
			if repo != tt.wantRepo {
				t.Errorf("repo = %q, want %q", repo, tt.wantRepo)
			}
			if ref != tt.wantRef {
				t.Errorf("ref = %q, want %q", ref, tt.wantRef)
			}
			if path != tt.wantPath {
				t.Errorf("path = %q, want %q", path, tt.wantPath)
			}
		})
	}
}

// helpers for finder tests ---------------------------------------------------

func mkFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func sortedStrings(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------

func TestFindAgents(t *testing.T) {
	dir := t.TempDir()
	mkFile(t, dir, "agents/code-reviewer/agent.md", "---\nid: code-reviewer\n---\n")
	mkFile(t, dir, "agents/deploy-specialist/agent.md", "---\nid: deploy\n---\n")
	mkFile(t, dir, ".git/agents/ignored/agent.md", "should be skipped")

	paths, err := findAgents(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := sortedStrings(paths)
	want := []string{"agents/code-reviewer", "agents/deploy-specialist"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFindTasks(t *testing.T) {
	dir := t.TempDir()
	mkFile(t, dir, "tasks/daily-review/task.md", "---\nkind: task\n---\n")
	mkFile(t, dir, "tasks/weekly-sync/task.md", "---\nkind: task\n---\n")
	mkFile(t, dir, ".git/tasks/ignored/task.md", "should be skipped")

	paths, err := findTasks(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := sortedStrings(paths)
	want := []string{"tasks/daily-review", "tasks/weekly-sync"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFindMemories(t *testing.T) {
	dir := t.TempDir()
	mkFile(t, dir, "memories/arch-decisions.md", "---\nid: arch_001\n---\n")
	mkFile(t, dir, "memories/user-prefs.md", "---\nid: prefs_001\n---\n")
	mkFile(t, dir, ".git/memories/ignored.md", "should be skipped")
	mkFile(t, dir, "memories/plain.md", "just plain text")

	paths, err := findMemories(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := sortedStrings(paths)
	want := []string{"memories/arch-decisions.md", "memories/plain.md", "memories/user-prefs.md"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestDetectKinds(t *testing.T) {
	dir := t.TempDir()
	mkFile(t, dir, "skills/go/SKILL.md", "")
	mkFile(t, dir, "agents/reviewer/agent.md", "")
	mkFile(t, dir, "tasks/daily/task.md", "")
	mkFile(t, dir, "memories/prefs.md", "")

	found, err := detectKinds(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(found[KindSkill]) != 1 || found[KindSkill][0] != "skills/go" {
		t.Errorf("skills: got %v", found[KindSkill])
	}
	if len(found[KindAgent]) != 1 || found[KindAgent][0] != "agents/reviewer" {
		t.Errorf("agents: got %v", found[KindAgent])
	}
	if len(found[KindTask]) != 1 || found[KindTask][0] != "tasks/daily" {
		t.Errorf("tasks: got %v", found[KindTask])
	}
	if len(found[KindMemory]) != 1 || found[KindMemory][0] != "memories/prefs.md" {
		t.Errorf("memories: got %v", found[KindMemory])
	}
}
