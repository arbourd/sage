//go:build !unix

package cmd

import "os"

// openOutputFile opens dst for writing (truncate/create).
// On non-Unix platforms (such as Windows), O_NOFOLLOW is not supported for
// file creation. Protection against symlink traversal relies on the pre-open
// Lstat-then-remove guard under a static on-disk threat model.
func openOutputFile(dst string, mode os.FileMode) (*os.File, error) {
	return os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
}
