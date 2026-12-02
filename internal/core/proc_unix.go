//go:build unix

package core

import (
	"os/exec"
	"syscall"
)

// ownGroup gives cmd a process group of its own, killed whole when its context
// ends: an ssh to a builder or a git fetch that nix started dies with it.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// terminate stops cmd with SIGTERM when its context ends, which git answers by
// removing its lock files; killed outright, it would leave .git/index.lock and
// fail every later command. WaitDelay still kills it if it lingers.
func terminate(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
}
