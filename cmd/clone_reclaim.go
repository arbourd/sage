package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// staleCloneAge is how old a leftover clone directory must be before a sync
// reclaims it. Killed syncs leave their temp clones behind; one sync per day
// would otherwise accumulate them.
const staleCloneAge = 6 * time.Hour

// sweepStaleClones removes leftover clone directories under root that are older
// than staleCloneAge and that no live process holds, and reports how many it
// reclaimed. A directory a running clone still holds is left alone regardless
// of its age.
func sweepStaleClones(root string, now time.Time) int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	removed := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), strings.TrimSuffix(cloneTempPattern, "*")) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if now.Sub(newestModTime(dir)) < staleCloneAge {
			continue
		}
		if cloneDirInUse(dir) {
			continue
		}
		if err := os.RemoveAll(dir); err == nil {
			removed++
		}
	}
	return removed
}

// newestModTime returns the most recent modification time anywhere under root,
// so a long checkout whose top-level directory was created hours ago still
// counts as fresh.
func newestModTime(root string) time.Time {
	var newest time.Time
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}
