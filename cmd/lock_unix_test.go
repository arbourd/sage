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

func TestAcquireAgentsLockPathIncludesEUID(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	wantPrefix := "sage-lock-" + strconv.Itoa(os.Geteuid()) + "-"
	if !strings.HasPrefix(filepath.Base(lockPath), wantPrefix) {
		t.Errorf("lock path %s missing euid prefix %q", lockPath, wantPrefix)
	}
}

func TestAcquireAgentsLockRefusesFIFO(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	_ = os.Remove(lockPath)
	if err := syscall.Mkfifo(lockPath, 0o600); err != nil {
		t.Fatalf("Mkfifo(%s): %v", lockPath, err)
	}
	t.Cleanup(func() { _ = os.Remove(lockPath) })

	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock accepted FIFO at %s", lockPath)
	}
}

func TestAcquireAgentsLockRefusesDirectory(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	_ = os.RemoveAll(lockPath)
	if err := os.Mkdir(lockPath, 0o700); err != nil {
		t.Fatalf("Mkdir(%s): %v", lockPath, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(lockPath) })

	if unlock, err := acquireAgentsLock(agentsDir); err == nil {
		unlock()
		t.Fatalf("acquireAgentsLock accepted directory at %s", lockPath)
	}
}

func TestAcquireAgentsLockTightensMode(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "agents")
	lockPath := agentsLockPath(agentsDir)
	_ = os.Remove(lockPath)
	if err := os.WriteFile(lockPath, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(lockPath, 0o666)
	t.Cleanup(func() { _ = os.Remove(lockPath) })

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
