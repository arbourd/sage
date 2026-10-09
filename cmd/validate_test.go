package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// writeSkillDir creates a skill directory named dirName under root and writes
// its SKILL.md, returning the directory path.
func writeSkillDir(t *testing.T, root, dirName, manifest string) string {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestValidateSkill covers each per-skill check from the Agent Skills
// essentials, one failure per case, plus the passing shapes. Reasons are
// matched as substrings of the joined report so the exact wording can evolve.
func TestValidateSkill(t *testing.T) {
	tests := []struct {
		name    string
		dirName string
		content string
		wantOK  bool
		want    []string
	}{
		{
			name:    "minimal valid skill",
			dirName: "alpha",
			content: "---\nname: alpha\ndescription: does a thing\n---\nbody\n",
			wantOK:  true,
		},
		{
			name:    "allowed-tools quoted string is fine",
			dirName: "beta",
			content: "---\nname: beta\ndescription: does a thing\nallowed-tools: \"Read, Grep\"\n---\nbody\n",
			wantOK:  true,
		},
		{
			name:    "allowed-tools bare scalar is fine",
			dirName: "gamma",
			content: "---\nname: gamma\ndescription: does a thing\nallowed-tools: Read Grep\n---\nbody\n",
			wantOK:  true,
		},
		{
			name:    "missing name",
			dirName: "alpha",
			content: "---\ndescription: no name key here\n---\nbody\n",
			want:    []string{"missing required key: name"},
		},
		{
			name:    "empty name",
			dirName: "alpha",
			content: "---\nname: \"\"\ndescription: empty name\n---\nbody\n",
			want:    []string{"missing required key: name"},
		},
		{
			name:    "missing description",
			dirName: "alpha",
			content: "---\nname: alpha\n---\nbody\n",
			want:    []string{"missing required key: description"},
		},
		{
			name:    "name does not match directory",
			dirName: "alpha",
			content: "---\nname: beta\ndescription: mismatched name\n---\nbody\n",
			want:    []string{`name "beta" does not match directory "alpha"`},
		},
		{
			// A leading space is a legal directory name on every supported OS
			// and a validateResourceName rejection, so the naming-rule reason
			// fires on its own: the name still matches its directory.
			name:    "invalid name fails the naming rule",
			dirName: " leading-space",
			content: "---\nname: \" leading-space\"\ndescription: whitespace name\n---\nbody\n",
			want:    []string{"leading or trailing whitespace"},
		},
		{
			name:    "allowed-tools block list",
			dirName: "alpha",
			content: "---\nname: alpha\ndescription: tools as a list\nallowed-tools:\n  - Read\n  - Grep\n---\nbody\n",
			want:    []string{"allowed-tools must be a string, not a list"},
		},
		{
			name:    "allowed-tools flow list",
			dirName: "alpha",
			content: "---\nname: alpha\ndescription: tools as a flow list\nallowed-tools: [Read, Grep]\n---\nbody\n",
			want:    []string{"allowed-tools must be a string, not a list"},
		},
		{
			name:    "missing frontmatter delimiters",
			dirName: "alpha",
			content: "no frontmatter at all\n",
			want:    []string{"missing YAML frontmatter"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeSkillDir(t, t.TempDir(), tt.dirName, tt.content)
			reasons := validateSkill(dir)
			joined := strings.Join(reasons, "; ")
			if tt.wantOK {
				if len(reasons) != 0 {
					t.Fatalf("validateSkill = %q, want no failures", joined)
				}
				return
			}
			if len(reasons) == 0 {
				t.Fatalf("validateSkill passed, want reasons containing %q", tt.want)
			}
			for _, want := range tt.want {
				if !strings.Contains(joined, want) {
					t.Errorf("reasons %q do not contain %q", joined, want)
				}
			}
		})
	}
}

// hashTree digests every path under root — directories by name/type only,
// files by content and mtime — so two equal digests mean the validation run
// created, deleted, or rewrote nothing. Directory mtimes are deliberately
// excluded: NTFS updates them lazily after a child is created, so they are
// volatile and do not reflect a write by the code under test.
func hashTree(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			lines = append(lines, fmt.Sprintf("dir  %s", filepath.ToSlash(rel)))
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		lines = append(lines, fmt.Sprintf("file %s %d %s", filepath.ToSlash(rel), info.ModTime().UnixNano(), hex.EncodeToString(sum[:])))
		return nil
	})
	if err != nil {
		t.Fatalf("hashing %s: %v", root, err)
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, line := range lines {
		io.WriteString(h, line)
		io.WriteString(h, "\n")
	}
	return hex.EncodeToString(h.Sum(nil))
}

