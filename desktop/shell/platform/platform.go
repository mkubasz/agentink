// Package platform is the one place where the desktop shell's operating-system differences live
// (INK-64, ADR 0062): how a child process dies with its parent and is stopped gracefully, which
// signals mean "quit", where per-user data lives, and the executable suffix. Feature code takes a
// Platform and never checks GOOS or uses a build-tag suffix of its own.
package platform

import (
	"os"
	"os/exec"
)

// Platform hides the OS differences of the shell.
type Platform interface {
	// PrepareChild runs before cmd starts: it makes the child die with the shell and sets how
	// cmd.Cancel stops it gracefully.
	PrepareChild(cmd *exec.Cmd)
	// ChildStarted runs after cmd started (Windows assigns the child to a kill-on-close job).
	ChildStarted(cmd *exec.Cmd) error
	// DataDir is the per-user data directory of the application appID, not created yet.
	DataDir(appID string) (string, error)
	// QuitSignals are the signals that ask the shell to quit.
	QuitSignals() []os.Signal
	// ExeSuffix is appended to executable names (".exe" on Windows).
	ExeSuffix() string
}

// Stub is a Platform for tests: children are not tied to the parent, nothing is assigned,
// and data lives under Root.
type Stub struct{ Root string }

// PrepareChild does nothing.
func (Stub) PrepareChild(*exec.Cmd) {}

// ChildStarted does nothing.
func (Stub) ChildStarted(*exec.Cmd) error { return nil }

// DataDir returns Root/appID.
func (s Stub) DataDir(appID string) (string, error) {
	return s.Root + string(os.PathSeparator) + appID, nil
}

// QuitSignals returns os.Interrupt.
func (Stub) QuitSignals() []os.Signal { return []os.Signal{os.Interrupt} }

// ExeSuffix is empty.
func (Stub) ExeSuffix() string { return "" }
