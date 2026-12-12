package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(manifest), 0644); err != nil {
		t.Fatalf("WriteFile SKILL.md: %v", err)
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
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			lines = append(lines, fmt.Sprintf("dir  %s", filepath.ToSlash(rel)))
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		sum := h.Sum(nil)
		lines = append(lines, fmt.Sprintf("file %s %d %s", filepath.ToSlash(rel), info.ModTime().UnixNano(), hex.EncodeToString(sum[:])))
		return nil
	})
	if err != nil {
		t.Fatalf("hashTree: %v", err)
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, l := range lines {
		_, _ = fmt.Fprintln(h, l)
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
	for _, want := range []string{"ok alpha", "ok beta", "2 passed, 0 failed"} {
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
	if !strings.Contains(out, "ok good") {
		t.Errorf("output %q is missing the passing skill", out)
	}
	if !strings.Contains(out, "FAIL bad: ") || !strings.Contains(out, "does not match directory") {
		t.Errorf("output %q is missing the failing skill's reason", out)
	}
	if !strings.Contains(out, "1 passed, 1 failed") {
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

func TestValidateJSONEmitsMachineReadableReport(t *testing.T) {
	root := t.TempDir()
	writeSkillDir(t, root, "alpha", "---\nname: alpha\ndescription: does a thing\n---\n")
	writeSkillDir(t, root, "bad", "---\nname: bad\ndescription: bad\nallowed-tools:\n  - Read\n---\n")
	var out string
	var runErr error
	_ = captureValidateStderr(t, func() {
		out = captureStdout(t, func() {
			runErr = runValidateWithJSON(root, true)
		})
	})
	if runErr == nil {
		t.Fatal("validate with a failing skill: want non-nil error")
	}
	var doc validateJSONOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &doc); err != nil {
		t.Fatalf("validate --json invalid JSON: %v\n%s", err, out)
	}
	if doc.Summary.Passed != 1 || doc.Summary.Failed != 1 || doc.Summary.Total != 2 {
		t.Fatalf("summary = %+v, want passed=1 failed=1 total=2", doc.Summary)
	}
	if len(doc.Results) != 2 {
		t.Fatalf("results len = %d, want 2", len(doc.Results))
	}
	if doc.Error != "" {
		t.Errorf("unexpected error field on success path: %q", doc.Error)
	}
	for _, r := range doc.Results {
		if r.Name == "alpha" {
			if !r.OK || len(r.Reasons) != 0 {
				t.Errorf("alpha entry = %+v, want ok=true no reasons", r)
			}
		}
		if r.Name == "bad" {
			if r.OK || len(r.Reasons) == 0 {
				t.Errorf("bad entry = %+v, want ok=false with reasons", r)
			}
		}
	}
}

func captureValidateStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = w
	fn()
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	return buf.String()
}

// TestValidateCommandShape checks the command is registered and allows zero
// or one directory argument (bare `sage validate` infers the current dir).
func TestValidateCommandShape(t *testing.T) {
	root := NewRootCmd()
	validateCmd, _, err := root.Find([]string{"validate"})
	if err != nil || validateCmd == nil || validateCmd == root {
		t.Fatalf("validate command is not registered with the root command: %v", err)
	}
	if validateCmd.Args == nil {
		t.Fatal("validate has no Args validator")
	}
	if err := validateCmd.Args(validateCmd, []string{}); err != nil {
		t.Errorf("validate rejected zero arguments: %v", err)
	}
	if err := validateCmd.Args(validateCmd, []string{"a", "b"}); err == nil {
		t.Error("validate accepted two arguments, want an error")
	}
	if err := validateCmd.Args(validateCmd, []string{"a"}); err != nil {
		t.Errorf("validate rejected one argument: %v", err)
	}
	if !strings.HasPrefix(validateCmd.Use, "validate ") {
		t.Errorf("validate Use = %q, want it to name a directory argument", validateCmd.Use)
	}
}

// TestValidateRedactsMalformedCredentialPaths pins the residue the final review
// found: os.Stat echoes the (filepath-cleaned) argument, collapsing "//" to "/"
// and carrying the token query, and that text reached both the human error line
// and the --json envelope.
func TestValidateRedactsMalformedCredentialPaths(t *testing.T) {
	const secret = "supersecret_validate_pass_321"
	const token = "supersecret_validate_token_654"
	dirArgs := []string{
		"https://user:" + secret + "@example.invalid/skills?token=" + token,
		"https:/user:" + secret + "@example.invalid/skills?token=" + token,
		"user:" + secret + "@example.invalid/skills",
	}
	for _, arg := range dirArgs {
		for _, asJSON := range []bool{false, true} {
			cliArgs := []string{"validate", arg}
			if asJSON {
				cliArgs = append(cliArgs, "--json")
			}
			stdout, stderr, code := runCLIWithStdin(t, "", cliArgs...)
			if code == ExitOK {
				t.Fatalf("validate %q (json=%v) exit = 0, want a failure", arg, asJSON)
			}
			got := stdout + stderr
			for name, leaked := range map[string]string{"password": secret, "token": token} {
				if strings.Contains(got, leaked) {
					t.Errorf("validate %q (json=%v) leaked the %s:\nstdout:\n%s\nstderr:\n%s", arg, asJSON, name, stdout, stderr)
				}
			}
			if !strings.Contains(stderr, "example.invalid") {
				t.Errorf("validate %q (json=%v) dropped the redacted host, got stderr:\n%s", arg, asJSON, stderr)
			}
			if asJSON && !strings.Contains(stderr, `"code"`) {
				t.Errorf("validate %q should emit the JSON envelope on stderr, got:\n%s", arg, stderr)
			}
		}
	}
}
