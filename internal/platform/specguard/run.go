package specguard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// Outcome is what running a row's command showed.
type Outcome struct {
	Passed   bool
	ExitCode int
}

// Run runs a row's command in dir and writes what it prints to log. An error
// means that the command did not run to its end, so it showed nothing.
func Run(ctx context.Context, dir, command string, log io.Writer) (Outcome, error) {
	cmd := exec.CommandContext(ctx, "bash", "-o", "pipefail", "-c", command) //nolint:gosec // the owner's plan names the command, run in the caller's own folder
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = log, log

	err := cmd.Run()
	if err == nil {
		return Outcome{Passed: true}, nil
	}

	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.Exited() {
		return Outcome{ExitCode: exit.ExitCode()}, nil
	}

	return Outcome{}, fmt.Errorf("specguard: %w", err)
}
