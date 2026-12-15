package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const ruleMirrorManifest = ".sage-rules.json"

// localClaudeBridgeMarker records that sage bridged this agents dir's repo, so
// `profile use --clear` may drop the `.claude/skills` info/exclude line. Without
// it a hand-authored line in a repo sage never bridged is left alone.
const localClaudeBridgeMarker = ".sage-claude-bridge"

type ruleMirrorState struct {
	Files []string `json:"files"`
}

// syncClaudeGlobalSkills links active global skills from <agentsDir>/skills/*
// into ~/.claude/skills/* when ~/.claude/skills is an isolated directory (not
// a whole-directory symlink), and prunes dangling/removed sage links while
// preserving Claude's own synced/ directory and any user-authored dirs.
func syncClaudeGlobalSkills(agentsDir, home string) error {
	claudeDir := filepath.Join(home, ".claude")
	if !dirExists(claudeDir) {
		return nil
	}
	claudeSkills := filepath.Join(claudeDir, "skills")
	if fi, err := os.Lstat(claudeSkills); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			// Whole-dir symlink already shares ~/.agents/skills; leave untouched.
			return nil
		}
		if !fi.IsDir() {
			return nil
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(claudeSkills, dirMode); err != nil {
			return fmt.Errorf("creating %s: %w", claudeSkills, err)
		}
	} else {
		return fmt.Errorf("checking %s: %w", claudeSkills, err)
	}

	srcSkillsDir := filepath.Join(agentsDir, "skills")
	entries, err := os.ReadDir(srcSkillsDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcSkillsDir, err)
	}

	active := make(map[string]string, len(entries))
	for _, e := range entries {
		name := e.Name()
		if name == "synced" || strings.HasPrefix(name, ".") {
			continue
		}
		src := filepath.Join(srcSkillsDir, name)
		info, serr := os.Stat(src)
		if serr != nil || !info.IsDir() {
			continue
		}
		if _, merr := os.Stat(filepath.Join(src, "SKILL.md")); merr != nil {
			continue
		}
		active[name] = src
	}

	// Link active skills (never overwrite user-authored non-symlink dirs).
	for name, src := range active {
		dst, err := containedResourceDestination(claudeDir, KindSkill, name)
		if err != nil {
			continue
		}
		if fi, lerr := os.Lstat(dst); lerr == nil {
			if fi.Mode()&os.ModeSymlink == 0 {
				continue // preserve user-authored directory
			}
			if sameSymlinkTarget(dst, src) {
				continue
			}
			_ = os.Remove(dst)
		}
		if err := createLink(src, dst); err != nil {
			return err
		}
	}

	// Prune stale symlinks that pointed into <agentsDir>/skills/* and are no longer active.
	activeCanonical := make(map[string]bool, len(active))
	for name := range active {
		activeCanonical[canonicalResourceName(name)] = true
	}
	existing, err := os.ReadDir(claudeSkills)
	if err != nil {
		return fmt.Errorf("reading %s: %w", claudeSkills, err)
	}
	absSrcRoot, _ := filepath.Abs(srcSkillsDir)
	for _, e := range existing {
		name := e.Name()
		if name == "synced" || strings.HasPrefix(name, ".") {
			continue
		}
		if activeCanonical[canonicalResourceName(name)] {
			continue
		}
		p := filepath.Join(claudeSkills, name)
		fi, lerr := os.Lstat(p)
		if lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target, rerr := os.Readlink(p)
		if rerr != nil {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Clean(filepath.Join(claudeSkills, target))
		}
		if absSrcRoot != "" && strings.HasPrefix(filepath.Clean(target), filepath.Clean(absSrcRoot)+string(os.PathSeparator)) {
			_ = os.Remove(p)
		}
	}
	return nil
}

// ensureLocalClaudeSkillsBridge links <repo>/.claude/skills -> ../.agents/skills
// so Claude Code discovers profile-scoped skills materialized by `sage profile use`.
// Never overwrites a real user-authored .claude/skills directory. Adds
// `.claude/skills` to the repository's git info/exclude when inside a git repo.
func ensureLocalClaudeSkillsBridge(absLocalAgentsDir string) error {
	if filepath.Base(absLocalAgentsDir) != ".agents" {
		return nil
	}
	repoRoot := filepath.Dir(absLocalAgentsDir)
	skillsSrc := filepath.Join(absLocalAgentsDir, "skills")
	if !dirExists(skillsSrc) {
		return nil
	}
	claudeDir := filepath.Join(repoRoot, ".claude")
	claudeSkills := filepath.Join(claudeDir, "skills")
	wantRel := filepath.Join("..", ".agents", "skills")

	if fi, err := os.Lstat(claudeSkills); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			// User-authored real directory; do not touch.
			return nil
		}
		if tgt, rerr := os.Readlink(claudeSkills); rerr == nil && filepath.Clean(tgt) == filepath.Clean(wantRel) {
			return ensureLocalClaudeSkillsExclude(absLocalAgentsDir, repoRoot)
		}
		return nil // symlink managed by something else
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := os.MkdirAll(claudeDir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", claudeDir, err)
	}
	if err := os.Symlink(wantRel, claudeSkills); err != nil {
		// Fall back to createLink (handles Windows junctions)
		if lerr := createLink(skillsSrc, claudeSkills); lerr != nil {
			return err
		}
	}
	return ensureLocalClaudeSkillsExclude(absLocalAgentsDir, repoRoot)
}

