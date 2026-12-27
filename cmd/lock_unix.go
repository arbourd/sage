//go:build unix

package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// agentsLockPath returns the per-user advisory lock file path in /tmp for
// agentsDir. Fixed /tmp is used rather than os.TempDir() so differing TMPDIR
// values cannot split the lock across processes for the same agentsDir.
func agentsLockPath(agentsDir string) string {
	return filepath.Join("/tmp", fmt.Sprintf("sage-lock-%d-%s.lock", os.Geteuid(), agentsLockKey(agentsDir)))
}

// acquireAgentsLock takes an exclusive advisory flock on a lock file in /tmp
// keyed by effective uid and agentsDir so concurrent mutating commands
// serialize without creating agentsDir or leaving lock files inside it.
func acquireAgentsLock(agentsDir string) (func(), error) {
	lockPath := agentsLockPath(agentsDir)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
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
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Geteuid() {
		_ = f.Close()
		return nil, fmt.Errorf("refusing lock file %s owned by uid %d (want %d)", lockPath, st.Uid, os.Geteuid())
	}
	if fi.Mode().Perm()&0o077 != 0 {
		_ = f.Chmod(0o600)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("locking %s: %w", lockPath, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
