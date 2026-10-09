# Skill Manifest Repair Implementation Plan

> This plan was carried out as written. The checkboxes below are the record of
> that work, kept alongside the design for anyone revisiting the behavior.

**Goal:** Automatically repair invalid skill manifest `name:` values during `sage add` and `sage sync` without mutating upstream skill sources.

**Architecture:** Add a shared skill-manifest helper that validates, sanitizes, and rewrites `SKILL.md` frontmatter. Remote skills keep the current copy-based install flow and get patched in the installed copy; local skills keep symlinks when valid and switch to a mirrored installed directory only when the manifest `name:` must be repaired.

**Tech Stack:** Go, Cobra CLI, go-git, standard library file I/O, Go testing

---

## File Map

- Create: `cmd/skill_manifest.go` — validation, sanitization, frontmatter rewrite, and installed-skill repair helpers.
- Create: `cmd/skill_manifest_test.go` — focused tests for manifest parsing/rewriting plus remote/local install behavior.
- Modify: `cmd/clone.go` — hook repair into remote copy flow and local link-vs-mirror flow.
- Modify: `README.md` — document that invalid local skill manifests are mirrored and repaired on sync instead of live-symlinked.

## Baseline Note

`go test ./...` is already failing on Windows in `TestIsLocalPath` and `TestExpandPath`. For this feature, use the targeted `go test ./cmd -run ...` commands below so you can verify the manifest-repair work without getting blocked by unrelated path-test failures.

### Task 1: Add skill manifest validation and rewrite helpers

**Files:**
- Create: `cmd/skill_manifest.go`
- Create: `cmd/skill_manifest_test.go`
- Test: `cmd/skill_manifest_test.go`

- [ ] **Step 1: Write the failing tests**

```go
package cmd

import "testing"

func TestSanitizeSkillManifestName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{name: "valid stays unchanged", input: "design-system", want: "design-system", ok: true},
		{name: "colon becomes dash", input: "ckm:design", want: "ckm-design", ok: true},
		{name: "multiple invalid characters collapse", input: "react:/components", want: "react-components", ok: true},
		{name: "all invalid becomes empty", input: ":::", want: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := sanitizeSkillManifestName(tt.input)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("sanitizeSkillManifestName(%q) = (%q, %v), want (%q, %v)", tt.input, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestRewriteSkillManifestName(t *testing.T) {
	input := "---\nname: ckm:design\nmetadata:\n  author: claudekit\n---\n\n# Design\n"
	got, repair, err := rewriteSkillManifestName([]byte(input))
	if err != nil {
		t.Fatalf("rewriteSkillManifestName: %v", err)
	}
	if !repair.Applied {
		t.Fatal("expected repair to be applied")
	}
	if repair.OriginalName != "ckm:design" || repair.SanitizedName != "ckm-design" {
		t.Fatalf("unexpected repair: %#v", repair)
	}
	want := "---\nname: ckm-design\nmetadata:\n  author: claudekit\n---\n\n# Design\n"
	if string(got) != want {
		t.Fatalf("rewritten manifest = %q, want %q", string(got), want)
	}
}
```

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./cmd -run "Test(SanitizeSkillManifestName|RewriteSkillManifestName)$" -count=1`

Expected: FAIL with undefined errors for `sanitizeSkillManifestName` and `rewriteSkillManifestName`.

- [ ] **Step 3: Write the minimal implementation**

```go
package cmd

import (
	"fmt"
	"regexp"
	"strings"
)

var invalidSkillNameChars = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)
var repeatedSeparators = regexp.MustCompile(`[- ]{2,}`)

type skillManifestRepair struct {
	Applied       bool
	OriginalName  string
	SanitizedName string
}

func sanitizeSkillManifestName(name string) (string, bool) {
	s := invalidSkillNameChars.ReplaceAllString(name, "-")
	s = repeatedSeparators.ReplaceAllString(s, "-")
	s = strings.Trim(s, " -.")
	return s, s != ""
}

