//go:build !windows

package cmd

import (
	"context"
	"os/exec"
	"runtime"
)

// openPathOS reveals target in the OS file browser without launching apps or
// executing files (macOS: `open -R`, Linux: `xdg-open <dir>`).
func openPathOS(ctx context.Context, target string) error {
	name, args := openRevealCommand(runtime.GOOS, target)
	return exec.CommandContext(ctx, name, args...).Run()
}
