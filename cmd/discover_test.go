package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A repo that is both a sage source and a profile target holds
// .agents/commands/*.md symlinks back into the agents dir. Those are sage's
// own output, not commands the repo authors.
func TestFindCommandsSkipsMaterializedSymlinks(t *testing.T) {
	agents := t.TempDir()
	repo := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(agents, "commands"), 0o755))
	must(os.WriteFile(filepath.Join(agents, "commands", "kaizen.md"), []byte("x"), 0o644))
	must(os.MkdirAll(filepath.Join(repo, ".agents", "commands"), 0o755))
	must(os.Symlink(filepath.Join(agents, "commands", "kaizen.md"), filepath.Join(repo, ".agents", "commands", "kaizen.md")))
	must(os.MkdirAll(filepath.Join(repo, "commands"), 0o755))
	must(os.WriteFile(filepath.Join(repo, "commands", "real.md"), []byte("y"), 0o644))
	must(os.Symlink("real.md", filepath.Join(repo, "commands", "alias.md"))) // in-repo link stays

	got, err := findCommands(repo)
	must(err)
	slices.Sort(got)
	want := []string{"commands/alias.md", "commands/real.md"}
	if !slices.Equal(got, want) {
		t.Fatalf("findCommands = %q, want %q", got, want)
	}
}

// A source tree can hold ordinary resources plus command symlinks that point
// out of it (sage's own `profile use` output). detectKinds must adopt the
// authored files and decline the out-of-tree links; an in-tree link stays.
func TestDetectKindsDeclinesOutsideCommandSymlinks(t *testing.T) {
	repo := t.TempDir()
	mkFile(t, repo, "skills/go/SKILL.md", "")
	mkFile(t, repo, "commands/real.md", "x")
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "commands", "outside.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.md", filepath.Join(repo, "commands", "alias.md")); err != nil {
		t.Fatal(err)
	}

	found, err := detectKinds(repo)
	if err != nil {
		t.Fatalf("detectKinds: %v", err)
	}
	if got := sortedStrings(found[KindSkill]); len(got) != 1 || got[0] != "skills/go" {
		t.Errorf("skills = %v, want [skills/go]", got)
	}
	want := []string{"commands/alias.md", "commands/real.md"}
	if got := sortedStrings(found[KindCommand]); !slices.Equal(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

// The Windows journal case: the walk root does not resolve (a junction crossing
// volumes makes filepath.EvalSymlinks answer ERROR_PATH_NOT_FOUND) while
// filepath.WalkDir traverses the same tree fine. The scan must still return the
// authored resources and decline every symlink, since no root could be resolved
// to approve one against.
func TestDetectKindsUnresolvableRootStillScans(t *testing.T) {
	repo := t.TempDir()
	mkFile(t, repo, "skills/go/SKILL.md", "")
	mkFile(t, repo, "commands/real.md", "x")
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "commands", "outside.md")); err != nil {
		t.Fatal(err)
	}
	// In-tree relative link, still declined: without a resolved root the guard
	// cannot prove the target stays inside the tree it walked.
	if err := os.Symlink("real.md", filepath.Join(repo, "commands", "alias.md")); err != nil {
		t.Fatal(err)
	}

	unresolvable := func(root string) (string, bool) { return root, false }
	found, err := detectKindsWithResolver(repo, unresolvable)
	if err != nil {
		t.Fatalf("detectKindsWithResolver: %v", err)
	}
	if got := sortedStrings(found[KindSkill]); len(got) != 1 || got[0] != "skills/go" {
		t.Errorf("skills = %v, want [skills/go]", got)
	}
	want := []string{"commands/real.md"}
	if got := sortedStrings(found[KindCommand]); !slices.Equal(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

// A dangling symlink inside the tree must not abort the scan.
func TestDetectKindsAndFindCommandsTolerateDanglingSymlinks(t *testing.T) {
	repo := t.TempDir()
	mkFile(t, repo, "skills/go/SKILL.md", "")
	mkFile(t, repo, "commands/real.md", "x")
	if err := os.Symlink("missing.md", filepath.Join(repo, "commands", "broken.md")); err != nil {
		t.Fatal(err)
	}

	found, err := detectKinds(repo)
	if err != nil {
		t.Fatalf("detectKinds: %v", err)
	}
	if got := sortedStrings(found[KindSkill]); len(got) != 1 || got[0] != "skills/go" {
		t.Errorf("skills = %v, want [skills/go]", got)
	}
	if got := sortedStrings(found[KindCommand]); len(got) != 1 || got[0] != "commands/real.md" {
		t.Errorf("commands = %v, want [commands/real.md]", got)
	}

	commands, err := findCommands(repo)
	if err != nil {
		t.Fatalf("findCommands: %v", err)
	}
	if got := sortedStrings(commands); len(got) != 1 || got[0] != "commands/real.md" {
		t.Errorf("findCommands = %v, want [commands/real.md]", got)
	}
}
