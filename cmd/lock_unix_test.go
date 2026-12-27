//go:build unix

package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// isolatedLockPath points the lock dir at fresh temp cache/home/runtime dirs
// and ensures the lock directory exists.
func isolatedLockPath(t *testing.T, agentsDir string) string {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	lockPath := agentsLockPath(agentsDir)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	return lockPath
}

func TestAcquireAgentsLockPathIncludesEUID(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	wantPrefix := "sage-lock-" + strconv.Itoa(os.Geteuid()) + "-"
	if !strings.HasPrefix(filepath.Base(lockPath), wantPrefix) {
		t.Errorf("lock path %s missing euid prefix %q", lockPath, wantPrefix)
	}
}

func TestAcquireAgentsLockPrefersCacheDirOverXDGRuntimeDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Fatalf("UserCacheDir: %v", err)
	}
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	wantDir := filepath.Join(cacheDir, "sage", "locks")
	if filepath.Dir(lockPath) != wantDir {
		t.Errorf("lock dir = %q, want %q", filepath.Dir(lockPath), wantDir)
	}
}

func TestAcquireAgentsLockPathIndependentOfXDGRuntimeDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Fatalf("UserCacheDir: %v", err)
	}
	agentsDir := filepath.Join(t.TempDir(), "agents")

	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	withXDG := agentsLockPath(agentsDir)
	t.Setenv("XDG_RUNTIME_DIR", "")
	withoutXDG := agentsLockPath(agentsDir)

	if withXDG != withoutXDG {
		t.Errorf("lock path changed with XDG_RUNTIME_DIR presence: %q != %q", withXDG, withoutXDG)
	}
	if wantDir := filepath.Join(cacheDir, "sage", "locks"); filepath.Dir(withXDG) != wantDir {
		t.Errorf("lock dir = %q, want %q", filepath.Dir(withXDG), wantDir)
	}
}

func TestAcquireAgentsLockUsesXDGRuntimeDirWhenCacheUnavailable(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", xdg)
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	wantDir := filepath.Join(xdg, "sage", "locks")
	if filepath.Dir(lockPath) != wantDir {
		t.Errorf("lock dir = %q, want %q", filepath.Dir(lockPath), wantDir)
	}
}

func TestAcquireAgentsLockIgnoresRelativeXDGRuntimeDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "relative-runtime")
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	want := filepath.Join(tmpLockDir, "sage-lock-"+strconv.Itoa(os.Geteuid())+"-"+agentsLockKey(agentsDir)+".lock")
	if lockPath != want {
		t.Errorf("lock path = %q, want %q", lockPath, want)
	}
}

func TestAcquireAgentsLockFallbackIgnoresSymlinkedSageDir(t *testing.T) {
	tmp := t.TempDir()
	victim := t.TempDir()
	if err := os.Symlink(victim, filepath.Join(tmp, "sage")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", tmp)

	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	if filepath.Dir(lockPath) != tmpLockDir {
		t.Fatalf("lock dir = %q, want %q (not TMPDIR/sage)", filepath.Dir(lockPath), tmpLockDir)
	}
	t.Cleanup(func() { _ = os.Remove(lockPath) })
	unlock, err := acquireAgentsLock(agentsDir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	unlock()
	if entries, err := os.ReadDir(victim); err == nil && len(entries) != 0 {
		t.Errorf("symlinked sage dir received lock files: %v", entries)
	}
	if _, err := os.Lstat(filepath.Join(tmp, "sage", "locks")); !os.IsNotExist(err) {
		t.Errorf("fallback created TMPDIR/sage/locks (err=%v)", err)
	}
}

func TestAcquireAgentsLockFallbackDeterministic(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	agentsDir := filepath.Join(t.TempDir(), "agents")

	t.Setenv("TMPDIR", t.TempDir())
	first := agentsLockPath(agentsDir)
	t.Setenv("TMPDIR", t.TempDir())
	second := agentsLockPath(agentsDir)
	if first != second {
		t.Errorf("fallback path depends on TMPDIR: %q != %q", first, second)
	}
	if filepath.Dir(first) != tmpLockDir {
		t.Errorf("fallback lock dir = %q, want %q", filepath.Dir(first), tmpLockDir)
	}
}

func TestAcquireAgentsLockRefusesFIFO(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := isolatedLockPath(t, agentsDir)
	_ = os.Remove(lockPath)
	if err := syscall.Mkfifo(lockPath, 0o600); err != nil {
		t.Fatalf("Mkfifo(%s): %v", lockPath, err)
	}

	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock accepted FIFO at %s", lockPath)
	}
}

func TestAcquireAgentsLockRefusesDirectory(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := isolatedLockPath(t, agentsDir)
	_ = os.RemoveAll(lockPath)
	if err := os.Mkdir(lockPath, 0o700); err != nil {
		t.Fatalf("Mkdir(%s): %v", lockPath, err)
	}

	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock accepted directory at %s", lockPath)
	}
}

func TestAcquireAgentsLockTightensMode(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := isolatedLockPath(t, agentsDir)
	_ = os.Remove(lockPath)
	if err := os.WriteFile(lockPath, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(lockPath, 0o666)

	unlock, err := acquireAgentsLock(agentsDir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	defer unlock()

	fi, err := os.Lstat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("lock file mode = %o, want 0600", fi.Mode().Perm())
	}
}

func TestAcquireAgentsLockRefusesSymlinkedLockDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	victim := t.TempDir()
	lockDir := agentsLockDir()
	if err := os.MkdirAll(filepath.Dir(lockDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, lockDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	agentsDir := filepath.Join(t.TempDir(), "agents")
	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock accepted symlinked lock dir %s", lockDir)
	}
	if entries, err := os.ReadDir(victim); err == nil && len(entries) != 0 {
		t.Errorf("symlinked lock dir received files: %v", entries)
	}
}

func TestAcquireAgentsLockTightensLockDirMode(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	lockDir := agentsLockDir()
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDir := filepath.Join(t.TempDir(), "agents")
	unlock, err := acquireAgentsLock(agentsDir)
	if err != nil {
		t.Fatalf("acquireAgentsLock: %v", err)
	}
	unlock()
	fi, err := os.Lstat(lockDir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("lock dir mode = %o, want 0700", fi.Mode().Perm())
	}
}
