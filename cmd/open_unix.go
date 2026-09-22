//go:build unix

package cmd

import (
	"os"
	"syscall"
)

// openOutputFile opens dst for writing (truncate/create).
// On Unix platforms, syscall.O_NOFOLLOW ensures the open atomically refuses to
// follow a symlink at the leaf destination, eliminating the TOCTOU race
// between Lstat/Remove and OpenFile.
func openOutputFile(dst string, mode os.FileMode) (*os.File, error) {
	return os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
}
