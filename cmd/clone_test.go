package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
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
			name:          "two-segment owner/repo with no path",
			input:         "sickn33/antigravity-awesome-skills",
			wantRepoURL:   "https://github.com/sickn33/antigravity-awesome-skills",
			wantSkillPath: "",
			wantOK:        true,
		},
		{
			name:   "full HTTPS URL rejected",
			input:  "https://github.com/owner/repo/tree/main/tdd",
			wantOK: false,
		},
		{
			name:          "only owner/repo — no path segment",
			input:         "owner/repo",
			wantRepoURL:   "https://github.com/owner/repo",
			wantSkillPath: "",
			wantOK:        true,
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
			name:     "npx command with two-segment owner/repo (no path)",
			arg:      "npx skills add sickn33/antigravity-awesome-skills",
			wantRepo: "https://github.com/sickn33/antigravity-awesome-skills",
			wantRef:  "",
			wantPath: "",
		},
		{
			name:     "shorthand owner/repo expands with no path",
			arg:      "sickn33/antigravity-awesome-skills",
			wantRepo: "https://github.com/sickn33/antigravity-awesome-skills",
			wantRef:  "",
			wantPath: "",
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

// ---------------------------------------------------------------------------
// Local-path helpers
// ---------------------------------------------------------------------------

func TestIsLocalPath(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{".", true},
		{"..", true},
		{"~/code/skills", true},
		{`~\code\skills`, true},
		{"~", true},
		{".", true},
		{"..", true},
		{"./skills", true},
		{`.\skills`, true},
		{"../skills", true},
		{`..\skills`, true},
		{"/absolute/path", true},
		{`\absolute\path`, true},
		{"owner/repo", false},
		{"owner/repo/path", false},
		{"https://github.com/owner/repo", false},
		{"npx skills@latest add owner/repo/path", false},
	}
	for _, tt := range tests {
		if got := isLocalPath(tt.input); got != tt.want {
			t.Errorf("isLocalPath(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		input   string
		wantSuf string // expected suffix of the result
		wantErr bool
	}{
		{"~/foo/bar", "/foo/bar", false},
		{`~\foo\bar`, "/foo/bar", false},
		{`~/foo\bar`, "/foo/bar", false},
		{"~", "", false}, // result == home
		{"/abs/path", "/abs/path", false},
	}
	for _, tt := range tests {
		got, err := expandPath(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("expandPath(%q) err = %v, wantErr %v", tt.input, err, tt.wantErr)
			continue
		}
		if tt.input == "~" {
			if got != home {
				t.Errorf("expandPath(~) = %q, want %q", got, home)
			}
			continue
		}
		want := filepath.Join(home, filepath.FromSlash(tt.wantSuf))
		if tt.input == "/abs/path" {
			want, _ = filepath.Abs("/abs/path")
		}
		if got != want {
			t.Errorf("expandPath(%q) = %q, want %q", tt.input, got, want)
		}
	}
}

func TestLinkPath(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "link")

	// Create symlink.
	if err := linkPath(src, dst); err != nil {
		t.Fatalf("linkPath: %v", err)
	}
	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatalf("Lstat after linkPath: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected a symlink, got a regular entry")
	}
	target, err := os.Readlink(dst)
	if err != nil {
		t.Fatal(err)
	}
	if target != src {
		t.Errorf("symlink target = %q, want %q", target, src)
	}

	// Replace existing symlink — should not error.
	src2 := t.TempDir()
	if err := linkPath(src2, dst); err != nil {
		t.Fatalf("linkPath (replace): %v", err)
	}
	target2, _ := os.Readlink(dst)
	if target2 != src2 {
		t.Errorf("replaced symlink target = %q, want %q", target2, src2)
	}

	// Real directory at dst — should error.
	realDir := t.TempDir()
	if err := linkPath(src, realDir); err == nil {
		t.Error("expected error when dst is a real directory, got nil")
	}
}

