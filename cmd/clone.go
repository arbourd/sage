package cmd

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// ResourceKind identifies the type of a .agents resource.
type ResourceKind string

const (
	KindSkill  ResourceKind = "skill"
	KindAgent  ResourceKind = "agent"
	KindTask   ResourceKind = "task"
	KindMemory ResourceKind = "memory"
)

var githubTreeRe = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/tree/([^/]+)/(.+)$`)

// parseGitHubTreeURL parses a GitHub tree URL of the form
// https://github.com/<owner>/<repo>/tree/<branch>/<path>
// and returns (repoURL, ref, skillPath, true) when matched.
func parseGitHubTreeURL(u string) (repoURL, ref, skillPath string, ok bool) {
	m := githubTreeRe.FindStringSubmatch(strings.TrimRight(u, "/"))
	if m == nil {
		return
	}
	repoURL = "https://github.com/" + m[1]
	ref = m[2]
	skillPath = m[3]
	ok = true
	return
}

// parseGitHubShorthand parses a shorthand of the form <owner>/<repo>/<path>
// (e.g. "mattpocock/skills/tdd") and returns (repoURL, skillPath, true).
// It requires at least three slash-separated segments and no URL scheme.
func parseGitHubShorthand(s string) (repoURL, skillPath string, ok bool) {
	if strings.Contains(s, "://") {
		return
	}
	parts := strings.SplitN(s, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return
	}
	repoURL = "https://github.com/" + parts[0] + "/" + parts[1]
	skillPath = parts[2]
	ok = true
	return
}

// parseNpxInstallCommand detects an npx-style install command of the form
// "npx <package> add <owner>/<repo>/<path>" and returns the owner/repo/path
// shorthand so it can be resolved via parseGitHubShorthand.
func parseNpxInstallCommand(s string) (shorthand string, ok bool) {
	fields := strings.Fields(s)
	// Require at least: npx <pkg> add <shorthand>
	if len(fields) < 4 || fields[0] != "npx" || fields[len(fields)-2] != "add" {
		return
	}
	shorthand = fields[len(fields)-1]
	ok = true
	return
}

// parseRepoArg is the shared URL resolver used by all add commands.
// It accepts any supported input format (full URL, GitHub tree URL, GitHub shorthand,
// or npx install command) together with the current flag values for ref and path,
// and returns the canonical repo URL, resolved ref, and resolved resource path.
func parseRepoArg(arg, flagRef, flagPath string) (repo, ref, path string) {
	repo = arg
	ref = flagRef
	path = flagPath

	if repoURL, treeRef, treePath, ok := parseGitHubTreeURL(arg); ok {
		repo = repoURL
		if ref == "" {
			ref = treeRef
		}
		if path == "" {
			path = treePath
		}
		return
	}

	// Try npx command first, then fall through to shorthand resolution.
	shorthand := arg
	if sh, ok := parseNpxInstallCommand(arg); ok {
		shorthand = sh
	}
	if repoURL, shortPath, ok := parseGitHubShorthand(shorthand); ok {
		repo = repoURL
		if path == "" {
			path = shortPath
		}
	}
	return
}

// cloneRepo shallow-clones a repo to a temp directory and returns the path.
// The caller is responsible for cleaning up the temp directory.
func cloneRepo(repo, ref string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "sage-clone-*")
	if err != nil {
		return "", fmt.Errorf("creating temp dir: %w", err)
	}

	cloneOpts := &git.CloneOptions{
		URL:   repo,
		Depth: 1,
	}
	if ref != "" {
		cloneOpts.ReferenceName = plumbing.NewBranchReferenceName(ref)
		cloneOpts.SingleBranch = true
	}

	_, err = git.PlainClone(tmpDir, false, cloneOpts)
	if err != nil {
		os.RemoveAll(tmpDir)
		return "", fmt.Errorf("cloning %s: %w", repo, err)
	}

	return tmpDir, nil
}

// findSkills walks a cloned repo and returns the paths (relative to root)
// of all directories containing a SKILL.md file.
func findSkills(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "SKILL.md")
	}, true)
}

// findAgents walks a cloned repo and returns the paths (relative to root)
// of all directories containing an agent.md file.
func findAgents(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "agent.md")
	}, true)
}

// findTasks walks a cloned repo and returns the paths (relative to root)
// of all directories containing a task.md file.
func findTasks(repoDir string) ([]string, error) {
	return findByMarker(repoDir, func(name string) bool {
		return strings.EqualFold(name, "task.md")
	}, true)
}

// findMemories walks a cloned repo and returns the file paths (relative to root)
// of all .md files inside any memories/ directory.
func findMemories(repoDir string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		// Only .md files inside a directory named "memories".
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "memories") &&
			strings.EqualFold(filepath.Ext(path), ".md") {
			rel, err := filepath.Rel(repoDir, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}

// findByMarker is a generic walker that returns the parent directory (relative
// to repoDir) of every file whose name matches markerFn.
// When returnDir is true it returns the directory containing the marker;
// callers that want the file path itself should set it false.
func findByMarker(repoDir string, markerFn func(string) bool, returnDir bool) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() && markerFn(d.Name()) {
			target := path
			if returnDir {
				target = filepath.Dir(path)
			}
			rel, err := filepath.Rel(repoDir, target)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	return paths, err
}

// detectKinds scans a cloned repo directory and returns a map from ResourceKind
// to the relative paths of all items of that kind found.
func detectKinds(repoDir string) (map[ResourceKind][]string, error) {
	result := make(map[ResourceKind][]string)

	skills, err := findSkills(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindSkill] = skills

	agents, err := findAgents(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindAgent] = agents

	tasks, err := findTasks(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindTask] = tasks

	memories, err := findMemories(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindMemory] = memories

	return result, nil
}

// subDir returns the directory name used inside agentsDir for a given kind.
func subDir(kind ResourceKind) string {
	switch kind {
	case KindSkill:
		return "skills"
	case KindAgent:
		return "agents"
	case KindTask:
		return "tasks"
	case KindMemory:
		return "memories"
	default:
		return string(kind) + "s"
	}
}

// syncResource clones the repo, copies the resource path into
// agentsDir/<subDir(kind)>/<name>, and cleans up the temp clone.
func syncResource(agentsDir string, kind ResourceKind, r Resource) error {
	tmpDir, err := cloneRepo(r.Repo, r.Ref)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	return syncResourceFromDir(agentsDir, kind, tmpDir, r)
}

// syncResourceFromDir copies the resource from an already-cloned tmpDir.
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
		return copyDir(srcPath, dest)
	}

	// Single file (e.g. a memory .md file).
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("creating dir for %s: %w", dest, err)
	}
	return copyFile(srcPath, dest)
}

// syncSkill is kept for backward compat with the existing skills subcommand.
func syncSkill(dir string, s Resource) error {
	return syncResource(dir, KindSkill, s)
}

// syncSkillFromDir is kept for backward compat.
func syncSkillFromDir(dir, tmpDir string, s Resource) error {
	return syncResourceFromDir(dir, KindSkill, tmpDir, s)
}

// copyDir recursively copies src to dst.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)

		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}

		return copyFile(path, target)
	})
}

// copyFile copies a single file from src to dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
