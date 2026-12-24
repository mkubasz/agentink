package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// waiveRow runs `ink check waive` as an agent in a pane and returns the question.
func waiveRow(t *testing.T, socket, repo, row string, code int) string {
	t.Helper()

	env := map[string]string{"REX_BLOCK": "block:1", "AGENTINK_MISSION_ID": "01MAKPJQDTSX9FTZZHD7103KF6"}

	r := ink(socket, env, repo, "", "check", "waive", "INK-7", row, "--why", "no bread here", "--json")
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

	question := waiveRow(t, socket, repo, "G1", exitPending)

	q, err := client.New(socket).Question(t.Context(), question)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(q)
	if err != nil || !strings.Contains(string(raw), "block:1") || !strings.Contains(string(raw), "01MAKPJQDTSX9FTZZHD7103KF6") {
		t.Fatalf("the question names no agent or no mission (%v): %s", err, raw)
	}

	choose(t, socket, question, "A")

	if again := waiveRow(t, socket, repo, "G1", exitError); again != question {
		t.Fatalf("asked again on the same code: %s", again)
	}

	writeAt(t, repo, checkCode, "open late\n")

	question = waiveRow(t, socket, repo, "G1", exitPending)
	choose(t, socket, question, "B")
	waiveRow(t, socket, repo, "G1", exitOK)

	if r := ink(socket, nil, repo, "", "check", keyStatus, "INK-7"); !strings.Contains(r.stdout, "waived by the owner (it was: not run)") {
		t.Fatalf("status: %+v", r)
	}

	// --all leaves the waived row alone; a run that names it ends the waiver.
	r := ink(socket, nil, repo, "", "check", subcmdRun, "INK-7", "--all")
	if r.code != exitOK || !strings.Contains(r.stderr, "waived by the owner: G1") || strings.Contains(r.stdout, "G1") {
		t.Fatalf("run --all: %+v", r)
	}

	waiveRow(t, socket, repo, "G1", exitOK)

	if r := ink(socket, nil, repo, "", "check", subcmdRun, "INK-7", "G1"); r.code != exitError {
		t.Fatalf("run G1: %+v", r)
	}

	waiveRow(t, socket, repo, "G1", exitPending)
}

// A move that lacks only the owner's answer waits for it, as `ink answer` does.
func TestCheckReady_WaitsForTheOwner(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, ".agentink/workflow.json", guardedWorkflow)
	writeAt(t, repo, checkSpecRel, strings.Replace(checkSpec("INK-7", "true"), "- [ ] 1.", "- [x] 1.", 1))

	ready := func(code int) {
		t.Helper()

		if r := ink(socket, nil, repo, "", "check", "ready", "INK-7", "--for", "done", "--status", "done"); r.code != code {
			t.Fatalf("ready: %+v, want %d", r, code)
		}
	}

	if r := ink(socket, nil, repo, "", "check", "plan", "INK-7", "--accept"); r.code != exitOK {
		t.Fatalf("plan: %+v", r)
	}

	question := waiveRow(t, socket, repo, "G1", exitPending)

	ready(exitError) // the gate has no result

	if r := ink(socket, nil, repo, "", "check", subcmdRun, "INK-7", "gate"); r.code != exitOK {
		t.Fatalf("gate: %+v", r)
	}

	ready(exitPending)
	choose(t, socket, question, "B")
	ready(exitOK)
}

func TestCheckSeen_FromTheCheckout(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	writeAt(t, repo, checkSpecRel, strings.Replace(checkSpec("INK-7", "true"), "| local | `true` |", "| browser | open the page |", 1))
	writeAt(t, repo, ".data/qa/INK-7/shop.png", "a picture")

	seen := func(code int, says string, args ...string) {
		t.Helper()

		r := ink(socket, nil, filepath.Join(repo, ".data"), "", append([]string{"check", "seen", "INK-7", "G1"}, args...)...)
		if r.code != code || !strings.Contains(r.stdout+r.stderr, says) {
			t.Fatalf("seen %v: %+v, want %d with %q", args, r, code, says)
		}
	}

	seen(exitUsage, "--evidence", "--saw", "it is open")
	seen(exitUsage, "--saw", "--evidence", "qa/INK-7/shop.png")
	seen(exitError, "Fix: keep it under", "--saw", "it is open", "--evidence", "../"+checkCode)
	seen(exitOK, api.CheckConfirmed, "--saw", "it is open", "--evidence", "qa/INK-7/shop.png")

	if row := onlyRow(t, socket, repo, "INK-7"); row.Basis != api.BasisSeen || len(row.Evidence) != 1 {
		t.Fatalf("row: %+v", row)
	}

	seen(exitOK, api.CheckFailed, "--saw", "it is shut", "--evidence", "qa/INK-7/shop.png", "--failed")
	wantState(t, onlyRow(t, socket, repo, "INK-7"), api.CheckFailed, "")
}