func TestSyncLocalResource(t *testing.T) {
	srcRoot := t.TempDir()
	mkFile(t, srcRoot, "cobra-viper/SKILL.md", "")
	mkFile(t, srcRoot, "cobra-viper/prompt.md", "prompt content")

	agentsD := t.TempDir()
	r := Resource{
		Name:      "cobra-viper",
		LocalPath: srcRoot,
		Path:      "cobra-viper",
	}

	txns, err := syncLocalResource(agentsD, KindSkill, r)
	if err != nil {
		t.Fatalf("syncLocalResource: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	link := filepath.Join(agentsD, "skills", "cobra-viper")
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("Lstat %s: %v", link, err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected symlink at skills/cobra-viper")
	}
	target, _ := os.Readlink(link)
	if target != filepath.Join(srcRoot, "cobra-viper") {
		t.Errorf("symlink target = %q, want %q", target, filepath.Join(srcRoot, "cobra-viper"))
	}
}

func TestSyncLocalResourceMirrorsToGeminiWhenAgentsSkillExists(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	srcRoot := t.TempDir()
	mkFile(t, srcRoot, "cobra-viper/SKILL.md", "skill instructions")

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/cobra-viper/SKILL.md", "existing skill")
	r := Resource{Name: "cobra-viper", LocalPath: srcRoot, Path: "cobra-viper"}

	if _, err := syncLocalResource(agentsDir, KindSkill, r); err == nil {
		t.Fatal("syncLocalResource succeeded despite the existing .agents skill directory")
	}

	geminiSkill := filepath.Join(home, ".gemini", "skills", "cobra-viper")
	fi, err := os.Lstat(geminiSkill)
	if err != nil {
		t.Fatalf("Lstat mirrored Gemini skill: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected a symlink at the mirrored Gemini skill path")
	}
}

func TestSyncResourceFromDirMirrorsGlobalSkillsToGemini(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "cobra-viper/SKILL.md", "skill instructions")

	r := Resource{Name: "cobra-viper", Path: "cobra-viper"}
	txns, err := syncResourceFromDir(filepath.Join(home, ".agents"), KindSkill, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	geminiSkill := filepath.Join(home, ".gemini", "skills", "cobra-viper", "SKILL.md")
	contents, err := os.ReadFile(geminiSkill)
	if err != nil {
		t.Fatalf("reading mirrored Gemini skill: %v", err)
	}
	if string(contents) != "skill instructions" {
		t.Errorf("Gemini skill contents = %q, want %q", contents, "skill instructions")
	}
}

func TestLocalResourceKind(t *testing.T) {
	dir := t.TempDir()

	// No marker → not a resource.
	if _, ok := localResourceKind(dir); ok {
		t.Error("expected no kind for empty directory")
	}

	// Add SKILL.md.
	mkFile(t, dir, "SKILL.md", "")
	kind, ok := localResourceKind(dir)
	if !ok {
		t.Fatal("expected KindSkill, got nothing")
	}
	if kind != KindSkill {
		t.Errorf("got %q, want KindSkill", kind)
	}
}

func TestSyncResourceFromDirDoesNotFollowSymlinkLeaf(t *testing.T) {
	agentsDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "prefs.md")
	originalContent := "SURVIVE: original sensitive user content"
	if err := os.WriteFile(outsideFile, []byte(originalContent), 0644); err != nil {
		t.Fatal(err)
	}

	memoriesDir := filepath.Join(agentsDir, "memories")
	if err := os.MkdirAll(memoriesDir, 0755); err != nil {
		t.Fatal(err)
	}

	destLink := filepath.Join(memoriesDir, "prefs")
	if err := os.Symlink(outsideFile, destLink); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}

	tmpDir := t.TempDir()
	newContent := "NEW: repo content"
	if err := os.WriteFile(filepath.Join(tmpDir, "prefs.md"), []byte(newContent), 0644); err != nil {
		t.Fatal(err)
	}

	r := Resource{Name: "prefs", Path: "prefs.md"}
	txns, err := syncResourceFromDir(agentsDir, KindMemory, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	gotOutside, err := os.ReadFile(outsideFile)
	if err != nil {
		t.Fatalf("reading outside file: %v", err)
	}
	if string(gotOutside) != originalContent {
		t.Fatalf("OUT-OF-ROOT WRITE OCCURRED! outside file was overwritten: got %q, want %q", string(gotOutside), originalContent)
	}

	destFi, err := os.Lstat(destLink)
	if err != nil {
		t.Fatalf("Lstat destLink: %v", err)
	}
	if destFi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("destLink is still a symlink; expected regular file replacement")
	}
	gotDest, err := os.ReadFile(destLink)
	if err != nil {
		t.Fatalf("reading dest: %v", err)
	}
	if string(gotDest) != newContent {
		t.Fatalf("dest content = %q, want %q", string(gotDest), newContent)
	}
}