func rewriteSkillManifestName(data []byte) ([]byte, skillManifestRepair, error) {
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return nil, skillManifestRepair{}, fmt.Errorf("SKILL.md is missing YAML frontmatter")
	}

	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return nil, skillManifestRepair{}, fmt.Errorf("SKILL.md frontmatter is not terminated")
	}
	end += 4

	frontmatter := text[:end+5]
	body := text[end+5:]
	lines := strings.Split(frontmatter, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "name:") {
			continue
		}
		original := strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		sanitized, ok := sanitizeSkillManifestName(original)
		if !ok {
			return nil, skillManifestRepair{}, fmt.Errorf("skill manifest name %q cannot be sanitized", original)
		}
		if sanitized == original {
			return data, skillManifestRepair{}, nil
		}
		lines[i] = "name: " + sanitized
		rewritten := strings.Join(lines, "\n") + body
		return []byte(rewritten), skillManifestRepair{
			Applied:       true,
			OriginalName:  original,
			SanitizedName: sanitized,
		}, nil
	}

	return nil, skillManifestRepair{}, fmt.Errorf("SKILL.md frontmatter does not define name")
}
```

- [ ] **Step 4: Run the targeted tests to verify they pass**

Run: `go test ./cmd -run "Test(SanitizeSkillManifestName|RewriteSkillManifestName)$" -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add cmd/skill_manifest.go cmd/skill_manifest_test.go
git commit -m "feat: add skill manifest repair helpers"
```

### Task 2: Repair copied remote skills after install

**Files:**
- Modify: `cmd/clone.go`
- Modify: `cmd/skill_manifest_test.go`
- Test: `cmd/skill_manifest_test.go`

- [ ] **Step 1: Write the failing remote-install test**

```go
func TestSyncResourceFromDirRepairsInvalidSkillManifestName(t *testing.T) {
	srcRoot := t.TempDir()
	mkFile(t, srcRoot, "design/SKILL.md", "---\nname: ckm:design\n---\n\n# Design\n")
	mkFile(t, srcRoot, "design/prompt.md", "prompt")

	agentsDir := t.TempDir()
	r := Resource{Name: "design", Repo: "https://github.com/example/skills", Path: "design"}

	if err := syncResourceFromDir(agentsDir, KindSkill, srcRoot, r); err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(agentsDir, "skills", "design", "SKILL.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "name: ckm-design") {
		t.Fatalf("expected sanitized manifest, got %s", data)
	}
}
```

- [ ] **Step 2: Run the targeted test to verify it fails**

Run: `go test ./cmd -run "^TestSyncResourceFromDirRepairsInvalidSkillManifestName$" -count=1`

Expected: FAIL because the copied `SKILL.md` still contains `name: ckm:design`.

- [ ] **Step 3: Hook the repair helper into the remote copy path**

```go
func repairInstalledSkillManifest(dest string) error {
	skillPath := filepath.Join(dest, "SKILL.md")
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return err
	}

	rewritten, repair, err := rewriteSkillManifestName(data)
	if err != nil {
		return err
	}
	if !repair.Applied {
		return nil
	}
	if err := os.WriteFile(skillPath, rewritten, 0644); err != nil {
		return err
	}
	fmt.Printf("    repaired skill manifest name %q -> %q\n", repair.OriginalName, repair.SanitizedName)
	return nil
}

func syncResourceFromDir(agentsDir string, kind ResourceKind, tmpDir string, r Resource) error {
	srcPath := filepath.Join(tmpDir, filepath.FromSlash(r.Path))
	info, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("path %q not found in repo: %w", r.Path, err)
	}

	dest := filepath.Join(agentsDir, subDir(kind), r.Name)
	if info.IsDir() {
		if err := os.RemoveAll(dest); err != nil {
			return fmt.Errorf("cleaning %s: %w", dest, err)
		}
		if err := copyDir(srcPath, dest); err != nil {
			return err
		}
		if kind == KindSkill {
			return repairInstalledSkillManifest(dest)
		}
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("creating dir for %s: %w", dest, err)
	}
	return copyFile(srcPath, dest)
}
```

- [ ] **Step 4: Run the remote repair test**

Run: `go test ./cmd -run "^TestSyncResourceFromDirRepairsInvalidSkillManifestName$" -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add cmd/clone.go cmd/skill_manifest_test.go
git commit -m "feat: repair invalid skill manifests for remote installs"
```

### Task 3: Mirror invalid local skills instead of symlinking them

**Files:**
- Modify: `cmd/clone.go`
- Modify: `cmd/skill_manifest_test.go`
- Test: `cmd/skill_manifest_test.go`

- [ ] **Step 1: Write the failing local-install tests**

```go
func TestSyncLocalResourceKeepsSymlinkForValidSkillManifestName(t *testing.T) {
	srcRoot := t.TempDir()
	mkFile(t, srcRoot, "valid/SKILL.md", "---\nname: valid-skill\n---\n")

	agentsDir := t.TempDir()
	r := Resource{Name: "valid", LocalPath: srcRoot, Path: "valid"}
	if err := syncLocalResource(agentsDir, KindSkill, r); err != nil {
		t.Fatalf("syncLocalResource: %v", err)
	}

	fi, err := os.Lstat(filepath.Join(agentsDir, "skills", "valid"))
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("expected symlink for valid local skill")
	}
}

