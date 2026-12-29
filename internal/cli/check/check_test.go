package check_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/cli/check"
	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/spec"
	"github.com/mkubasz/agentink/internal/cli/workspace"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	checkSpecRel = "docs/specs/INK-7-a-shop-that-opens.md"
	checkCode    = "app.txt"
	cmdCheck     = "check"
	keepLogs     = 14 * 24 * time.Hour
)

type result struct {
	code   int
	stdout string
	stderr string
}

func daemon(t *testing.T) (socket, dataDir string) {
	t.Helper()

	dataDir = t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	// Keep the socket path short for macOS's 104-byte sun_path limit.
	sockDir, err := os.MkdirTemp("", "agentink-chk-*") //nolint:usetesting // t.TempDir carries the test name, which can exceed macOS's 104-byte sun_path limit
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	socket = filepath.Join(sockDir, "d.sock")

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}

	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}

	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		_ = srv.Shutdown(ctx)
	})

	return socket, dataDir
}

func runCLI(socket string, envMap map[string]string, cwd string, args ...string) result {
	var (
		stdout, stderr bytes.Buffer
		asJSON         bool
		timeout        = clikit.DefaultTimeout
		timeoutGiven   bool
		rest           = make([]string, 0, len(args))
	)

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--timeout":
			if i+1 < len(args) {
				if d, err := time.ParseDuration(args[i+1]); err == nil {
					timeout = d
					timeoutGiven = true
				}

				i++
			}
		default:
			rest = append(rest, args[i])
		}
	}

	getenv := func(k string) string { return envMap[k] }
	env := &clikit.Env{
		Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
		Getenv: getenv, Cwd: cwd,
		Cfg:          config.Config{SocketPath: socket},
		JSON:         asJSON,
		Client:       client.New(socket),
		Timeout:      timeout,
		TimeoutGiven: timeoutGiven,
	}

	var err error

	switch rest[0] {
	case cmdCheck:
		err = check.Check(env, rest[1:])
	case "project":
		err = workspace.Project(env, rest[1:])
	case "spec":
		err = spec.Spec(env, rest[1:])
	default:
		err = clikit.Usage("unknown test command " + rest[0])
	}

	return result{code: env.Exit(err), stdout: stdout.String(), stderr: stderr.String()}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	base := []string{"-C", dir, "-c", "maintenance.auto=false", "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
	if out, err := exec.CommandContext(t.Context(), "git", append(base, args...)...).CombinedOutput(); err != nil { //nolint:gosec // test-only git on a temp repo
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// checkSpec is a spec at Developer whose gate has one local row for command.
func checkSpec(id, command string) string {
	return "---\nid: " + id + "\ntitle: A shop that opens\nstep: developer\nstatus: doing\nmode: session\nbranch: main\nrepo: shop\nupdated: 2026-12-24\ntags: [spec/" + id + "]\n---\n<!-- spec-card -->\n\n# " + id + " — A shop that opens\n\n## Plan\n\n### Tasks\n\n- [ ] 1. The shop opens — proved by `" + command + "`\n\n### Gate\n\n| # | Behaviour | Where | Command | Result |\n|---|---|---|---|---|\n| G1 | The shop is open | local | `" + command + "` | — |\n\n## Log\n- 2026-12-24 10:00 — spec opened\n"
}

func writeAt(t *testing.T, root, rel, text string) {
	t.Helper()

	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// checkRepo is a registered project with one commit: a spec and the code its row checks.
func checkRepo(t *testing.T, socket string) string {
	t.Helper()

	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeAt(t, repo, checkCode, "open\n")
	writeAt(t, repo, checkSpecRel, checkSpec("INK-7", "grep -q open "+checkCode))
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-qm", "a shop")

	if r := runCLI(socket, nil, repo, "project", "add", repo, "--slug", "shop"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	return repo
}

// onlyRow is the one plan row that `agentink-cli check status` shows for the spec in dir.
func onlyRow(t *testing.T, socket, dir, id string) api.CheckRow {
	t.Helper()

	r := runCLI(socket, nil, dir, "check", "status", id, "--json")
	if r.code != clikit.ExitOK {
		t.Fatalf("check status: %+v", r)
	}

	var got api.SpecChecks
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatal(err)
	}

	if len(got.Rows) != 1 {
		t.Fatalf("rows: %+v", got.Rows)
	}

	return got.Rows[0]
}

func wantState(t *testing.T, row api.CheckRow, state, last string) {
	t.Helper()

	if row.ID != "G1" || row.State != state || row.Last != last {
		t.Fatalf("got %s %s (last %s), want %s (last %s): %+v", row.ID, row.State, row.Last, state, last, row)
	}
}

// A row's result is recorded in the hub, holds while the code is the same, and goes
// stale with the file named once the code changed.
func TestCheckLoop_RunRecordStale(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)

	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckNotRun, "")

	if r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "G1"); r.code != clikit.ExitOK || !strings.Contains(r.stdout, api.CheckConfirmed) {
		t.Fatalf("check run: %+v", r)
	}

	row := onlyRow(t, socket, repo, "INK-7")
	wantState(t, row, api.CheckConfirmed, "")

	if row.Basis != api.BasisRan {
		t.Fatalf("basis: %+v", row)
	}

	if logs, _ := filepath.Glob(filepath.Join(repo, ".agentink", "checks", "G1-*.log")); len(logs) != 1 {
		t.Fatalf("logs: %v", logs)
	}

	// Neither the specs folder, a commit nor a new time on a file is a change of the code.
	writeAt(t, repo, "docs/specs/notes.md", "a note\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-qm", "a note")

	if err := os.Chtimes(filepath.Join(repo, checkCode), time.Time{}, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckConfirmed, "")

	writeAt(t, repo, checkCode, "closed\n")

	row = onlyRow(t, socket, repo, "INK-7")
	wantState(t, row, api.CheckStale, api.CheckConfirmed)

	if !slices.Equal(row.ChangedFiles, []string{checkCode}) {
		t.Fatalf("changed: %v", row.ChangedFiles)
	}

	if r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "G1"); r.code != clikit.ExitError || !strings.Contains(r.stdout, api.CheckFailed) {
		t.Fatalf("a red command: %+v", r)
	}

	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckFailed, "")

	// The code as it was makes the first result current again.
	writeAt(t, repo, checkCode, "open\n")
	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckConfirmed, "")
}

