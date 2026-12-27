//go:build unix

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestEnsureOMPSkillsLinkRefusesCrossDeviceMigration(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target-skills")
	ompSkills := filepath.Join(dir, "omp-skills")
	mine := filepath.Join(ompSkills, "mine")
	gitDir := filepath.Join(mine, ".git")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const wantSkill = "---\nname: mine\n---\n"
	const wantHead = "ref: refs/heads/work\n"
	if err := os.WriteFile(filepath.Join(mine, "SKILL.md"), []byte(wantSkill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte(wantHead), 0o644); err != nil {
		t.Fatal(err)
	}

	orig := ompMigrateRenameFn
	ompMigrateRenameFn = func(src, dst string) error {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { ompMigrateRenameFn = orig })

	if err := ensureOMPSkillsLink(target, ompSkills); err == nil {
		t.Fatal("expected error refusing cross-device migration, got nil")
	}
	if got, err := os.ReadFile(filepath.Join(mine, "SKILL.md")); err != nil || string(got) != wantSkill {
		t.Fatalf("ompSkills/mine/SKILL.md lost or altered: got=%q err=%v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err != nil || string(got) != wantHead {
		t.Fatalf("ompSkills/mine/.git/HEAD lost or altered: got=%q err=%v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "mine")); !os.IsNotExist(err) {
		t.Fatalf("expected target/mine not to exist after refused cross-device migration (err=%v)", err)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", target, err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".sage-stage") {
			t.Fatalf("unexpected staging entry left under target: %s", e.Name())
		}
	}
	fi, err := os.Lstat(ompSkills)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", ompSkills, err)
	}
	if !fi.IsDir() || isLinkOrJunction(fi) {
		t.Fatalf("expected ompSkills to remain a real directory (isDir=%v, isLink=%v)", fi.IsDir(), isLinkOrJunction(fi))
	}
}