func TestSyncResourceFromDirAllowsPathBeginningWithDots(t *testing.T) {
	agentsDir := t.TempDir()
	tmpDir := t.TempDir()

	// Legitimate directory inside repo whose name starts with .. (e.g. ..foo)
	dotDir := filepath.Join(tmpDir, "..foo")
	if err := os.MkdirAll(dotDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotDir, "SKILL.md"), []byte("skill instructions"), 0644); err != nil {
		t.Fatal(err)
	}

	r := Resource{Name: "valid-skill", Path: "..foo"}
	txns, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir failed for legitimate in-repo path %q: %v", r.Path, err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	dest := filepath.Join(agentsDir, "skills", "valid-skill", "SKILL.md")
	content, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("reading synced skill: %v", err)
	}
	if string(content) != "skill instructions" {
		t.Fatalf("synced content = %q, want %q", string(content), "skill instructions")
	}
}

func TestOpenOutputFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "out.txt")

	// 1. Create a regular file.
	f, err := openOutputFile(target)
	if err != nil {
		t.Fatalf("openOutputFile on new file: %v", err)
	}
	if _, err := f.WriteString("initial content"); err != nil {
		f.Close()
		t.Fatalf("writing to file: %v", err)
	}
	f.Close()

	// 2. Truncate existing file.
	f2, err := openOutputFile(target)
	if err != nil {
		t.Fatalf("openOutputFile on existing file: %v", err)
	}
	if _, err := f2.WriteString("replaced"); err != nil {
		f2.Close()
		t.Fatalf("writing to truncated file: %v", err)
	}
	f2.Close()

	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading file: %v", err)
	}
	if string(content) != "replaced" {
		t.Errorf("content = %q, want %q", string(content), "replaced")
	}

	// 3. On Unix, openOutputFile must refuse a symlinked leaf (O_NOFOLLOW).
	if runtime.GOOS != "windows" {
		outside := filepath.Join(dir, "outside.txt")
		if err := os.WriteFile(outside, []byte("sensitive"), 0644); err != nil {
			t.Fatal(err)
		}
		symlinkTarget := filepath.Join(dir, "link.txt")
		if err := os.Symlink(outside, symlinkTarget); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		fSym, err := openOutputFile(symlinkTarget)
		if err == nil {
			fSym.Close()
			t.Errorf("expected openOutputFile to fail on symlink leaf with O_NOFOLLOW on Unix, got nil")
		}
	}
}

func TestTransactionalUpdate_FailedCopySurvivesPreviousResource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/my-skill/SKILL.md", "v1 original content")

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "my-skill/SKILL.md", "v2 updated content")

	testCopyFileHook = func(src, dst string) error {
		return errors.New("injected copy error")
	}
	t.Cleanup(func() { testCopyFileHook = nil })

	r := Resource{Name: "my-skill", Path: "my-skill"}
	_, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err == nil {
		t.Fatal("expected syncResourceFromDir to fail with copy error, got nil")
	}
	if !strings.Contains(err.Error(), "injected copy error") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Original resource must remain intact
	content, err := os.ReadFile(filepath.Join(agentsDir, "skills", "my-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("reading skill after failed copy: %v", err)
	}
	if string(content) != "v1 original content" {
		t.Fatalf("content = %q, want %q", string(content), "v1 original content")
	}

	// Staging and backup paths must not remain
	staging := filepath.Join(agentsDir, "skills", "my-skill.sage-stage")
	if _, err := os.Lstat(staging); !os.IsNotExist(err) {
		t.Fatalf("staging directory %s still exists", staging)
	}
	backup := filepath.Join(agentsDir, "skills", "my-skill.sage-backup")
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup directory %s still exists", backup)
	}
}

