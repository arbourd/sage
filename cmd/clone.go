package cmd

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// ResourceKind identifies the type of a .agents resource.
type ResourceKind string

const (
	KindSkill   ResourceKind = "skill"
	KindAgent   ResourceKind = "agent"
	KindTask    ResourceKind = "task"
	KindMemory  ResourceKind = "memory"
	KindCommand ResourceKind = "command"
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

// parseGitHubShorthand parses a shorthand of the form <owner>/<repo> or
// <owner>/<repo>/<path> (e.g. "sickn33/antigravity-awesome-skills" or
// "mattpocock/skills/tdd") and returns (repoURL, skillPath, true).
// It requires at least two slash-separated segments and no URL scheme.
func parseGitHubShorthand(s string) (repoURL, skillPath string, ok bool) {
	if strings.Contains(s, "://") {
		return
	}
	parts := strings.SplitN(s, "/", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return
	}
	repoURL = "https://github.com/" + parts[0] + "/" + parts[1]
	if len(parts) == 3 && parts[2] != "" {
		skillPath = parts[2]
	}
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

// isAuthError reports whether a git error is an authentication/authorization failure.
func isAuthError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "authentication required") ||
		strings.Contains(msg, "repository not found") ||
		strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "403")
}

// resolveGitHubToken returns a GitHub token from, in order:
//  1. the GITHUB_TOKEN environment variable
//  2. the GH_TOKEN environment variable
//  3. the output of `gh auth token`
//
// Returns an empty string if no token is available.
func resolveGitHubToken() string {
	for _, env := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if t := os.Getenv(env); t != "" {
			return t
		}
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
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

	// Inject token auth for GitHub HTTPS URLs.
	if strings.HasPrefix(repo, "https://github.com/") {
		if token := resolveGitHubToken(); token != "" {
			cloneOpts.Auth = &githttp.BasicAuth{
				Username: "x-access-token",
				Password: token,
			}
		}
	}

	_, err = git.PlainClone(tmpDir, false, cloneOpts)
	if err != nil {
		os.RemoveAll(tmpDir)
		if strings.HasPrefix(repo, "https://github.com/") && isAuthError(err) {
			return "", fmt.Errorf("cloning %s: authentication required: Repository not found.\n\nTo access private GitHub repositories, authenticate via one of:\n  • gh auth login\n  • export GITHUB_TOKEN=<your-token>\n  • export GH_TOKEN=<your-token>", repo)
		}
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

// findCommands walks a cloned repo and returns the file paths (relative to root)
// of all files inside any commands/ directory.
func findCommands(repoDir string) ([]string, error) {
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
		// Any file directly inside a directory named "commands".
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "commands") {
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

	commands, err := findCommands(repoDir)
	if err != nil {
		return nil, err
	}
	result[KindCommand] = commands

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
	case KindCommand:
		return "commands"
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

// isLocalPath reports whether s looks like a local filesystem path
// (absolute, home-relative ~/…, or explicitly relative ./… / ../…).
func isLocalPath(s string) bool {
	return s == "~" ||
		strings.HasPrefix(s, "~/") ||
		strings.HasPrefix(s, "./") ||
		strings.HasPrefix(s, "../") ||
		filepath.IsAbs(s)
}

// expandPath resolves a leading ~ and returns an absolute path.
func expandPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolving home directory: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		p = filepath.Join(home, p[2:])
	}
	return filepath.Abs(p)
}

// linkPath creates a symlink at dst pointing to src.
// An existing symlink at dst is silently replaced.
// A regular file or directory at dst causes an error so the user can decide.
func linkPath(src, dst string) error {
	fi, err := os.Lstat(dst)
	if err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf(
				"%s already exists as a real file/directory.\n"+
					"To replace it with a local link, remove it first:\n"+
					"  sage remove %s   (or rm -rf %s)",
				dst, filepath.Base(dst), dst,
			)
		}
		if err := os.Remove(dst); err != nil {
			return fmt.Errorf("removing existing symlink %s: %w", dst, err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking %s: %w", dst, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return fmt.Errorf("creating parent dir for %s: %w", dst, err)
	}
	if err := os.Symlink(src, dst); err != nil {
		return fmt.Errorf("creating symlink %s → %s: %w", dst, src, err)
	}
	return nil
}

// syncLocalResource creates (or refreshes) a symlink for a locally-sourced resource.
// The symlink destination is agentsDir/<subDir(kind)>/<r.Name>.
// The symlink source is r.LocalPath when r.Path is empty or ".", otherwise r.LocalPath/r.Path.
func syncLocalResource(agentsDir string, kind ResourceKind, r Resource) error {
	src := r.LocalPath
	if r.Path != "" && r.Path != "." {
		src = filepath.Join(r.LocalPath, filepath.FromSlash(r.Path))
	}
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("local source %q: %w", src, err)
	}
	dst := filepath.Join(agentsDir, subDir(kind), r.Name)
	return linkPath(src, dst)
}

// localResourceKind returns the ResourceKind if dir contains a recognised
// resource marker file (SKILL.md, agent.md, task.md).
func localResourceKind(dir string) (ResourceKind, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		switch strings.ToLower(e.Name()) {
		case "skill.md":
			return KindSkill, true
		case "agent.md":
			return KindAgent, true
		case "task.md":
			return KindTask, true
		}
	}
	return "", false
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

		// Skip non-regular files (symlinks, device files, etc.) to avoid
		// "Access is denied" on Windows when a symlink points to a directory.
		if !d.Type().IsRegular() {
			return nil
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