// ensureLocalClaudeSkillsExclude adds the `.claude/skills` exclude line and
// records that sage owns the bridge it protects.
func ensureLocalClaudeSkillsExclude(absLocalAgentsDir, repoRoot string) error {
	if err := ensureGitExcludeEntry(repoRoot, ".claude/skills"); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(absLocalAgentsDir, localClaudeBridgeMarker), []byte("1\n"), fileMode)
}

// removeLocalClaudeSkillsBridge removes <repo>/.claude/skills only if it is
// the symlink created by ensureLocalClaudeSkillsBridge, and drops the
// `.claude/skills` info/exclude line that bridge added so a user-authored
// skills directory is visible to git again.
func removeLocalClaudeSkillsBridge(absLocalAgentsDir string) {
	if filepath.Base(absLocalAgentsDir) != ".agents" {
		return
	}
	repoRoot := filepath.Dir(absLocalAgentsDir)
	claudeSkills := filepath.Join(repoRoot, ".claude", "skills")
	removedBridge := false
	if fi, err := os.Lstat(claudeSkills); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		wantRel := filepath.Join("..", ".agents", "skills")
		if tgt, rerr := os.Readlink(claudeSkills); rerr == nil && filepath.Clean(tgt) == filepath.Clean(wantRel) {
			if err := os.Remove(claudeSkills); err != nil {
				return // bridge still on disk: keep the exclusion it relies on
			}
			removedBridge = true
		}
	} else if err != nil && !os.IsNotExist(err) {
		return
	}
	// Absent, replaced by the user's own directory, or linked elsewhere: the
	// exclusion would now only hide the user's real .claude/skills. Without a
	// removed sage bridge only the marker proves sage wrote that line
	// (bridges installed before the marker existed rely on the removal itself).
	markerPath := filepath.Join(absLocalAgentsDir, localClaudeBridgeMarker)
	if !removedBridge {
		if _, err := os.Stat(markerPath); err != nil {
			return
		}
	}
	if !anySiblingClaudeSkillsBridge(repoRoot) {
		removeGitExcludeEntry(repoRoot, ".claude/skills")
	}
	_ = os.Remove(markerPath)
}

// anySiblingClaudeSkillsBridge reports whether another worktree of the same
// repository (or the main checkout) still carries the sage-created
// .claude/skills bridge. Linked worktrees share one info/exclude, so the entry
// must survive while any sibling bridge depends on it.
func anySiblingClaudeSkillsBridge(repoRoot string) bool {
	commonDir, ok := gitCommonDir(repoRoot)
	if !ok {
		return false
	}
	roots := []string{filepath.Dir(commonDir)}
	if entries, err := os.ReadDir(filepath.Join(commonDir, "worktrees")); err == nil {
		for _, e := range entries {
			raw, rerr := os.ReadFile(filepath.Join(commonDir, "worktrees", e.Name(), "gitdir"))
			if rerr != nil {
				continue
			}
			if gd := strings.TrimSpace(string(raw)); gd != "" {
				roots = append(roots, filepath.Dir(gd))
			}
		}
	}
	wantRel := filepath.Join("..", ".agents", "skills")
	for _, root := range roots {
		link := filepath.Join(root, ".claude", "skills")
		fi, err := os.Lstat(link)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if tgt, rerr := os.Readlink(link); rerr == nil && filepath.Clean(tgt) == filepath.Clean(wantRel) {
			return true
		}
	}
	return false
}

// gitExcludePath resolves <gitdir>/info/exclude for repoRoot.
func gitExcludePath(repoRoot string) (string, bool) {
	gitDir, ok := gitCommonDir(repoRoot)
	if !ok {
		return "", false
	}
	return filepath.Join(gitDir, "info", "exclude"), true
}

