package cmd

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// syncPlanStatus is the drift verdict for one tracked resource under
// `sage sync --preview`.
type syncPlanStatus string

const (
	// syncPlanChanged: the installed copy differs from its source (source
	// edited upstream, or a file added/removed inside the subtree).
	syncPlanChanged syncPlanStatus = "changed"
	// syncPlanIdentical: the installed copy matches the source byte for byte.
	syncPlanIdentical syncPlanStatus = "identical"
	// syncPlanNew: tracked in the manifest but nothing is installed yet.
	syncPlanNew syncPlanStatus = "new"
	// syncPlanRemoved: files are installed that the source no longer has.
	syncPlanRemoved syncPlanStatus = "removed"
	// syncPlanLive: a local (symlinked) source, which is live by construction.
	syncPlanLive syncPlanStatus = "live"
)

// syncPlanEntry is one row of the preview report. It carries the verdict as
// data so tests can assert the truth table without scraping stdout; printing
// is a thin layer over it.
type syncPlanEntry struct {
	Kind   ResourceKind
	Name   string
	Source string
	Status syncPlanStatus
	// Err is set when the resource could not be inspected (e.g. its clone
	// failed or its source path is missing from the clone). A failed entry has
	// no Status and is counted in syncPlanSummary.Failed.
	Err error
}

// syncPlanSummary aggregates a preview run.
type syncPlanSummary struct {
	Changed   int
	Identical int
	New       int
	Removed   int
	Live      int
	Failed    int
}

func (s *syncPlanSummary) add(st syncPlanStatus) {
	switch st {
	case syncPlanChanged:
		s.Changed++
	case syncPlanIdentical:
		s.Identical++
	case syncPlanNew:
		s.New++
	case syncPlanRemoved:
		s.Removed++
	case syncPlanLive:
		s.Live++
	}
}

// Drift reports whether the manifest has drifted from what is installed, which
// is exactly what makes `sage sync --preview` exit non-zero.
func (s syncPlanSummary) Drift() bool {
	return s.Changed > 0 || s.New > 0 || s.Removed > 0
}

// testPreviewClone lets tests observe the temp directory cloneRepo hands back,
// so they can assert preview leaves no clone residue behind. It follows the
// testSwapHook / testCopyFileHook convention used elsewhere in this package.
var testPreviewClone func(repo, ref string) (string, error)

// buildSyncPlan computes the drift report for every tracked resource without
// writing anything. Local (symlinked) resources are live; remote resources are
// cloned at their tracked ref and compared against the installed subtree, with
// each (repo, ref) cloned at most once.
func buildSyncPlan(agentsDir string, cfg *Config) ([]syncPlanEntry, syncPlanSummary) {
	var entries []syncPlanEntry
	var summary syncPlanSummary

	type kindRes struct {
		kind ResourceKind
		res  Resource
	}
	var remote []kindRes

	appendKind := func(kind ResourceKind, rs []Resource) {
		for _, r := range rs {
			if r.LocalPath != "" {
				entries = append(entries, syncPlanEntry{
					Kind:   kind,
					Name:   r.Name,
					Source: r.LocalPath,
					Status: syncPlanLive,
				})
				summary.add(syncPlanLive)
				continue
			}
			remote = append(remote, kindRes{kind, r})
		}
	}
	appendKind(KindSkill, cfg.Skills)
	appendKind(KindAgent, cfg.Agents)
	appendKind(KindTask, cfg.Tasks)
	appendKind(KindMemory, cfg.Memories)

	// Group by (repo, ref) so each repo is cloned at most once.
	type repoKey struct{ repo, ref string }
	groups := make(map[repoKey][]kindRes)
	var order []repoKey
	for _, e := range remote {
		k := repoKey{e.res.Repo, e.res.Ref}
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], e)
	}

	clone := cloneRepo
	if testPreviewClone != nil {
		clone = testPreviewClone
	}

	for _, k := range order {
		source := redactURL(k.repo)
		tmpDir, err := clone(k.repo, k.ref)
		if err != nil {
			for _, e := range groups[k] {
				entries = append(entries, syncPlanEntry{
					Kind:   e.kind,
					Name:   e.res.Name,
					Source: source,
					Err:    redactError(err),
				})
				summary.Failed++
			}
			continue
		}

		func() {
			// Always clean the clone, even if a comparison fails.
			defer os.RemoveAll(tmpDir)
			for _, e := range groups[k] {
				entry := syncPlanEntry{Kind: e.kind, Name: e.res.Name, Source: source}
				status, cerr := compareRemoteResource(agentsDir, e.kind, e.res, tmpDir)
				if cerr != nil {
					entry.Err = redactError(cerr)
					summary.Failed++
				} else {
					entry.Status = status
					summary.add(status)
				}
				entries = append(entries, entry)
			}
		}()
	}

	return entries, summary
}

