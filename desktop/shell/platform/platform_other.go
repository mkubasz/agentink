//go:build !linux && !darwin && !windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

type other struct{}

// Current is the Platform of the running OS (a generic Unix fallback).
func Current() Platform { return other{} }

func (other) PrepareChild(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
}

func (other) ChildStarted(*exec.Cmd) error { return nil }

func (other) DataDir(appID string) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(user, ".local", "share", appID), nil
}

func (other) QuitSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

func (other) ExeSuffix() string { return "" }