// A spec that exists only in a worktree of the project is judged by the worktree's text and code.
func TestCheckLoop_InAWorktree(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	tree := filepath.Join(t.TempDir(), "tree")

	gitIn(t, repo, "worktree", "add", "-q", tree)
	writeAt(t, tree, "docs/specs/INK-8-only-here.md", checkSpec("INK-8", "grep -q busy "+checkCode))
	writeAt(t, tree, checkCode, "busy\n")

	if r := runCLI(socket, nil, filepath.Join(tree, "docs"), "check", clikit.SubRun, "INK-8", "G1"); r.code != clikit.ExitOK {
		t.Fatalf("check run: %+v", r)
	}

	wantState(t, onlyRow(t, socket, tree, "INK-8"), api.CheckConfirmed, "")

	if r := runCLI(socket, nil, repo, "check", "status", "INK-8"); r.code != clikit.ExitError {
		t.Fatalf("the project's own folder has no such spec: %+v", r)
	}

	// Another repository is not a checkout of the project.
	other := t.TempDir()
	gitIn(t, other, "init", "-q")

	if r := runCLI(socket, nil, other, "check", "status", "INK-7"); r.code != clikit.ExitUnreachable {
		t.Fatalf("another repository: %+v", r)
	}

	if r := runCLI(socket, nil, other, "check", "status", "INK-7", "--project", "shop"); r.code != clikit.ExitError {
		t.Fatalf("another repository, named project: %+v", r)
	}
}