// compareRemoteResource resolves a remote resource's source path inside an
// already-cloned tmpDir and its installed destination, then compares them.
func compareRemoteResource(agentsDir string, kind ResourceKind, r Resource, tmpDir string) (syncPlanStatus, error) {
	cleanRel, err := repoRelPath(r.Path)
	if err != nil {
		return "", err
	}
	srcPath, err := containedRepoPath(tmpDir, cleanRel)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(srcPath); err != nil {
		return "", fmt.Errorf("path %q not found in repo: %w", r.Path, err)
	}
	dst, err := containedResourceDestination(agentsDir, kind, r.Name)
	if err != nil {
		return "", err
	}
	return compareInstalledToSource(srcPath, dst)
}

// compareInstalledToSource recursively compares an installed destination
// subtree against the source subtree it was installed from.
//
//   - dest absent            -> new
//   - dest is a symlink      -> live (a local install is live by construction)
//   - source and dest differ -> changed (source-only files or per-file hash/mode)
//   - dest has files the source lacks (and nothing else differs) -> removed
//   - otherwise              -> identical
func compareInstalledToSource(srcPath, dstPath string) (syncPlanStatus, error) {
	dstInfo, err := os.Lstat(dstPath)
	if os.IsNotExist(err) {
		return syncPlanNew, nil
	} else if err != nil {
		return "", err
	}
	if dstInfo.Mode()&os.ModeSymlink != 0 {
		return syncPlanLive, nil
	}

	srcFiles, err := scanResourceFiles(srcPath)
	if err != nil {
		return "", err
	}
	dstFiles, err := scanResourceFiles(dstPath)
	if err != nil {
		return "", err
	}

	changed := false
	for rel, sf := range srcFiles {
		df, ok := dstFiles[rel]
		if !ok {
			changed = true
			continue
		}
		if sf.hash != df.hash || sf.mode != df.mode {
			changed = true
		}
	}

	removed := false
	for rel := range dstFiles {
		if _, ok := srcFiles[rel]; !ok {
			removed = true
		}
	}

	switch {
	case changed:
		return syncPlanChanged, nil
	case removed:
		return syncPlanRemoved, nil
	default:
		return syncPlanIdentical, nil
	}
}

// fileState is the per-file fingerprint used for drift comparison.
type fileState struct {
	hash [sha256.Size]byte
	mode os.FileMode
}

// scanResourceFiles fingerprints every regular file under root. A regular-file
// root is returned under the relative path ".". Symlinks and special files are
// refused: the install path refuses them too, so a comparison that met one
// would be comparing something sage cannot install.
func scanResourceFiles(root string) (map[string]fileState, error) {
	files := make(map[string]fileState)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsupported symlink in resource: %s", p)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported special file (%s): %s", specialFileType(d.Type()), p)
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		sum, hashErr := hashResourceFile(p)
		if hashErr != nil {
			return hashErr
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		files[filepath.ToSlash(rel)] = fileState{hash: sum, mode: info.Mode().Perm()}
		return nil
	})
	return files, err
}

// hashResourceFile returns the SHA-256 digest of a file's contents.
func hashResourceFile(path string) ([sha256.Size]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return [sha256.Size]byte{}, err
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// printSyncPlan renders the report. One line per resource, then a summary
// trailer that states the run changed nothing.
func printSyncPlan(entries []syncPlanEntry, summary syncPlanSummary) {
	for _, e := range entries {
		if e.Err != nil {
			fmt.Printf("error %s %s (%s): %s\n", e.Kind, e.Name, e.Source, e.Err)
			continue
		}
		fmt.Printf("%s %s %s (%s)\n", e.Status, e.Kind, e.Name, e.Source)
	}
	fmt.Printf("Summary: %d changed, %d identical, %d new, %d removed, %d live. Preview only - nothing changed.\n",
		summary.Changed, summary.Identical, summary.New, summary.Removed, summary.Live)
}

// runSyncPreview prints the drift report and returns an error when there is
// something to do: any drift, or any resource that could not be inspected.
// It never writes.
func runSyncPreview(agentsDir string, cfg *Config) error {
	entries, summary := buildSyncPlan(agentsDir, cfg)
	printSyncPlan(entries, summary)

	if summary.Failed > 0 {
		return fmt.Errorf("%d resource(s) failed to preview", summary.Failed)
	}
	if summary.Drift() {
		return fmt.Errorf("drift detected: %d changed, %d new, %d removed", summary.Changed, summary.New, summary.Removed)
	}
	return nil
}