// TestRunValidatePassesAllNestedSkills checks that every skill under a
// directory is validated, not just the first, including nested layouts.
func TestRunValidatePassesAllNestedSkills(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "alpha", "---\nname: alpha\ndescription: first\n---\n")
	writeSkillDir(t, filepath.Join(root, "group"), "beta", "---\nname: beta\ndescription: second\n---\n")

	var err error
	out := captureStdout(t, func() { err = runValidate(root) })
	if err != nil {
		t.Fatalf("runValidate on all-valid tree: %v", err)
	}
	for _, want := range []string{"ok alpha\n", "ok beta\n", "2 passed, 0 failed\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q does not contain %q", out, want)
		}
	}
}

// TestRunValidateReportsEveryFailureAndExitsNonZero checks the aggregate
// verdict: a tree with one valid and one invalid skill fails, and the failing
// skill's line carries its reason.
func TestRunValidateReportsEveryFailureAndExitsNonZero(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "good", "---\nname: good\ndescription: fine\n---\n")
	writeSkillDir(t, root, "bad", "---\nname: different\ndescription: name does not match the directory\n---\n")

	var err error
	out := captureStdout(t, func() { err = runValidate(root) })
	if err == nil {
		t.Fatal("runValidate on a tree with a bad skill: got nil, want an error")
	}
	if !strings.Contains(out, "ok good\n") {
		t.Errorf("output %q is missing the passing skill", out)
	}
	if !strings.Contains(out, "FAIL bad: ") || !strings.Contains(out, "does not match directory") {
		t.Errorf("output %q is missing the failing skill's reason", out)
	}
	if !strings.Contains(out, "1 passed, 1 failed\n") {
		t.Errorf("output %q is missing the trailer", out)
	}
}

// TestRunValidateNoSkillsFound checks the empty-discovery report and its
// non-zero exit.
func TestRunValidateNoSkillsFound(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "readme.md"), []byte("nothing here"), 0644); err != nil {
		t.Fatal(err)
	}

	err := runValidate(root)
	if err == nil {
		t.Fatal("runValidate on a tree with no skills: got nil, want an error")
	}
	if !strings.Contains(err.Error(), "no skills found under "+root) {
		t.Errorf("error %q does not name the directory", err)
	}
}

// TestRunValidatePrunesScaffoldDirs pins that validation reuses the same
// discovery pruning as `sage add`: a skill under a scaffold directory is not a
// skill, so a tree containing only that reports no skills.
func TestRunValidatePrunesScaffoldDirs(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, filepath.Join(root, "templates"), "scaffold", "---\nname: scaffold\ndescription: not a real skill\n---\n")

	err := runValidate(root)
	if err == nil || !strings.Contains(err.Error(), "no skills found under") {
		t.Fatalf("runValidate = %v, want a no-skills error", err)
	}
}

// TestRunValidateWritesNothing is the read-only guarantee: validating leaves
// every file byte-for-byte and mtime-for-mtime identical, leaves the set of
// directories unchanged, and creates no manifest anywhere. Directory mtimes
// are not compared (see hashTree) because they are volatile on NTFS.
func TestRunValidateWritesNothing(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "alpha", "---\nname: alpha\ndescription: fine\n---\nbody\n")
	writeSkillDir(t, root, "bad", "---\nname: bad\ndescription: bad\nallowed-tools:\n  - Read\n---\nbody\n")

	before := hashTree(t, root)
	_ = runValidate(root) // fails (bad skill) but must still write nothing
	after := hashTree(t, root)
	if before != after {
		t.Errorf("validation mutated the input tree:\n%s -> %s", before, after)
	}

	parent := filepath.Dir(root)
	for _, dir := range []string{root, parent} {
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && d.Name() == "sage.yaml" {
				t.Errorf("validation created a manifest at %s", path)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestValidateCommandShape checks the command is registered and requires
// exactly one directory argument.
func TestValidateCommandShape(t *testing.T) {
	if validateCmd.Args == nil {
		t.Fatal("validate has no Args validator")
	}
	if err := validateCmd.Args(validateCmd, []string{}); err == nil {
		t.Error("validate accepted zero arguments, want an error")
	}
	if err := validateCmd.Args(validateCmd, []string{"a", "b"}); err == nil {
		t.Error("validate accepted two arguments, want an error")
	}
	if err := validateCmd.Args(validateCmd, []string{"a"}); err != nil {
		t.Errorf("validate rejected one argument: %v", err)
	}
	found := false
	for _, c := range rootCmd.Commands() {
		if c == validateCmd {
			found = true
		}
	}
	if !found {
		t.Error("validate command is not registered with the root command")
	}
	if !strings.HasPrefix(validateCmd.Use, "validate ") {
		t.Errorf("validate Use = %q, want it to name a directory argument", validateCmd.Use)
	}
}
