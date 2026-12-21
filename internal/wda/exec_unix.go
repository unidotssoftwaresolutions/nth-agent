//go:build darwin || linux

package wda

import (
	"os/exec"
	"syscall"
)

// endTogether gives cmd a process group of its own, and ends all of it when its time is over.
func endTogether(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