func TestSyncLocalResourceUsesMirrorForInvalidSkillManifestName(t *testing.T) {
	srcRoot := t.TempDir()
	mkFile(t, srcRoot, "design/SKILL.md", "---\nname: ckm:design\n---\n")
	mkFile(t, srcRoot, "design/prompt.md", "prompt")

	agentsDir := t.TempDir()
	r := Resource{Name: "design", LocalPath: srcRoot, Path: "design"}
	if err := syncLocalResource(agentsDir, KindSkill, r); err != nil {
		t.Fatalf("syncLocalResource: %v", err)
	}

	dest := filepath.Join(agentsDir, "skills", "design")
	fi, err := os.Lstat(dest)
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("expected mirrored directory for invalid local skill")
	}

	data, err := os.ReadFile(filepath.Join(dest, "SKILL.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "name: ckm-design") {
		t.Fatalf("expected sanitized manifest, got %s", data)
	}
}
```

- [ ] **Step 2: Run the targeted local-install tests to verify the invalid-manifest case fails**

Run: `go test ./cmd -run "TestSyncLocalResource(Keep|Uses)" -count=1`

Expected: FAIL because `syncLocalResource` always creates a symlink for local skills today.

- [ ] **Step 3: Add the local skill strategy selector**

```go
func localSkillNeedsMirror(src string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(src, "SKILL.md"))
	if err != nil {
		return false, err
	}
	_, repair, err := rewriteSkillManifestName(data)
	if err != nil {
		return false, err
	}
	return repair.Applied, nil
}

func syncLocalResource(agentsDir string, kind ResourceKind, r Resource) error {
	src := r.LocalPath
	if r.Path != "" && r.Path != "." {
		src = filepath.Join(r.LocalPath, filepath.FromSlash(r.Path))
	}
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("local source %q: %w", src, err)
	}

	dst := filepath.Join(agentsDir, subDir(kind), r.Name)
	if kind == KindSkill {
		needsMirror, err := localSkillNeedsMirror(src)
		if err != nil {
			return err
		}
		if needsMirror {
			if err := os.RemoveAll(dst); err != nil {
				return fmt.Errorf("cleaning %s: %w", dst, err)
			}
			if err := copyDir(src, dst); err != nil {
				return err
			}
			return repairInstalledSkillManifest(dst)
		}
	}

	return linkPath(src, dst)
}
```

- [ ] **Step 4: Run the targeted local-install tests**

Run: `go test ./cmd -run "TestSyncLocalResource(Keep|Uses)" -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add cmd/clone.go cmd/skill_manifest_test.go
git commit -m "feat: mirror invalid local skills during sync"
```

### Task 4: Document the behavior and run focused verification

**Files:**
- Modify: `README.md`
- Test: `cmd/skill_manifest_test.go`

- [ ] **Step 1: Prepare the exact README replacement snippet**

```md
## Local Development Workflow

A common pattern when developing your own skills:

~~~bash
# One-time: register your local skills folder
sage add ~/code/my-skills

# Valid local resources stay live via symlink.
# Invalid skill manifest names are mirrored into ~/.agents/skills and repaired on sync.

# Added a new skill to ~/code/my-skills? Just sync:
sage sync
~~~
```

- [ ] **Step 2: Update `README.md`**

```md
For remote resources, `sage sync` shallow-clones the repo and copies files into `~/.agents/<type>/`. For local resources it creates (or refreshes) a symlink from `~/.agents/<type>/<name>` to the source directory. **Exception:** when a local skill has an invalid manifest `name:`, Sage creates a mirrored installed directory and repairs only the installed `SKILL.md` so the source tree stays unchanged.
```

- [ ] **Step 3: Run the focused feature test set**

Run: `go test ./cmd -run "Test(SanitizeSkillManifestName|RewriteSkillManifestName|SyncResourceFromDirRepairsInvalidSkillManifestName|SyncLocalResourceKeepsSymlinkForValidSkillManifestName|SyncLocalResourceUsesMirrorForInvalidSkillManifestName)$" -count=1`

Expected: PASS

- [ ] **Step 4: Record the known unrelated baseline failure**

```text
Do not treat `TestIsLocalPath` and `TestExpandPath` as regressions for this feature; they already fail on Windows before any manifest-repair code changes.
```

- [ ] **Step 5: Commit**

```bash
git add README.md cmd/skill_manifest.go cmd/skill_manifest_test.go cmd/clone.go
git commit -m "docs: explain repaired skill manifest behavior"
```

## Self-Review

- Spec coverage check: helper layer, remote repair, local mirror strategy, reporting, deterministic behavior, and README guidance are each covered by Tasks 1-4.
- Placeholder scan: no `TODO`, `TBD`, or “implement later” markers remain.
- Type consistency check: the plan consistently uses `skillManifestRepair`, `sanitizeSkillManifestName`, `rewriteSkillManifestName`, and `repairInstalledSkillManifest`.