func TestTransactionalUpdate_FailedSwapSurvivesPreviousResource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/my-skill/SKILL.md", "v1 original content")

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "my-skill/SKILL.md", "v2 updated content")

	testSwapHook = func(stage, dest string) error {
		return errors.New("injected swap error")
	}
	t.Cleanup(func() { testSwapHook = nil })

	r := Resource{Name: "my-skill", Path: "my-skill"}
	_, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err == nil {
		t.Fatal("expected syncResourceFromDir to fail with swap error, got nil")
	}
	if !strings.Contains(err.Error(), "injected swap error") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Original resource must remain intact
	content, err := os.ReadFile(filepath.Join(agentsDir, "skills", "my-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("reading skill after failed swap: %v", err)
	}
	if string(content) != "v1 original content" {
		t.Fatalf("content = %q, want %q", string(content), "v1 original content")
	}

	// Staging and backup paths must not remain
	staging := filepath.Join(agentsDir, "skills", "my-skill.sage-stage")
	if _, err := os.Lstat(staging); !os.IsNotExist(err) {
		t.Fatalf("staging directory %s still exists", staging)
	}
	backup := filepath.Join(agentsDir, "skills", "my-skill.sage-backup")
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup directory %s still exists", backup)
	}
}

func TestTransactionalUpdate_RollbackOnManifestSaveFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/my-skill/SKILL.md", "v1 original content")

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "my-skill/SKILL.md", "v2 updated content")

	r := Resource{Name: "my-skill", Path: "my-skill"}
	txns, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}

	// Simulate manifest save failure -> rollbackAll
	if err := rollbackAll(txns); err != nil {
		t.Fatalf("rollbackAll: %v", err)
	}

	// Original v1 must be restored
	content, err := os.ReadFile(filepath.Join(agentsDir, "skills", "my-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("reading skill after rollback: %v", err)
	}
	if string(content) != "v1 original content" {
		t.Fatalf("content = %q, want %q", string(content), "v1 original content")
	}

	// Backup and staging must be cleaned
	if _, err := os.Lstat(filepath.Join(agentsDir, "skills", "my-skill.sage-backup")); !os.IsNotExist(err) {
		t.Fatal("backup still exists after rollback")
	}
	if _, err := os.Lstat(filepath.Join(agentsDir, "skills", "my-skill.sage-stage")); !os.IsNotExist(err) {
		t.Fatal("stage still exists after rollback")
	}
}

func TestTransactionalUpdate_InterruptedActivationRecoveredOnNextRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	// Simulate an interrupted activation:
	// 1. dest was moved to backup
	// 2. stage was created
	// 3. dest is missing (process died between Rename(dest, backup) and Rename(stage, dest))
	mkFile(t, agentsDir, "skills/my-skill.sage-backup/SKILL.md", "v1 backup content")
	mkFile(t, agentsDir, "skills/my-skill.sage-stage/SKILL.md", "v2 staging content")

	dest := filepath.Join(agentsDir, "skills", "my-skill")
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("dest should not exist before recovery")
	}

	// Run recovery (runs on every sage command via rootCmd.PersistentPreRun)
	if err := recoverAbandonedInRoots(agentsDir); err != nil {
		t.Fatalf("recoverAbandonedInRoots: %v", err)
	}

	// dest should now exist with v1 content
	content, err := os.ReadFile(filepath.Join(dest, "SKILL.md"))
	if err != nil {
		t.Fatalf("reading recovered skill: %v", err)
	}
	if string(content) != "v1 backup content" {
		t.Fatalf("content = %q, want %q", string(content), "v1 backup content")
	}

	// Both .sage-backup and .sage-stage must be gone
	if _, err := os.Lstat(dest + ".sage-backup"); !os.IsNotExist(err) {
		t.Fatal("backup still exists after recovery")
	}
	if _, err := os.Lstat(dest + ".sage-stage"); !os.IsNotExist(err) {
		t.Fatal("stage still exists after recovery")
	}
}

