package cmd

import (
	"bytes"
	"context"
	"testing"
)

// runCLI drives a fresh NewRootCmd() tree with captured stdout and stderr.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return runCLIContext(t.Context(), args...)
}

func runCLIContext(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	var outBuf, errBuf bytes.Buffer
	root := NewRootCmd()
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs(args)
	err = root.ExecuteContext(ctx)
	return outBuf.String(), errBuf.String(), err
}

// setTestHome points the process's home directory at dir for the test. On
// Windows os.UserHomeDir reads USERPROFILE and ignores HOME, so isolation that
// sets only HOME silently falls back to the runner's real profile there.
func setTestHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