// gitCommonDir resolves the git dir holding repoRoot's shared info/exclude,
// following a `.git` file and a linked worktree's commondir. ok is false when
// repoRoot is not a git checkout.
func gitCommonDir(repoRoot string) (string, bool) {
	gitEntry := filepath.Join(repoRoot, ".git")
	fi, err := os.Stat(gitEntry)
	if err != nil {
		return "", false
	}
	gitDir := gitEntry
	if !fi.IsDir() {
		raw, rerr := os.ReadFile(gitEntry)
		if rerr != nil {
			return "", false
		}
		line := strings.TrimSpace(string(raw))
		if !strings.HasPrefix(line, "gitdir:") {
			return "", false
		}
		gd := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
		if !filepath.IsAbs(gd) {
			gd = filepath.Join(repoRoot, gd)
		}
		gitDir = filepath.Clean(gd)
		// Linked worktree: common info/exclude lives in commondir if present.
		if commonRaw, cerr := os.ReadFile(filepath.Join(gitDir, "commondir")); cerr == nil {
			cd := strings.TrimSpace(string(commonRaw))
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gitDir, cd)
			}
			gitDir = filepath.Clean(cd)
		}
	}
	return gitDir, true
}

// ensureGitExcludeEntry appends pattern to the repo's .git/info/exclude
// (handling both normal repos and linked git worktrees) if not already present.
func ensureGitExcludeEntry(repoRoot, pattern string) error {
	excludePath, ok := gitExcludePath(repoRoot)
	if !ok {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), dirMode); err != nil {
		return nil
	}
	existing, _ := os.ReadFile(excludePath)
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}
	content := string(existing)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += pattern + "\n"
	return writeFileAtomic(excludePath, []byte(content), fileMode)
}

// removeGitExcludeEntry drops every pattern line from the repo's
// .git/info/exclude. A user-authored line with the same text is removed too:
// once the sage bridge is gone the pattern hides a user's real .claude/skills.
func removeGitExcludeEntry(repoRoot, pattern string) {
	excludePath, ok := gitExcludePath(repoRoot)
	if !ok {
		return
	}
	existing, err := os.ReadFile(excludePath)
	if err != nil {
		return
	}
	lines := strings.Split(string(existing), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == pattern {
			continue
		}
		kept = append(kept, line)
	}
	content := strings.Join(kept, "\n")
	if content == string(existing) {
		return
	}
	_ = writeFileAtomic(excludePath, []byte(content), fileMode)
}

type scopedRule struct {
	Name  string
	Globs []string
	Body  string
}

// parseScopedRule extracts `globs:` from YAML frontmatter of a markdown rule file.
// Returns (rule, true) only when at least one glob pattern is declared.
func parseScopedRule(filename string, raw []byte) (scopedRule, bool) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return scopedRule{}, false
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		return scopedRule{}, false
	}
	fm := rest[:idx]
	body := strings.TrimLeft(rest[idx+5:], "\n")

	var globs []string
	lines := strings.Split(fm, "\n")
	inGlobsList := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "globs:") {
			inGlobsList = false
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "globs:"))
			if val == "" {
				inGlobsList = true
				continue
			}
			// Inline array ["a", "b"] or comma-separated string "a, b"
			val = strings.TrimPrefix(val, "[")
			val = strings.TrimSuffix(val, "]")
			for _, part := range strings.Split(val, ",") {
				g := strings.TrimSpace(part)
				g = strings.Trim(g, `"'`)
				if g != "" {
					globs = append(globs, g)
				}
			}
			continue
		}
		if inGlobsList {
			if strings.HasPrefix(trimmed, "- ") {
				g := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				g = strings.Trim(g, `"'`)
				if g != "" {
					globs = append(globs, g)
				}
				continue
			}
			if trimmed != "" {
				inGlobsList = false
			}
		}
	}
	if len(globs) == 0 {
		return scopedRule{}, false
	}
	return scopedRule{Name: filename, Globs: globs, Body: body}, true
}

