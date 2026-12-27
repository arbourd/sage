//go:build windows

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCreateLinkJunctionMetacharacters(t *testing.T) {
	// Use a temp dir without spaces when possible.
	base := t.TempDir()
	origSymlink := symlinkFn
	symlinkFn = func(_, _ string) error { return errors.New("symlinks disabled") }
	t.Cleanup(func() { symlinkFn = origSymlink })

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	for _, name := range []string{"a&mkdir,pwned", "a%OS%", "a^b"} {
		t.Run(name, func(t *testing.T) {
			src := filepath.Join(base, "src-"+name)
			if err := os.MkdirAll(src, 0o755); err != nil {
				t.Fatalf("mkdir src: %v", err)
			}
			marker := filepath.Join(src, "SKILL.md")
			if err := os.WriteFile(marker, []byte("ok"), 0o644); err != nil {
				t.Fatalf("write marker: %v", err)
			}
			dst := filepath.Join(base, "dst-"+name)
			if err := createLink(src, dst); err != nil {
				t.Fatalf("createLink(%q): %v", name, err)
			}
			for _, pwned := range []string{
				filepath.Join(base, "pwned"),
				filepath.Join(wd, "pwned"),
				filepath.Join(os.TempDir(), "pwned"),
			} {
				if _, err := os.Lstat(pwned); err == nil {
					t.Fatalf("unexpected pwned path %s created for %q", pwned, name)
				} else if !os.IsNotExist(err) {
					t.Fatalf("Lstat(%s): %v", pwned, err)
				}
			}
			fi, err := os.Lstat(dst)
			if err != nil {
				t.Fatalf("Lstat(%s): %v", dst, err)
			}
			if !isLinkOrJunction(fi) {
				t.Fatalf("%s is not a link or junction (mode=%v)", dst, fi.Mode())
			}
			target, rerr := os.Readlink(dst)
			if rerr != nil {
				t.Fatalf("Readlink(%s): %v", dst, rerr)
			}
			cleanTarget := strings.TrimPrefix(strings.TrimPrefix(target, `\??\`), `\\?\`)
			if !samePath(cleanTarget, src) {
				t.Fatalf("junction target = %q (cleaned %q), want %q", target, cleanTarget, src)
			}
			got, err := os.ReadFile(filepath.Join(dst, "SKILL.md"))
			if err != nil {
				if errors.Is(err, windows.Errno(448)) || isUntrustedMountPointErr(err) {
					t.Skipf("environment refuses traversing newly created mount point %s: %v", dst, err)
				}
				t.Fatalf("reading through junction %s: %v", dst, err)
			}
			if string(got) != "ok" {
				t.Errorf("content = %q, want ok", got)
			}
		})
	}
}

func TestCreateDirJunctionFailureGuards(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("non-empty destination preserved", func(t *testing.T) {
		dst := filepath.Join(base, "existing")
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		keep := filepath.Join(dst, "keep.txt")
		if err := os.WriteFile(keep, []byte("intact"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := createDirJunction(src, dst); err == nil {
			t.Fatal("expected error creating junction over non-empty directory")
		}
		got, err := os.ReadFile(keep)
		if err != nil {
			t.Fatalf("existing file lost: %v", err)
		}
		if string(got) != "intact" {
			t.Errorf("content = %q, want intact", got)
		}
	})

	t.Run("failed ioctl cleans empty directory", func(t *testing.T) {
		orig := testDeviceIoControlHook
		testDeviceIoControlHook = func(_ windows.Handle, _ []byte) error {
			return errors.New("simulated ioctl failure")
		}
		t.Cleanup(func() { testDeviceIoControlHook = orig })

		dst := filepath.Join(base, "failed-ioctl")
		if err := createDirJunction(src, dst); err == nil {
			t.Fatal("expected error from simulated ioctl failure")
		}
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			t.Fatalf("expected empty junction dir %s to be removed, err=%v", dst, err)
		}
	})

	t.Run("refuses UNC target", func(t *testing.T) {
		if _, err := validateJunctionTarget(`\\server\share\skills`); err == nil || !strings.Contains(strings.ToLower(err.Error()), "unc") {
			t.Fatalf("expected UNC refusal, got %v", err)
		}
	})
}