func TestTransactionalUpdate_AbandonedBackupAndStagingCleanedOnNextRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	// Simulate process crash after activation but before commit:
	// dest exists with v2, but backup still exists with v1, and staging leftover exists.
	dest := filepath.Join(agentsDir, "skills", "my-skill")
	mkFile(t, agentsDir, "skills/my-skill/SKILL.md", "v2 activated content")
	mkFile(t, agentsDir, "skills/my-skill.sage-backup/SKILL.md", "v1 backup content")
	mkFile(t, agentsDir, "skills/my-skill.sage-stage/SKILL.md", "v2 staging leftover")

	if err := recoverAbandonedInRoots(agentsDir); err != nil {
		t.Fatalf("recoverAbandonedInRoots: %v", err)
	}

	// dest should retain v2
	content, err := os.ReadFile(filepath.Join(dest, "SKILL.md"))
	if err != nil {
		t.Fatalf("reading skill: %v", err)
	}
	if string(content) != "v2 activated content" {
		t.Fatalf("content = %q, want %q", string(content), "v2 activated content")
	}

	// Backup and staging must be cleaned
	if _, err := os.Lstat(dest + ".sage-backup"); !os.IsNotExist(err) {
		t.Fatal("backup still exists after cleanup")
	}
	if _, err := os.Lstat(dest + ".sage-stage"); !os.IsNotExist(err) {
		t.Fatal("stage still exists after cleanup")
	}
}

func TestConflictPolicy_ExistingDirectoryUpdatedTransactionally(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/my-skill/SKILL.md", "v1 content")
	mkFile(t, agentsDir, "skills/my-skill/old-file.txt", "obsolete file")

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "my-skill/SKILL.md", "v2 content")
	mkFile(t, tmpDir, "my-skill/new-file.txt", "fresh file")

	r := Resource{Name: "my-skill", Path: "my-skill"}
	txns, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	dest := filepath.Join(agentsDir, "skills", "my-skill")
	skillContent, err := os.ReadFile(filepath.Join(dest, "SKILL.md"))
	if err != nil {
		t.Fatalf("reading SKILL.md: %v", err)
	}
	if string(skillContent) != "v2 content" {
		t.Fatalf("SKILL.md = %q, want %q", string(skillContent), "v2 content")
	}
	if _, err := os.Lstat(filepath.Join(dest, "new-file.txt")); err != nil {
		t.Fatal("new-file.txt missing after update")
	}
	if _, err := os.Lstat(filepath.Join(dest, "old-file.txt")); !os.IsNotExist(err) {
		t.Fatal("old-file.txt should have been replaced, but still exists")
	}
}

