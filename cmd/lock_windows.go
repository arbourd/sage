//go:build windows

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileAttributeTagInfo is FILE_ATTRIBUTE_TAG_INFO.
type fileAttributeTagInfo struct {
	FileAttributes uint32
	ReparseTag     uint32
}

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
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating lock dir %s: %w", lockDir, err)
	}
	pathPtr, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, fmt.Errorf("encoding lock path %s: %w", lockPath, err)
	}
	// FILE_FLAG_OPEN_REPARSE_POINT opens the final component itself, so a
	// pre-created symlink/junction is inspected and refused rather than
	// followed (no Lstat-then-open TOCTOU).
	handle, err := windows.CreateFile(
		pathPtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("opening lock file %s: %w", lockPath, err)
	}
	var info fileAttributeTagInfo
	if err := windows.GetFileInformationByHandleEx(
		handle,
		windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("stating lock file %s: %w", lockPath, err)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("refusing symlink or junction at lock path %s", lockPath)
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("refusing non-regular lock file %s", lockPath)
	}
	if ft, err := windows.GetFileType(handle); err != nil || ft != windows.FILE_TYPE_DISK {
		_ = windows.CloseHandle(handle)
		if err != nil {
			return nil, fmt.Errorf("checking lock file type %s: %w", lockPath, err)
		}
		return nil, fmt.Errorf("refusing non-regular lock file %s", lockPath)
	}
	var ol windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &ol); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("locking %s: %w", lockPath, err)
	}
	return func() {
		var uol windows.Overlapped
		_ = windows.UnlockFileEx(handle, 0, 1, 0, &uol)
		_ = windows.CloseHandle(handle)
	}, nil
}
