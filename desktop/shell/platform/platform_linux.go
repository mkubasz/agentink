package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

type linux struct{}

// Current is the Platform of the running OS.
func Current() Platform { return linux{} }

// PrepareChild makes the kernel signal the hub when the shell dies and stops it with SIGTERM.
func (linux) PrepareChild(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

func (linux) ChildStarted(*exec.Cmd) error { return nil }

// DataDir is $XDG_DATA_HOME/appID, or ~/.local/share/appID.
func (linux) DataDir(appID string) (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}

		base = filepath.Join(user, ".local", "share")
	}

	return filepath.Join(base, appID), nil
}

func (linux) QuitSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

func (linux) ExeSuffix() string { return "" }
