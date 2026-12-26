package projects

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/redact"
)

// maxReason caps what a program said when it goes into an error for the owner.
const maxReason = 300

// Git runs git in dir, or beside any repository when dir is empty. Nobody sits at
// this machine, so git asks for nothing: it fails where it would ask. The ssh command
// stays the owner's own: a session without a terminal is what keeps ssh from asking.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	return GitFed(ctx, dir, "", args...)
}

// GitFed is git with in on its standard input.
func GitFed(ctx context.Context, dir, in string, args ...string) (string, error) {
	name := args[0]

	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // fixed program; callers pass fixed subcommands, and what the hub or the owner named after "--" or checked

	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never")

	// A clone is several programs. Ending git alone would leave the one that loads.
	// Asked first, git takes its lock files away; a killed one leaves them.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if in != "" {
		cmd.Stdin = strings.NewReader(in)
	}

	err := cmd.Run()

	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // a hook that did not listen
	}

	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("git %s: %w", name, ctx.Err())
	case errors.Is(err, exec.ErrWaitDelay): // git is done, a program that a hook left is not
		return strings.TrimSpace(stdout.String()), nil
	case err != nil:
		return "", fmt.Errorf("git %s: %w", name, errors.Join(lastLines(stderr.String()), err))
	default:
		return strings.TrimSpace(stdout.String()), nil
	}
}

// lastLines is the end of what git said, where the reason stands; nil when it said
// nothing.
func lastLines(said string) error {
	said = strings.Join(strings.Fields(redact.Patterns(said)), " ")
	if said == "" {
		return nil
	}

	if r := []rune(said); len(r) > maxReason {
		said = "…" + string(r[len(r)-maxReason:])
	}

	return errors.New(said)
}
