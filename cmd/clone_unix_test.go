//go:build unix

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestSpecialFileRejected_FIFO(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	tmpDir := t.TempDir()

	skillDir := filepath.Join(tmpDir, "fifo-skill")
	if err := os.MkdirAll(skillDir, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("fifo skill test"), fileMode); err != nil {
		t.Fatal(err)
	}

	fifoPath := filepath.Join(skillDir, "test.fifo")
	if err := syscall.Mkfifo(fifoPath, 0644); err != nil {
		t.Fatalf("creating test FIFO: %v", err)
	}

	// 1. Special file inside directory resource.
	r := Resource{Name: "fifo-skill", Path: "fifo-skill"}
	_, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err == nil {
		t.Fatal("expected syncResourceFromDir to fail on FIFO in skill, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported special file") && !strings.Contains(err.Error(), "FIFO") {
		t.Errorf("expected error to mention unsupported special file or FIFO, got: %v", err)
	}
	if !strings.Contains(err.Error(), "test.fifo") {
		t.Errorf("expected error to mention path 'test.fifo', got: %v", err)
	}

	// 2. Special file as single-file resource.
	rFile := Resource{Name: "fifo-file", Path: "fifo-skill/test.fifo"}
	_, err = syncResourceFromDir(agentsDir, KindCommand, tmpDir, rFile)
	if err == nil {
		t.Fatal("expected syncResourceFromDir to fail on FIFO as single-file resource, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported special file") && !strings.Contains(err.Error(), "FIFO") {
		t.Errorf("expected error to mention unsupported special file or FIFO, got: %v", err)
	}
	if !strings.Contains(err.Error(), "test.fifo") {
		t.Errorf("expected error to mention path 'test.fifo', got: %v", err)
	}
}

// TestSyncResourcePreservesSourceMode asserts the copied mode follows the source
// file's permission bits rather than a blanket default, and that directories are
// created with dirMode regardless of the process umask.
func TestSyncResourcePreservesSourceMode(t *testing.T) {
	prev := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(prev) })

	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	agentsDir := filepath.Join(home, ".agents")
	tmpDir := t.TempDir()

	skillDir := filepath.Join(tmpDir, "mode-skill")
	if err := os.MkdirAll(skillDir, dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: mode-skill\n---\n\nmode skill\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "tool.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := Resource{Name: "mode-skill", Path: "mode-skill"}
	txns, err := syncResourceFromDir(agentsDir, KindSkill, tmpDir, r)
	if err != nil {
		t.Fatalf("syncResourceFromDir: %v", err)
	}
	if err := commitAll(txns); err != nil {
		t.Fatalf("commitAll: %v", err)
	}

	installed := filepath.Join(agentsDir, "skills", "mode-skill")

	// A non-executable source must stay non-executable.
	info, err := os.Stat(filepath.Join(installed, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("SKILL.md mode = %v, want 0600", info.Mode().Perm())
	}

	// An executable source stays executable.
	info, err = os.Stat(filepath.Join(installed, "tool.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("tool.sh mode = %v, want 0755", info.Mode().Perm())
	}

	// Directories use dirMode, independent of umask.
	dirInfo, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != dirMode {
		t.Errorf("installed dir mode = %v, want %v", dirInfo.Mode().Perm(), dirMode)
	}
}
