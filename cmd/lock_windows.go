//go:build windows

package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// agentsLockPath returns the advisory lock file path under the user cache dir
// (falling back to os.TempDir) for agentsDir.
func agentsLockPath(agentsDir string) string {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		cacheDir = os.TempDir()
	}
	return filepath.Join(cacheDir, "sage", "locks", "sage-lock-"+agentsLockKey(agentsDir)+".lock")
}

// acquireAgentsLock takes an exclusive advisory lock via LockFileEx on a lock
// file under the user cache dir (falling back to os.TempDir) keyed
// deterministically by agentsDir so concurrent mutating commands serialize
// without creating agentsDir or leaving lock files inside it.
func acquireAgentsLock(agentsDir string) (func(), error) {
	lockPath := agentsLockPath(agentsDir)
	lockDir := filepath.Dir(lockPath)
	if err := os.MkdirAll(lockDir, dirMode); err != nil {
		return nil, fmt.Errorf("creating lock dir %s: %w", lockDir, err)
	}
	if fi, lerr := os.Lstat(lockPath); lerr == nil && isLinkOrJunction(fi) {
		return nil, fmt.Errorf("refusing symlink or junction at lock path %s", lockPath)
	} else if lerr != nil && !os.IsNotExist(lerr) {
		return nil, fmt.Errorf("checking lock file %s: %w", lockPath, lerr)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening lock file %s: %w", lockPath, err)
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stating lock file %s: %w", lockPath, err)
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("refusing non-regular lock file %s", lockPath)
	}
	var ol windows.Overlapped
	handle := windows.Handle(f.Fd())
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &ol); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("locking %s: %w", lockPath, err)
	}
	return func() {
		var uol windows.Overlapped
		_ = windows.UnlockFileEx(handle, 0, 1, 0, &uol)
		_ = f.Close()
	}, nil
}
