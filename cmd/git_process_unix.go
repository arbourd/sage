//go:build unix

package cmd

import (
	"os/exec"
	"syscall"
)

// isolateGitProcess puts git in its own process group with a cancel that kills
// the whole group. git's transport helpers (git-remote-https) are children that
// outlive a plain kill of git and would otherwise keep the clone's stderr pipe
// and network connection open.
func isolateGitProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
