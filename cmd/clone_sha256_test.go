package cmd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sha256Fixture builds a SHA-256 repository with the system git. main holds
// "demo-old" at commit old (tag v1.0.0), then "demo-new" (tag v1.2.0).
func sha256Fixture(t *testing.T) (src, old string) {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("system git not available: cannot build a SHA-256 fixture")
	}
	src = t.TempDir()
	if out, err := exec.Command(gitBin, "init", "--quiet", "--object-format=sha256", "--initial-branch=main", src).CombinedOutput(); err != nil {
		t.Skipf("git cannot create SHA-256 repositories: %v\n%s", err, out)
	}
	// Fixed identity and no signing, whatever the developer's git config says.
	cfg := []string{"-c", "user.name=tester", "-c", "user.email=tester@example.com", "-c", "commit.gpgSign=false", "-c", "tag.gpgSign=false"}
	commit := func(content, tag string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: "+content+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitCmd(t, src, gitBin, "add", "SKILL.md")
		runGitCmd(t, src, gitBin, append(cfg, "commit", "--quiet", "-m", content)...)
		runGitCmd(t, src, gitBin, append(cfg, "tag", tag)...)
		return strings.TrimSpace(runGitCmd(t, src, gitBin, "rev-parse", "HEAD"))
	}
	old = commit("demo-old", "v1.0.0")
	commit("demo-new", "v1.2.0")
	if !isSHA256Hex(old) {
		t.Fatalf("fixture commit = %q, want a 64-hex SHA-256 ID", old)
	}
	return src, old
}

// TestCloneRepoSHA256 clones a SHA-256 repository by default branch, branch,
// tag, and pinned 64-hex commit. go-git v5 alone fails all four with
// "no space after hash".
func TestCloneRepoSHA256(t *testing.T) {
	src, old := sha256Fixture(t)
	for _, tc := range []struct{ ref, want string }{
		{"", "demo-new"},
		{"main", "demo-new"},
		{"v1.0.0", "demo-old"},
		{old, "demo-old"},
		{strings.ToUpper(old), "demo-old"},
	} {
		dir, err := cloneRepo(src, tc.ref)
		if err != nil {
			t.Fatalf("cloneRepo(%q): %v", tc.ref, err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), tc.want) {
			t.Errorf("cloneRepo(%q) content = %q, want %s", tc.ref, data, tc.want)
		}
	}
}

func TestCloneRepoSHA256MissingRef(t *testing.T) {
	src, _ := sha256Fixture(t)
	for _, ref := range []string{"no-such-branch", strings.Repeat("a", 64)} {
		_, err := cloneRepo(src, ref)
		if err == nil {
			t.Fatalf("cloneRepo(%q) succeeded, want not found", ref)
		}
		if exitErr, ok := errors.AsType[*ExitError](err); !ok || exitErr.ExitCode != ExitNotFound {
			t.Errorf("cloneRepo(%q) = %v, want a not-found ExitError", ref, err)
		}
	}
}

func TestCloneRepoSHA256WithoutGitCLI(t *testing.T) {
	src, _ := sha256Fixture(t)
	prev := gitLookPath
	gitLookPath = func() (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { gitLookPath = prev })

	_, err := cloneRepo(src, "")
	if err == nil || !strings.Contains(err.Error(), "SHA-256 repositories need git on PATH") {
		t.Fatalf("cloneRepo without git = %v, want the git-on-PATH hint", err)
	}
}

func TestResolveLatestTagSHA256(t *testing.T) {
	src, _ := sha256Fixture(t)
	got, err := resolveLatestTag(src)
	if err != nil {
		t.Fatalf("resolveLatestTag: %v", err)
	}
	if got != "v1.2.0" {
		t.Errorf("resolveLatestTag = %q, want v1.2.0", got)
	}
}

// TestCloneSHA256CommitHardensGitConfig proves every step of a pinned-commit
// clone runs with the same hardened config as the other system-git clones.
func TestCloneSHA256CommitHardensGitConfig(t *testing.T) {
	isolatedTmpDir(t)
	gitBin, audit := sparseStepStub(t, "")
	useGitStub(t, gitBin)

	dir, err := cloneSHA256CommitWithGitCLI(context.Background(), "https://example.invalid/repo.git", strings.Repeat("a", 64))
	if err != nil {
		t.Fatalf("cloneSHA256CommitWithGitCLI: %v", err)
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
	wantPrefix := strings.Join(gitHardenedConfigArgs, " ") + " "
	for i, line := range lines {
		if !strings.HasPrefix(line, wantPrefix) {
			t.Errorf("step %d does not pin the hardened git config: %s", i+1, line)
		}
	}
}
