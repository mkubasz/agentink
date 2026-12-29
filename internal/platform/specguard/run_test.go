package specguard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const aSecret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

// runRepo is a repository with a Go module: one test passes, one is skipped, one fails.
func runRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()

	for name, text := range map[string]string{
		"go.mod":  "module shop\n\ngo 1.24\n",
		"app.txt": "open\n",
		"a_test.go": "package shop\n\nimport \"testing\"\n\nfunc TestPass(t *testing.T) {}\n" +
			"func TestSkip(t *testing.T) { t.Skip(\"no\") }\nfunc TestFail(t *testing.T) { t.Fatal(\"broken\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // fixed arguments
		cmd.Dir = root

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}

	return root
}

func runCheck(ctx context.Context, t *testing.T, root, command string, limit time.Duration) (Outcome, error) {
	t.Helper()

	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}

	defer log.Close() //nolint:errcheck // a test's own file

	return Run(ctx, Job{Root: root, Dir: root, Command: command, Limit: limit}, log)
}

func TestRun_Outcomes(t *testing.T) {
	t.Parallel()

	const testOne = `just() { echo "$SAYS"; return "${CODE:-0}"; }; `

	for name, c := range map[string]struct {
		command string
		passed  bool
		exit    int
		notRun  string // a part of the reason; empty when the command ran
		tail    string
	}{
		"exit 0":                  {command: "echo fine", passed: true, tail: "fine\n"},
		"exit 1":                  {command: "echo broken; exit 1", exit: 1, tail: "broken\n"},
		"a pipe that breaks":      {command: "false | cat", exit: 1},
		"a named test":            {command: "go test . -run '^TestPass$' -v", passed: true, tail: "--- PASS: TestPass"},
		"a failed test":           {command: "go test . -run '^TestFail$' -v", exit: 1, tail: "--- FAIL: TestFail"},
		"a skipped test":          {command: "go test . -run '^TestSkip$' -v", notRun: "TestSkip was skipped"},
		"no such test":            {command: "go test . -run '^TestGone$' -v", notRun: "TestGone"},
		"a test nobody can see":   {command: "go test . -run=^TestPass$", notRun: "-v"},
		"test-one":                {command: "SAYS='--- PASS: TestX (0.00s)'; " + testOne + "just test-one ./x TestX", passed: true},
		"test-one, skipped":       {command: "SAYS='--- SKIP: TestX (0.00s)'; " + testOne + "just test-one ./x TestX", notRun: "TestX was skipped"},
		"test-one, no such test":  {command: "CODE=1; SAYS='test-one: no test TestX in ./x'; " + testOne + "just test-one ./x TestX", exit: 1, notRun: "no test TestX"},
		"test-one, one of two":    {command: "SAYS='--- PASS: TestX (0.00s)'; " + testOne + "just test-one ./x TestX && just test-one ./x TestY", notRun: "TestY"},
		"only a subtest passed":   {command: "SAYS='    --- PASS: TestX/a (0.00s)'; " + testOne + "just test-one ./x TestX", notRun: "TestX"},
		"a missing tool":          {command: "no-such-tool --help", exit: 127, notRun: "no-such-tool is missing"},
		"a tool that cannot run":  {command: "./app.txt", exit: 126, notRun: "cannot be run"},
		"a killed shell":          {command: "kill -KILL $$", notRun: "killed"},
		"a killed program":        {command: "bash -c 'kill -TERM $$'; exit $?", exit: 143, notRun: "terminated"},
		"code changed on the way": {command: "echo shut > app.txt", notRun: "the code changed during the run: app.txt"},
		"a secret":                {command: "echo " + aSecret, passed: true, tail: "[redacted]\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := runCheck(t.Context(), t, runRepo(t), c.command, time.Minute)
			if err != nil {
				t.Fatal(err)
			}

			if got.Passed != c.passed || got.ExitCode != c.exit || (got.NotRun == "") != (c.notRun == "") ||
				!strings.Contains(got.NotRun, c.notRun) || !strings.Contains(got.Tail, c.tail) || strings.Contains(got.Tail, aSecret) {
				t.Fatalf("got %+v, want %+v", got, c)
			}

			if got.Fingerprint == "" {
				t.Fatal("a result without the code it ran on")
			}
		})
	}
}

func TestRun_LongOutput(t *testing.T) {
	t.Parallel()

	// The secret is where the cut falls, so a cut before the mask would leave half of it.
	line := strings.Repeat("x", 99) + "\n"
	text := strings.Repeat(line, 2000) + aSecret + "\n" + strings.Repeat("y", MaxTail-90) + "\nthe end\n"
	root := runRepo(t)
	from := filepath.Join(t.TempDir(), "long.txt")

	if err := os.WriteFile(from, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := runCheck(t.Context(), t, root, "cat "+from, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Tail) > MaxTail || !strings.HasSuffix(got.Tail, "\nthe end\n") || !strings.HasPrefix(got.Tail, "[cut: the first ") {
		t.Fatalf("%d bytes: %.120q", len(got.Tail), got.Tail)
	}

	if strings.Contains(got.Tail, aSecret[len(aSecret)-8:]) {
		t.Fatal("a part of the secret is left")
	}
}

func TestRun_OverTheLimit(t *testing.T) {
	t.Parallel()

	got, err := runCheck(t.Context(), t, runRepo(t), "sleep 600", 50*time.Millisecond)
	if err != nil || got.Passed || !strings.Contains(got.NotRun, "limit of 50ms") {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestRun_InterruptedLeavesNothingRunning(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	pidFile := filepath.Join(t.TempDir(), "pid")

	go func() {
		for ctx.Err() == nil {
			if text, err := os.ReadFile(pidFile); err == nil && strings.HasSuffix(string(text), "\n") { //nolint:gosec // a test's own file
				cancel()
			}

			time.Sleep(5 * time.Millisecond)
		}
	}()

	got, err := runCheck(ctx, t, runRepo(t), "sleep 600 & echo $! > "+pidFile+"; wait", time.Hour)
	if err != nil || got.Passed || !strings.Contains(got.NotRun, "interrupted") {
		t.Fatalf("got %+v, %v", got, err)
	}

	waitGone(t, pidFile)
}

// What a command leaves in the background would answer for the code of a later run.
func TestRun_EndedLeavesNothingRunning(t *testing.T) {
	t.Parallel()

	pidFile := filepath.Join(t.TempDir(), "pid")

	got, err := runCheck(t.Context(), t, runRepo(t), "sleep 600 & echo $! > "+pidFile, time.Hour)
	if err != nil || !got.Passed {
		t.Fatalf("got %+v, %v", got, err)
	}

	waitGone(t, pidFile)
}

func waitGone(t *testing.T, pidFile string) {
	t.Helper()

	text, err := os.ReadFile(pidFile) //nolint:gosec // a test's own file
	if err != nil {
		t.Fatal(err)
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil {
		t.Fatal(err)
	}

	// The system takes an ended orphan away in its own time; go test's limit bounds the wait.
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		time.Sleep(5 * time.Millisecond)
	}
}
