//go:build windows

package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const maxReparseDataBufferSize = 16 * 1024

// testDeviceIoControlHook allows Windows tests to simulate ioctl failures.
var testDeviceIoControlHook func(handle windows.Handle, buf []byte) error

func validateJunctionTarget(src string) (string, error) {
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return "", fmt.Errorf("resolving junction target %s: %w", src, err)
	}
	if strings.IndexByte(absSrc, 0) >= 0 {
		return "", errors.New("junction target path contains NUL byte")
	}
	clean := absSrc
	if strings.HasPrefix(clean, `\\?\`) {
		clean = strings.TrimPrefix(clean, `\\?\`)
	}
	// Refuse UNC paths (\\server\share\...).
	if strings.HasPrefix(clean, `\\`) {
		return "", fmt.Errorf("refusing UNC junction target %q", absSrc)
	}
	// Require an absolute drive-letter path (e.g. C:\...).
	if len(clean) < 3 || !((clean[0] >= 'A' && clean[0] <= 'Z') || (clean[0] >= 'a' && clean[0] <= 'z')) || clean[1] != ':' || (clean[2] != '\\' && clean[2] != '/') {
		return "", fmt.Errorf("junction target must be an absolute drive-letter path: %q", absSrc)
	}
	// Cap UTF-16 byte lengths so REPARSE_DATA_BUFFER uint16 fields cannot overflow.
	subBytes := (len(utf16.Encode([]rune(`\??\`+clean))) + 1) * 2
	printBytes := (len(utf16.Encode([]rune(clean))) + 1) * 2
	if 16+subBytes+printBytes > maxReparseDataBufferSize {
		return "", fmt.Errorf("junction target path is too long: %q", clean)
	}
	return clean, nil
}

// createDirJunction creates an NTFS directory junction at dst pointing to src
// natively via DeviceIoControl(FSCTL_SET_REPARSE_POINT) and go-winio's
// EncodeReparsePoint, with no shell invocation.
func createDirJunction(src, dst string) error {
	cleanTarget, err := validateJunctionTarget(src)
	if err != nil {
		return err
	}
	buf := winio.EncodeReparsePoint(&winio.ReparsePoint{
		Target:       cleanTarget,
		IsMountPoint: true,
	})
	if err := os.Mkdir(dst, dirMode); err != nil {
		return fmt.Errorf("creating junction directory %s: %w", dst, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(dst)
		}
	}()

	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return fmt.Errorf("encoding junction path %s: %w", dst, err)
	}
	handle, err := windows.CreateFile(
		dstPtr,
		windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return fmt.Errorf("opening junction directory %s: %w", dst, err)
	}
	// LIFO: CloseHandle runs BEFORE the outer os.Remove(dst) cleanup defer.
	defer func() { _ = windows.CloseHandle(handle) }()

	if testDeviceIoControlHook != nil {
		if err := testDeviceIoControlHook(handle, buf); err != nil {
			return err
		}
	} else {
		var bytesReturned uint32
		if err := windows.DeviceIoControl(
			handle,
			windows.FSCTL_SET_REPARSE_POINT,
			&buf[0],
			uint32(len(buf)),
			nil,
			0,
			&bytesReturned,
			nil,
		); err != nil {
			return fmt.Errorf("setting reparse point on %s -> %s: %w", dst, cleanTarget, err)
		}
	}
	cleanup = false
	return nil
}

func isCrossDeviceErr(err error) bool {
	return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}
