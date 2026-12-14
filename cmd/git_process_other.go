//go:build !unix

package cmd

import "os/exec"

// isolateGitProcess leaves the default per-process cancellation on platforms
// without process groups; WaitDelay still bounds the wait for git's pipes.
func isolateGitProcess(*exec.Cmd) {}