func renderClaudeScopedRule(r scopedRule) []byte {
	var b strings.Builder
	b.WriteString("---\npaths:\n")
	for _, g := range r.Globs {
		fmt.Fprintf(&b, "  - %q\n", g)
	}
	b.WriteString("---\n")
	b.WriteString(r.Body)
	if !strings.HasSuffix(r.Body, "\n") {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func renderAntigravityScopedRule(r scopedRule) []byte {
	var b strings.Builder
	b.WriteString("---\ntrigger: glob\n")
	fmt.Fprintf(&b, "globs: %q\n", strings.Join(r.Globs, ", "))
	b.WriteString("---\n")
	b.WriteString(r.Body)
	if !strings.HasSuffix(r.Body, "\n") {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// syncScopedRules mirrors glob-scoped rules from <agentsDir>/rules/*.md into:
//   - ~/.claude/rules/*.md (native Claude Code `paths:` rules)
//   - ~/.gemini/config/plugins/<SAGE_GEMINI_PLUGIN>/rules/*.md (native Gemini/AGY `trigger: glob` rules)
//
// Each destination keeps a `.sage-rules.json` manifest so removed upstream rules
// are pruned without ever touching user-authored rule files.
func syncScopedRules(agentsDir, home string) error {
	srcDir := filepath.Join(agentsDir, "rules")
	if !dirExists(srcDir) {
		return nil
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("reading %s: %w", srcDir, err)
	}

	realAgentsDir, err := filepath.EvalSymlinks(agentsDir)
	if err != nil {
		realAgentsDir = agentsDir
	}
	if !linksInside(srcDir, realAgentsDir) {
		return nil
	}

	var rules []scopedRule
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") || strings.EqualFold(e.Name(), "README.md") {
			continue
		}
		if _, err := validateResourceName(e.Name()); err != nil {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		data, rerr := readContainedFile(agentsDir, src, maxConfigFileBytes)
		if rerr != nil {
			if errors.Is(rerr, errPathEscapesRoot) {
				continue
			}
			return fmt.Errorf("reading %s: %w", e.Name(), rerr)
		}
		if rule, ok := parseScopedRule(e.Name(), data); ok {
			rules = append(rules, rule)
		}
	}

	claudeDir := filepath.Join(home, ".claude")
	if dirExists(claudeDir) {
		if err := mirrorScopedRulesInto(filepath.Join(claudeDir, "rules"), rules, renderClaudeScopedRule); err != nil {
			return err
		}
	}

	pluginsRoot := filepath.Join(home, ".gemini", "config", "plugins")
	if dirExists(pluginsRoot) || strings.TrimSpace(os.Getenv("SAGE_GEMINI_PLUGIN")) != "" {
		agyPluginDir, err := resolveGeminiPluginDir(home)
		if err != nil {
			return err
		}
		if err := mirrorScopedRulesInto(filepath.Join(agyPluginDir, "rules"), rules, renderAntigravityScopedRule); err != nil {
			return err
		}
	}
	return nil
}

// adoptableMirrorDestination reports whether an untracked mirror destination
// may be overwritten as-is: a regular file whose bytes already match the
// payload. A symlink never is — writeFileAtomic replaces the link, not its
// target, so a dotfiles-managed file would silently become a regular file.
func adoptableMirrorDestination(dst string, payload []byte) bool {
	fi, err := os.Lstat(dst)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	existing, rerr := os.ReadFile(dst)
	return rerr == nil && bytes.Equal(existing, payload)
}

func mirrorScopedRulesInto(dstDir string, rules []scopedRule, render func(scopedRule) []byte) error {
	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dstDir, err)
	}
	manifestPath := filepath.Join(dstDir, ruleMirrorManifest)
	var prev ruleMirrorState
	if raw, err := readBoundedFile(manifestPath, maxConfigFileBytes); err == nil {
		_ = json.Unmarshal(raw, &prev)
	}
	previous := make(map[string]bool, len(prev.Files))
	prevByCanonical := make(map[string][]string, len(prev.Files))
	for _, name := range prev.Files {
		if _, verr := validateResourceName(name); verr != nil || previous[name] {
			continue
		}
		previous[name] = true
		canon := canonicalResourceName(name)
		prevByCanonical[canon] = append(prevByCanonical[canon], name)
	}

	currentCanonical := make(map[string]bool, len(rules))
	names := make([]string, 0, len(rules))
	for _, r := range rules {
		dst := filepath.Join(dstDir, r.Name)
		rendered := render(r)
		_, lerr := os.Lstat(dst)
		exists := lerr == nil
		tracked := isTrackedCommandTarget(dstDir, r.Name, dst, previous, prevByCanonical)
		if exists && !tracked && !adoptableMirrorDestination(dst, rendered) {
			return fmt.Errorf(
				"%s already exists and was not created by sage; move or delete it, then re-run `sage sync` to pick up the %q rule",
				dst, strings.TrimSuffix(r.Name, filepath.Ext(r.Name)))
		}
		currentCanonical[canonicalResourceName(r.Name)] = true
		names = append(names, r.Name)
		if err := writeFileAtomic(dst, rendered, fileMode); err != nil {
			return err
		}
	}
	for _, oldName := range prev.Files {
		if !currentCanonical[canonicalResourceName(oldName)] {
			if _, err := validateResourceName(oldName); err != nil {
				continue
			}
			target := filepath.Join(dstDir, oldName)
			if err := checkNoSymlinkAncestors(dstDir, target); err != nil {
				continue
			}
			_ = os.Remove(target)
		}
	}
	sort.Strings(names)
	mBytes, err := json.MarshalIndent(ruleMirrorState{Files: names}, "", "  ")
	if err != nil {
		return err
	}
	mBytes = append(mBytes, '\n')
	return writeFileAtomic(manifestPath, mBytes, fileMode)
}
