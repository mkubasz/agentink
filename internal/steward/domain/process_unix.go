//go:build unix

package domain

import (
	"io"
	"os/exec"
	"syscall"
	"time"
)

const defaultProcessTeardownGrace = time.Second

// prepareProcessGroup places cmd in its own Unix process group so teardown
// signals reach the CLI binary and any subprocesses it spawns (ADR 0023).
func prepareProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signalProcessGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}

	_ = syscall.Kill(-pid, sig)
}

// terminateProcessGroup gracefully closes stdin, escalates to SIGTERM then
// SIGKILL against the negative process group (-pgid), and blocks until exited
// closes (after cmd.Wait) so zero orphan or zombie processes survive (ADR 0023).
func terminateProcessGroup(pid int, stdin io.Closer, exited <-chan struct{}, grace time.Duration) {
	if grace <= 0 {
		grace = defaultProcessTeardownGrace
	}

	if stdin != nil {
		_ = stdin.Close()
	}

	if waitForExit(exited, grace) {
		return
	}

	signalProcessGroup(pid, syscall.SIGTERM)

	if waitForExit(exited, grace) {
		return
	}

	signalProcessGroup(pid, syscall.SIGKILL)
	<-exited
}

func waitForExit(exited <-chan struct{}, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-exited:
		return true
	case <-timer.C:
		return false
	}
}
