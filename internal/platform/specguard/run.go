package specguard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

const (
	// MaxTail is how much of a command's output goes with its result.
	MaxTail = 8 << 10
	// tailMargin is read before the tail, so that a secret at the cut is seen whole.
	tailMargin = 64 << 10
	// stopGrace is how long a command may take to end when it is told to.
	stopGrace = 5 * time.Second

	exitCannotRun = 126
	exitNoTool    = 127
	exitSignal    = 128 // and the signal's number, from a shell whose program was killed
	lastSignal    = 31
)

// Job is one command to run.
type Job struct {
	Root    string   // the checkout whose code the command is about
	Dir     string   // where the command runs, in Root
	Ignore  []string // paths of Root that are not its code
	Command string
	Limit   time.Duration
}

// Outcome is what a row's command showed.
type Outcome struct {
	Passed   bool
	ExitCode int
	// NotRun says why the command showed nothing; empty when it passed or failed.
	NotRun string
	// Fingerprint is the code the command started on.
	Fingerprint string
	// Tail is the end of the output, without secrets.
	Tail string
}

// Run runs a job with its whole output in log. Only exit 0 on code that stayed
// the same passes, and a command that names a Go test must also show that the
// test passed. An error means that the check could not be made at all.
func Run(ctx context.Context, j Job, log *os.File) (Outcome, error) {
	before, err := Fingerprint(ctx, j.Root, j.Ignore)
	if err != nil {
		return Outcome{}, err
	}

	out := Outcome{Fingerprint: before.ID}

	if out.ExitCode, out.NotRun, err = execute(ctx, j, log); err != nil {
		return Outcome{}, err
	}

	if out.Tail, err = tailOf(log); err != nil {
		return Outcome{}, err
	}

	if out.NotRun != "" {
		return out, nil
	}

	if out.NotRun, err = changedSince(ctx, j, before.ID); err != nil || out.NotRun != "" {
		return out, err
	}

	if out.NotRun, err = showedNothing(j.Command, out, log); err != nil {
		return Outcome{}, err
	}

	out.Passed = out.ExitCode == 0 && out.NotRun == ""

	return out, nil
}

// execute runs the command to its end, or says what ended it before.
func execute(ctx context.Context, j Job, log *os.File) (exit int, notRun string, err error) {
	limited, cancel := context.WithTimeout(ctx, j.Limit)
	defer cancel()

	cmd := exec.CommandContext(limited, "bash", "-o", "pipefail", "-c", j.Command) //nolint:gosec // the owner's plan names the command, run in the caller's own folder
	cmd.Dir = j.Dir
	cmd.Stdout, cmd.Stderr = log, log

	// A session of its own: nothing in it can wait for an answer at the caller's
	// terminal, and what the command started in it can be ended with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace

	err = cmd.Run()

	// What did not listen, or was left behind: it would answer for the code of a later run.
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	exited, isExit := errors.AsType[*exec.ExitError](err)

	switch {
	case ctx.Err() != nil:
		return 0, "it was interrupted", nil
	case limited.Err() != nil:
		return 0, fmt.Sprintf("it did not end within the limit of %s (--timeout)", j.Limit), nil
	case err == nil:
		return 0, "", nil
	case !isExit:
		return 0, "", fmt.Errorf("specguard: run the command: %w", err)
	}

	if status, ok := exited.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 0, "it was ended by a signal: " + status.Signal().String(), nil
	}

	return exited.ExitCode(), "", nil
}

// changedSince says which code changed since the fingerprint before was taken.
func changedSince(ctx context.Context, j Job, before string) (string, error) {
	after, err := Fingerprint(ctx, j.Root, j.Ignore)
	if err != nil || after.ID == before {
		return "", err
	}

	const reason = "the code changed during the run"

	files, ok := Changed(ctx, j.Root, before, after.ID)
	if !ok {
		return reason, nil
	}

	const most = 5
	if len(files) > most {
		files = append(files[:most:most], fmt.Sprintf("and %d more", len(files)-most))
	}

	return reason + ": " + strings.Join(files, ", "), nil
}

