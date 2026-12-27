//go:build windows

package cmd

import (
	"context"
	"fmt"

	"golang.org/x/sys/windows"
)

// openPathOS reveals target in Windows Explorer by invoking ShellExecuteW with
// verb "explore" on a directory only (never executing files such as .bat/.exe).
func openPathOS(_ context.Context, target string) error {
	dir := revealDir(target)
	verb, err := windows.UTF16PtrFromString("explore")
	if err != nil {
		return err
	}
	dirPtr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return fmt.Errorf("encoding path %q: %w", dir, err)
	}
	return windows.ShellExecute(0, verb, dirPtr, nil, nil, windows.SW_SHOWNORMAL)
}