func TestConflictPolicy_TypeMismatchReturnsError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")

	// Case 1: Destination exists as file, incoming is directory
	mkFile(t, agentsDir, "skills/conflict-item", "i am a file")
	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "conflict-item/SKILL.md", "i am a directory")

	rDir := Resource{Name: "conflict-item", Path: "conflict-item"}
	_, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, rDir)
	if err == nil {
		t.Fatal("expected error when destination is file and incoming is directory")
	}
	if !strings.Contains(err.Error(), "already exists as a file, but incoming resource is a directory") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Case 2: Destination exists as directory, incoming is file
	mkFile(t, agentsDir, "memories/conflict-mem/sub.txt", "inside dir")
	mkFile(t, tmpDir, "conflict-mem", "incoming single file")

	rFile := Resource{Name: "conflict-mem", Path: "conflict-mem"}
	_, err = syncResourceFromDir(agentsDir, KindMemory, tmpDir, rFile)
	if err == nil {
		t.Fatal("expected error when destination is directory and incoming is file")
	}
	if !strings.Contains(err.Error(), "already exists as a directory, but incoming resource is a file") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestConflictPolicy_SymlinkRestoredOnRollback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.md")
	if err := os.WriteFile(outsideFile, []byte("outside target"), 0644); err != nil {
		t.Fatal(err)
	}

	memoriesDir := filepath.Join(agentsDir, "memories")
	if err := os.MkdirAll(memoriesDir, 0755); err != nil {
		t.Fatal(err)
	}
	destLink := filepath.Join(memoriesDir, "link-mem")
	if err := os.Symlink(outsideFile, destLink); err != nil {
		t.Skipf("symlink creation not supported: %v", err)
	}

	tmpDir := t.TempDir()
	mkFile(t, tmpDir, "link-mem.md", "new memory content")

	testSwapHook = func(stage, dest string) error {
		return errors.New("injected swap error")
	}
	t.Cleanup(func() { testSwapHook = nil })

	r := Resource{Name: "link-mem", Path: "link-mem.md"}
	_, err := syncResourceFromDir(agentsDir, KindMemory, tmpDir, r)
	if err == nil {
		t.Fatal("expected syncResourceFromDir to fail on injected swap error")
	}

	// Symlink must be restored and pointing to outsideFile
	fi, err := os.Lstat(destLink)
	if err != nil {
		t.Fatalf("Lstat destLink after rollback: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected destLink to be restored as a symlink")
	}
	target, err := os.Readlink(destLink)
	if err != nil {
		t.Fatal(err)
	}
	if target != outsideFile {
		t.Fatalf("symlink target = %q, want %q", target, outsideFile)
	}
	// Outside file content must be untouched
	outsideContent, err := os.ReadFile(outsideFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(outsideContent) != "outside target" {
		t.Fatalf("outside content changed: %q", string(outsideContent))
	}
}

func TestConflictPolicy_SyncLocalResourceRefusesRealDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	mkFile(t, agentsDir, "skills/existing-real/SKILL.md", "real dir content")

	srcDir := t.TempDir()
	mkFile(t, srcDir, "existing-real/SKILL.md", "local source")

	r := Resource{Name: "existing-real", LocalPath: srcDir, Path: "existing-real"}
	_, err := syncLocalResource(agentsDir, KindSkill, r)
	if err == nil {
		t.Fatal("expected syncLocalResource to refuse overwriting real directory")
	}
	if !strings.Contains(err.Error(), "already exists as a real file/directory") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestConflictPolicy_SyncLocalResourceReplacesSymlinkTransactionally(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	src1 := t.TempDir()
	mkFile(t, src1, "item/SKILL.md", "src 1")
	src2 := t.TempDir()
	mkFile(t, src2, "item/SKILL.md", "src 2")

	r1 := Resource{Name: "item", LocalPath: src1, Path: "item"}
	txns1, err := syncLocalResource(agentsDir, KindSkill, r1)
	if err != nil {
		t.Fatalf("first syncLocalResource: %v", err)
	}
	if err := commitAll(txns1); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	destLink := filepath.Join(agentsDir, "skills", "item")
	target1, _ := os.Readlink(destLink)
	if target1 != filepath.Join(src1, "item") {
		t.Fatalf("target = %q, want %q", target1, filepath.Join(src1, "item"))
	}

	// Second link replaces symlink transactionally
	r2 := Resource{Name: "item", LocalPath: src2, Path: "item"}
	txns2, err := syncLocalResource(agentsDir, KindSkill, r2)
	if err != nil {
		t.Fatalf("second syncLocalResource: %v", err)
	}
	backup := destLink + ".sage-backup"
	if _, err := os.Lstat(backup); err != nil {
		t.Fatalf("expected backup symlink to exist before commit: %v", err)
	}
	if err := commitAll(txns2); err != nil {
		t.Fatalf("commitAll: %v", err)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatal("backup still exists after commit")
	}

	target2, _ := os.Readlink(destLink)
	if target2 != filepath.Join(src2, "item") {
		t.Fatalf("target = %q, want %q", target2, filepath.Join(src2, "item"))
	}
}
