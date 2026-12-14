//go:build linux

package cmd

import (
	"os"
	"path/filepath"
	"strings"
)

// cloneDirInUse reports whether any live process has dir as its working
// directory or holds an open file below it. Linux exposes both through /proc;
// other platforms answer from age alone (see clone_reclaim_other.go).
func cloneDirInUse(dir string) bool {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, p := range procs {
		name := p.Name()
		if !p.IsDir() || name[0] < '0' || name[0] > '9' {
			continue
		}
		if processHoldsDir(filepath.Join("/proc", name), dir) {
			return true
		}
	}
	return false
}

func processHoldsDir(procDir, dir string) bool {
	if target, err := os.Readlink(filepath.Join(procDir, "cwd")); err == nil && pathWithinDir(target, dir) {
		return true
	}
	fds, err := os.ReadDir(filepath.Join(procDir, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if target, err := os.Readlink(filepath.Join(procDir, "fd", fd.Name())); err == nil && pathWithinDir(target, dir) {
			return true
		}
	}
	return false
}

func pathWithinDir(target, dir string) bool {
	return target == dir || strings.HasPrefix(target, dir+string(os.PathSeparator))
}
