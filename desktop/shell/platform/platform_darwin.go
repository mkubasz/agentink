package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

type darwin struct{}

// Current is the Platform of the running OS.
func Current() Platform { return darwin{} }

// PrepareChild puts the hub in its own process group (macOS has no parent-death signal; the
// shell stops the hub on exit) and stops it with SIGTERM.
func (darwin) PrepareChild(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func (darwin) ChildStarted(*exec.Cmd) error { return nil }

// DataDir is ~/Library/Application Support/appID.
func (darwin) DataDir(appID string) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(user, "Library", "Application Support", appID), nil
}

func (darwin) QuitSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

func (darwin) ExeSuffix() string { return "" }