// A run that shows nothing, or a row that is not run here, says why and is never confirmed.
func TestCheckRun_WhatIsNotRun(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)

	specText := strings.Replace(checkSpec("INK-7", "echo $$ >> runs.log"), "\n## Log",
		"| G2 | The same | local | `echo $$ >> runs.log` | — |\n"+
			"| G3 | A tool | local | `no-such-tool` | — |\n"+
			"| G4 | It shows | browser, 390 px | by hand: open the shop | — |\n"+
			"| G5 | It is paid | paid, the owner starts it | `just pay` | — |\n"+
			"| G6 | It is slow | local | `sleep 600` | — |\n\n## Log", 1)
	writeAt(t, repo, checkSpecRel, strings.Replace(specText, "| — |\n\n| G2", "| — |\n| G2", 1))
	writeAt(t, repo, ".gitignore", "runs.log\n")

	old := ".agentink/checks/G1-old.log"
	writeAt(t, repo, old, "x")

	if err := os.Chtimes(filepath.Join(repo, old), time.Time{}, time.Now().Add(-keepLogs-time.Hour)); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		rows []string
		says string
	}{
		"a missing tool": {[]string{"G3"}, "not run: no-such-tool is missing"},
		"a browser row":  {[]string{"G4"}, "agentink-cli check seen INK-7 G4"},
		"an owner's row": {[]string{"G1", "G5"}, "the owner starts it"},
		"over --timeout": {[]string{"G6", "--timeout", "50ms"}, "limit of 50ms"},
		"no row like it": {[]string{"G9"}, "has no row G9"},
	} {
		r := runCLI(socket, nil, repo, append([]string{cmdCheck, clikit.SubRun, "INK-7"}, c.rows...)...)
		if r.code != clikit.ExitError || !strings.Contains(r.stdout+r.stderr, c.says) {
			t.Fatalf("%s: %+v", name, r)
		}
	}

	if r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "G1", "G2"); r.code != clikit.ExitOK || strings.Count(r.stdout, "confirmed") != 2 {
		t.Fatalf("two rows with one command: %+v", r)
	}

	if runs, err := os.ReadFile(filepath.Join(repo, "runs.log")); err != nil || strings.Count(string(runs), "\n") != 1 { //nolint:gosec // a test's own file
		t.Fatalf("one command ran %q times, %v", runs, err)
	}

	if _, err := os.Stat(filepath.Join(repo, old)); !os.IsNotExist(err) {
		t.Fatalf("an output of 14 days ago is still there: %v", err)
	}
}

// What --all cannot run is named, and it does not pass for confirmed.
func TestCheckRun_AllNamesWhatIsLeft(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	whole := checkSpec("INK-7", "grep -q open "+checkCode)
	browser := "| G4 | It shows | browser, 390 px | by hand: open the shop | — |\n"

	all := func(specText string) result {
		writeAt(t, repo, checkSpecRel, specText)

		return runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "--all")
	}

	if r := all(whole); r.code != clikit.ExitOK {
		t.Fatalf("one row that runs: %+v", r)
	}

	if r := all(strings.Replace(whole, "| — |\n", "| — |\n"+browser, 1)); r.code != clikit.ExitError ||
		!strings.Contains(r.stdout, "G1") || !strings.Contains(r.stderr, "not run here: G4 (browser, 390 px)") {
		t.Fatalf("a browser row beside it: %+v", r)
	}

	head, rest, _ := strings.Cut(whole, "| G1 ")
	_, rest, _ = strings.Cut(rest, "\n")

	if r := all(head + browser + rest); r.code != clikit.ExitError || strings.Contains(r.stdout+r.stderr, "no gate rows") ||
		!strings.Contains(r.stderr, "not run here: G4") {
		t.Fatalf("a browser row alone: %+v", r)
	}

	writeAt(t, repo, ".data/qa/INK-7/g4.png", "a picture")

	if r := runCLI(socket, nil, repo, "check", "seen", "INK-7", "G4", "--saw", "it shows", "--evidence", ".data/qa/INK-7/g4.png"); r.code != clikit.ExitOK {
		t.Fatalf("seen: %+v", r)
	}

	if r := all(head + browser + rest); r.code != clikit.ExitOK || r.stderr != "" || !strings.Contains(r.stdout, "nothing to run here") {
		t.Fatalf("a browser row that was seen: %+v", r)
	}

	if r := all(head + rest); !strings.Contains(r.stdout, "no gate rows") {
		t.Fatalf("no row: %+v", r)
	}
}