var (
	// oneTest finds the Go tests a command names one by one.
	oneTest = regexp.MustCompile(`\bgo test\b[^;&|]*?\s--?(?:test\.)?run[= ]['"]?\^(\w+)\$(?:['"\s;&|)]|$)|\bjust test-one\s+\S+\s+(\w+)`)
	noTool  = regexp.MustCompile(`(?m)([^\s:]+): (?:command )?not found$`)
)

// namedTests are the Go tests that a command names one by one.
func namedTests(command string) []string {
	var names []string

	for _, m := range oneTest.FindAllStringSubmatch(command, -1) {
		names = append(names, m[1]+m[2])
	}

	return names
}

// showedNothing says why a command that ran to its end is still no answer.
func showedNothing(command string, out Outcome, log io.ReaderAt) (string, error) {
	switch code := out.ExitCode; {
	case code == exitNoTool:
		if tool := noTool.FindStringSubmatch(out.Tail); tool != nil {
			return tool[1] + " is missing", nil
		}

		return "a tool it needs is missing", nil
	case code == exitCannotRun:
		return "a program in it cannot be run", nil
	case code > exitSignal && code <= exitSignal+lastSignal:
		return "it was ended by a signal: " + syscall.Signal(code-exitSignal).String(), nil
	}

	for _, name := range namedTests(command) {
		reason, err := testShowedNothing(name, out.ExitCode, log)
		if err != nil || reason != "" {
			return reason, err
		}
	}

	return "", nil
}

func testShowedNothing(name string, exit int, log io.ReaderAt) (string, error) {
	if exit != 0 {
		missing, err := says(log, `^test-one: no test `+name+` `)
		if missing {
			return "there is no test " + name, err
		}

		return "", err
	}

	if skipped, err := says(log, `^--- SKIP: `+name+` `); err != nil || skipped {
		return "the test " + name + " was skipped", err
	}

	if passed, err := says(log, `^--- PASS: `+name+` `); err != nil || passed {
		return "", err
	}

	return "the output has no line '--- PASS: " + name + "': there is no such test, or go test ran without -v", nil
}

// says looks for a line in the whole output.
func says(log io.ReaderAt, line string) (bool, error) {
	re, err := regexp.Compile(`(?m)` + line)
	if err != nil {
		return false, fmt.Errorf("specguard: look for a line: %w", err)
	}

	const all = 1 << 62

	r := &reader{r: io.NewSectionReader(log, 0, all)}
	found := re.MatchReader(bufio.NewReader(r))

	return found, r.err
}

// reader keeps the error that a regular expression takes for the end of the text.
type reader struct {
	r   io.Reader
	err error
}

func (r *reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = fmt.Errorf("specguard: read the output: %w", err)
	}

	return n, err //nolint:wrapcheck // a reader hands io.EOF on as it is
}

// tailOf is the end of the output as text without secrets; what was cut is said first.
func tailOf(log *os.File) (string, error) {
	info, err := log.Stat()
	if err != nil {
		return "", fmt.Errorf("specguard: the output: %w", err)
	}

	from := max(0, info.Size()-MaxTail-tailMargin)
	raw := make([]byte, info.Size()-from)

	if _, err := log.ReadAt(raw, from); err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("specguard: the output: %w", err)
	}

	text := string(raw)
	if from > 0 { // half a line at the start may be half a secret
		if _, rest, ok := strings.Cut(text, "\n"); ok {
			text = rest
		}
	}

	text = redact.Patterns(plaintext.Clean(strings.ToValidUTF8(text, "?")))
	if from == 0 && len(text) <= MaxTail {
		return text, nil
	}

	const note = "[cut: the first %d bytes of the output]\n"

	tail := textclip.Tail(text, MaxTail-len(note)-len("9223372036854775807"))

	return fmt.Sprintf(note, max(0, info.Size()-int64(len(tail)))) + tail, nil
}
