package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// allResourceKinds lists every resource kind sage manages. Recovery walks it so
// no kind is silently left out.
var allResourceKinds = []ResourceKind{KindSkill, KindAgent, KindTask, KindMemory, KindCommand}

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

// ignoredDirNames lists directory names that never hold sage resources.
// Discovery prunes these with filepath.SkipDir: version-control metadata plus
// scaffolding, fixture, vendored, and dependency trees that may happen to
// contain marker files without being installable resources. The names are
// matched exactly; the walk root itself is never pruned.
var ignoredDirNames = map[string]bool{
	".git":         true,
	"templates":    true,
	"testdata":     true,
	"vendor":       true,
	"node_modules": true,
}

// shouldSkipDir reports whether discovery must prune a directory with this name.
func shouldSkipDir(name string) bool {
	return ignoredDirNames[name]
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
	realRepo, resolved := resolveRepoRoot(repoDir)
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		// Any file directly inside a directory named "commands".
		if strings.EqualFold(filepath.Base(filepath.Dir(path)), "commands") {
			if d.Type()&fs.ModeSymlink != 0 && (!resolved || !linksInside(path, realRepo)) {
				// A link out of the repo is a command sage materialized
				// (profile use), not one this source authors.
				return nil
			}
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

// resolveRepoRoot returns the canonical root the symlink-escape guard compares
// against and whether that resolution succeeded. When it fails the walked path
// is returned unchanged: a Windows junction (or any reparse point) can make
// filepath.EvalSymlinks answer ERROR_PATH_NOT_FOUND for a tree that
// filepath.WalkDir traverses without trouble, so discovery must keep walking
// with the guard fail-closed instead of discarding the whole scan.
func resolveRepoRoot(repoDir string) (string, bool) {
	real, err := filepath.EvalSymlinks(repoDir)
	if err != nil {
		return repoDir, false
	}
	return real, true
}

// linksInside reports whether the symlink at path resolves inside root.
func linksInside(path, root string) bool {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findMemories walks a cloned repo and returns the file paths (relative to root)
// of all .md files inside any memories/ directory.
func findMemories(repoDir string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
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
		if d.IsDir() && path != repoDir && shouldSkipDir(d.Name()) {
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

// detectKinds scans a cloned repo or local directory in a single filesystem
// walk and returns a map from ResourceKind to the relative paths of all items
// of that kind found.
func detectKinds(repoDir string) (map[ResourceKind][]string, error) {
	return detectKindsWithResolver(repoDir, resolveRepoRoot)
}

// detectKindsWithResolver is detectKinds with the root resolver injected so
// tests can exercise an unresolvable walk root without a real junction on disk.
// A failed resolution is not an error: the walk proceeds and every symlink is
// declined, because no root the guard could approve was resolvable.
func detectKindsWithResolver(repoDir string, resolveRoot func(string) (string, bool)) (map[ResourceKind][]string, error) {
	result := make(map[ResourceKind][]string, len(allResourceKinds))
	realRepo, resolved := resolveRoot(repoDir)
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != repoDir && shouldSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		parentDir := filepath.Dir(path)
		parentBase := filepath.Base(parentDir)

		switch {
		case strings.EqualFold(name, "SKILL.md"):
			rel, err := filepath.Rel(repoDir, parentDir)
			if err != nil {
				return err
			}
			result[KindSkill] = append(result[KindSkill], filepath.ToSlash(rel))
		case strings.EqualFold(name, "agent.md"):
			rel, err := filepath.Rel(repoDir, parentDir)
			if err != nil {
				return err
			}
			result[KindAgent] = append(result[KindAgent], filepath.ToSlash(rel))
		case strings.EqualFold(name, "task.md"):
			rel, err := filepath.Rel(repoDir, parentDir)
			if err != nil {
				return err
			}
			result[KindTask] = append(result[KindTask], filepath.ToSlash(rel))
		}

		if strings.EqualFold(parentBase, "memories") && strings.EqualFold(filepath.Ext(name), ".md") {
			rel, err := filepath.Rel(repoDir, path)
			if err != nil {
				return err
			}
			result[KindMemory] = append(result[KindMemory], filepath.ToSlash(rel))
		}
		if strings.EqualFold(parentBase, "commands") {
			if d.Type()&fs.ModeSymlink != 0 && (!resolved || !linksInside(path, realRepo)) {
				return nil
			}
			rel, err := filepath.Rel(repoDir, path)
			if err != nil {
				return err
			}
			result[KindCommand] = append(result[KindCommand], filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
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