const guardedWorkflow = `{"id":"shop-flow","label":"Shop Flow","stages":[
{"id":"architect","label":"Architect","allowed_statuses":["doing"]},
{"id":"developer","label":"Developer","allowed_statuses":["doing"]},
{"id":"qa","label":"QA","allowed_statuses":["doing"]},
{"id":"done","label":"Done","allowed_statuses":["done"],"terminal":true}],
"transitions":[
{"from":"*","to":"architect"},
{"from":"*","to":"developer","guards":["require_accepted_plan"]},
{"from":"*","to":"qa","guards":["require_current_checks"]},
{"from":"*","to":"done","guards":["require_current_checks"]}],
"checks":{"gate_command":"grep -q open app.txt","owner_places":["paid"]}}`

// The plan is read without the hub; a move that is guarded asks it, and a
// refusal names the row, the file that changed and the command that helps.
func TestCheckReady_RefusalAndFix(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, ".agentink/workflow.json", guardedWorkflow)

	chk := func(socket string, code int, says string, args ...string) {
		t.Helper()

		r := runCLI(socket, nil, filepath.Join(repo, "docs"), append([]string{cmdCheck}, args...)...)
		if r.code != code || !strings.Contains(r.stdout+r.stderr, says) {
			t.Fatalf("check %v: %+v, want %d with %q", args, r, code, says)
		}
	}

	silent := filepath.Join(t.TempDir(), "no.sock")
	whole := checkSpec("INK-7", "true")

	writeAt(t, repo, checkSpecRel, strings.Replace(whole, " — proved by `true`", "", 1))
	chk(silent, clikit.ExitError, "task 1 has no proof", "plan", "INK-7")
	chk(socket, clikit.ExitError, "refused: INK-7 -> accepted plan needs 1 plan correction", "plan", "INK-7", "--accept")

	writeAt(t, repo, checkSpecRel, whole)
	chk(silent, clikit.ExitOK, "1 tasks, 1 gate rows", "plan", "INK-7")
	chk(silent, clikit.ExitOK, "ready for Architect", "ready", "INK-7", "--for", "architect")
	chk(silent, clikit.ExitUnreachable, "", "ready", "INK-7", "--for", "qa")
	chk(socket, clikit.ExitError, "Fix: ink check plan INK-7 --accept", "ready", "INK-7", "--for", "qa")
	chk(socket, clikit.ExitOK, "is accepted", "plan", "INK-7", "--accept")
	chk(socket, clikit.ExitOK, "already accepted", "plan", "INK-7", "--accept")

	writeAt(t, repo, checkSpecRel, strings.Replace(whole, "- [ ] 1.", "- [x] 1.", 1))
	chk(socket, clikit.ExitOK, "confirmed", clikit.SubRun, "INK-7", "gate")
	chk(socket, clikit.ExitOK, "ready for QA", "ready", "INK-7", "--for", "qa")

	writeAt(t, repo, checkCode, "open late\n")

	r := runCLI(socket, nil, repo, "check", "ready", "INK-7", "--for", "qa")
	lines := strings.Split(strings.TrimSpace(r.stderr), "\n")

	if r.code != clikit.ExitError || len(lines) != 3 || lines[0] != "refused: INK-7 -> QA needs 1 more result" ||
		!strings.HasPrefix(lines[1], "  gate   stale (last: confirmed ") || !strings.HasSuffix(lines[1], "changed: "+checkCode) ||
		lines[2] != "Fix: ink check run INK-7 gate" {
		t.Fatalf("refusal: %+v", r)
	}

	// The board's move is judged by the folder that it is made from.
	if r := runCLI(socket, nil, repo, "spec", "move", "INK-7", "qa", "--json"); r.code != clikit.ExitError || !strings.Contains(r.stdout, `"guard": "require_current_checks"`) {
		t.Fatalf("spec move: %+v", r)
	}

	chk(socket, clikit.ExitOK, "confirmed", clikit.SubRun, "INK-7", "--all")

	if r := runCLI(socket, nil, repo, "spec", "move", "INK-7", "qa"); r.code != clikit.ExitOK {
		t.Fatalf("spec move: %+v", r)
	}
}
