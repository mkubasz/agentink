package check_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// waiveRow runs `agentink-cli check waive` as an agent in a pane and returns the question.
func waiveRow(t *testing.T, socket, repo, row string, code int) string {
	t.Helper()

	env := map[string]string{"REX_BLOCK": "block:1", "AGENTINK_MISSION_ID": "01MAKPJQDTSX9FTZZHD7103KF6"}

	r := runCLI(socket, env, repo, "check", "waive", "INK-7", row, "--why", "no bread here", "--json")
	if r.code != code {
		t.Fatalf("waive %s: %+v, want %d", row, r, code)
	}

	var got api.CheckWaiver
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatal(err)
	}

	return got.QuestionID
}

func choose(t *testing.T, socket, question, option string) {
	t.Helper()

	if _, err := client.New(socket).ConfirmAnswer(context.Background(), question, api.ConfirmAnswerRequest{
		QuestionRev: 1, Words: option, Fields: map[string]api.AnswerField{"choice": {Kind: "choice", Value: option, Confidence: 1, Confirmed: true}},
	}); err != nil {
		t.Fatal(err)
	}
}

// The owner decides whether a row may go without a result; the status of each
// command says where that stands.
func TestCheckWaive_OwnerDecides(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, ".agentink/workflow.json", guardedWorkflow)
	writeAt(t, repo, checkSpecRel, checkSpec("INK-7", "grep -q bread "+checkCode))

	question := waiveRow(t, socket, repo, "G1", clikit.ExitPending)

	q, err := client.New(socket).Question(t.Context(), question)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(q)
	if err != nil || !strings.Contains(string(raw), "block:1") || !strings.Contains(string(raw), "01MAKPJQDTSX9FTZZHD7103KF6") {
		t.Fatalf("the question names no agent or no mission (%v): %s", err, raw)
	}

	choose(t, socket, question, "A")

	if again := waiveRow(t, socket, repo, "G1", clikit.ExitError); again != question {
		t.Fatalf("asked again on the same code: %s", again)
	}

	writeAt(t, repo, checkCode, "open late\n")

	question = waiveRow(t, socket, repo, "G1", clikit.ExitPending)
	choose(t, socket, question, "B")
	waiveRow(t, socket, repo, "G1", clikit.ExitOK)

	if r := runCLI(socket, nil, repo, "check", clikit.KeyStatus, "INK-7"); !strings.Contains(r.stdout, "waived by the owner (it was: not run)") {
		t.Fatalf("status: %+v", r)
	}

	// --all leaves the waived row alone; a run that names it ends the waiver.
	r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "--all")
	if r.code != clikit.ExitOK || !strings.Contains(r.stderr, "waived by the owner: G1") || strings.Contains(r.stdout, "G1") {
		t.Fatalf("run --all: %+v", r)
	}

	waiveRow(t, socket, repo, "G1", clikit.ExitOK)

	if r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "G1"); r.code != clikit.ExitError {
		t.Fatalf("run G1: %+v", r)
	}

	waiveRow(t, socket, repo, "G1", clikit.ExitPending)
}

// A move that lacks only the owner's answer waits for it, as `agentink-cli answer` does.
func TestCheckReady_WaitsForTheOwner(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, ".agentink/workflow.json", guardedWorkflow)
	writeAt(t, repo, checkSpecRel, strings.Replace(checkSpec("INK-7", "true"), "- [ ] 1.", "- [x] 1.", 1))

	ready := func(code int) {
		t.Helper()

		if r := runCLI(socket, nil, repo, "check", "ready", "INK-7", "--for", "done", "--status", "done"); r.code != code {
			t.Fatalf("ready: %+v, want %d", r, code)
		}
	}

	if r := runCLI(socket, nil, repo, "check", "plan", "INK-7", "--accept"); r.code != clikit.ExitOK {
		t.Fatalf("plan: %+v", r)
	}

	question := waiveRow(t, socket, repo, "G1", clikit.ExitPending)

	ready(clikit.ExitError) // the gate has no result

	if r := runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "gate"); r.code != clikit.ExitOK {
		t.Fatalf("gate: %+v", r)
	}

	ready(clikit.ExitPending)
	choose(t, socket, question, "B")
	ready(clikit.ExitOK)
}

func TestCheckSeen_FromTheCheckout(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, checkSpecRel, strings.Replace(checkSpec("INK-7", "true"), "| local | `true` |", "| browser | open the page |", 1))
	writeAt(t, repo, ".data/qa/INK-7/shop.png", "a picture")

	seen := func(code int, says string, args ...string) {
		t.Helper()

		r := runCLI(socket, nil, filepath.Join(repo, ".data"), append([]string{cmdCheck, "seen", "INK-7", "G1"}, args...)...)
		if r.code != code || !strings.Contains(r.stdout+r.stderr, says) {
			t.Fatalf("seen %v: %+v, want %d with %q", args, r, code, says)
		}
	}

	seen(clikit.ExitUsage, "--evidence", "--saw", "it is open")
	seen(clikit.ExitUsage, "--saw", "--evidence", "qa/INK-7/shop.png")
	seen(clikit.ExitError, "Fix: keep it under", "--saw", "it is open", "--evidence", "../"+checkCode)
	seen(clikit.ExitOK, api.CheckConfirmed, "--saw", "it is open", "--evidence", "qa/INK-7/shop.png")

	if row := onlyRow(t, socket, repo, "INK-7"); row.Basis != api.BasisSeen || len(row.Evidence) != 1 {
		t.Fatalf("row: %+v", row)
	}

	seen(clikit.ExitOK, api.CheckFailed, "--saw", "it is shut", "--evidence", "qa/INK-7/shop.png", "--failed")
	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckFailed, "")
}
