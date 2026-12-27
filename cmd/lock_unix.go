//go:build unix

package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// tmpLockDir is the shared /tmp fallback lock dir, used only when neither
// os.UserCacheDir nor a usable $XDG_RUNTIME_DIR exists. Lock files sit directly
// in /tmp (never a shared /tmp/sage/locks subdir) so a pre-created symlink or
// world-writable subdir cannot redirect other users' locks.
const tmpLockDir = "/tmp"

// agentsLockDir returns a user-private directory for advisory lock files.
// os.UserCacheDir() is preferred so every process for the user resolves the
// same path regardless of whether XDG_RUNTIME_DIR is set (interactive,
// systemd --user) or absent (cron, sudo, CI). $XDG_RUNTIME_DIR is used only
// when UserCacheDir is unavailable, if it is absolute and owned by the euid,
// then /tmp last.
func agentsLockDir() string {
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, "sage", "locks")
	}
	euid := os.Geteuid()
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" && filepath.IsAbs(xdg) {
		if fi, err := os.Stat(xdg); err == nil && fi.IsDir() {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == euid {
				return filepath.Join(xdg, "sage", "locks")
			}
		}
	}
	return tmpLockDir
}

// agentsLockPath returns the per-user advisory lock file path for agentsDir.
// The name is deterministic per agentsDir so differing TMPDIR values cannot
// split the lock across processes for the same agentsDir.
func agentsLockPath(agentsDir string) string {
	return filepath.Join(agentsLockDir(), fmt.Sprintf("sage-lock-%d-%s.lock", os.Geteuid(), agentsLockKey(agentsDir)))
}

// ensureLockDir creates and validates the private lock directory. The /tmp
// fallback has no per-app subdirectory to create, and an existing private dir
// must be a real directory owned by the euid.
func ensureLockDir(lockDir string) error {
	if lockDir == tmpLockDir {
		return nil
	}
	euid := os.Geteuid()
	if fi, err := os.Lstat(lockDir); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("refusing non-directory lock dir %s", lockDir)
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != euid {
			return fmt.Errorf("refusing lock dir %s owned by uid %d (want %d)", lockDir, st.Uid, euid)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(lockDir, 0o700); err != nil {
				return fmt.Errorf("tightening lock dir %s: %w", lockDir, err)
			}
		}
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stating lock dir %s: %w", lockDir, err)
	}
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return fmt.Errorf("creating lock dir %s: %w", lockDir, err)
	}
	return nil
}

// acquireAgentsLock takes an exclusive advisory flock on a lock file keyed by
// effective uid and agentsDir so concurrent mutating commands serialize
// without creating agentsDir or leaving lock files inside it.
func acquireAgentsLock(agentsDir string) (func(), error) {
	lockPath := agentsLockPath(agentsDir)
	lockDir := filepath.Dir(lockPath)
	if err := ensureLockDir(lockDir); err != nil {
		return nil, err
	}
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
