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
