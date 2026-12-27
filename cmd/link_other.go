//go:build !windows

package cmd

import (
	"errors"
	"syscall"
)

func createDirJunction(_, _ string) error {
	return errors.New("directory junctions are only supported on Windows")
}

func isCrossDeviceErr(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}
