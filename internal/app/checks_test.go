package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const guardedWorkflow = `{"id":"shop-flow","label":"Shop Flow","stages":[
{"id":"plan","label":"Plan","allowed_statuses":["doing"]},
{"id":"build","label":"Build","allowed_statuses":["doing"]},
{"id":"gate","label":"Gate","allowed_statuses":["doing"]},
{"id":"over","label":"Over","allowed_statuses":["doing","done"],"terminal":true}],
"transitions":[
{"from":"*","to":"plan"},
{"from":"*","to":"build","guards":["require_accepted_plan"]},
{"from":"*","to":"gate","guards":["require_current_checks"]},
{"from":"*","to":"over","guards":["require_current_checks"]}],
"checks":{"gate_command":"just gate"}}`

const guardedSpec = `---
id: SHOP-1
title: A shop that opens
step: plan
status: doing
updated: 2026-12-24
---
<!-- spec-card -->

# SHOP-1 — A shop that opens

## Plan

- [x] 1. The shop opens — proved by ` + "`just test`" + `

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The shop is open | local | ` + "`just open`" + ` | — |

## Log
- 2026-12-24 10:00 — spec opened
`

func gitCommit(t *testing.T, repo string) {
	t.Helper()

	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "maintenance.auto=false", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "a shop"}} {
		if out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// startGuarded is a hub with one project in repo, whose workflow has guards.
func startGuarded(t *testing.T, dataDir, repo string) (*client.Client, *app.App) {
	t.Helper()

	writeFile(t, repo, ".agentink/workflow.json", guardedWorkflow)
	writeFile(t, repo, "docs/specs/SHOP-1-a-shop.md", guardedSpec)
	writeFile(t, repo, "app.txt", "open\n")
	gitCommit(t, repo)

	c, a := start(t, dataDir)
	if _, err := c.RegisterProject(t.Context(), api.RegisterProjectRequest{Slug: testProject, Path: repo}); err != nil {
		t.Fatal(err)
	}

	return c, a
}

// What was accepted and shown is the same after a restart, and so is what is refused.
func TestChecks_SurviveRestart(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dataDir, repo := t.TempDir(), t.TempDir()

	c, a := startGuarded(t, dataDir, repo)

	move(t, c, "Build")

	checks, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil || len(checks.Rows) != 2 || checks.AcceptedAt == nil {
		t.Fatalf("checks: %+v, %v", checks, err)
	}

	confirmRows(t, c, checks)
	move(t, c, "Gate")

	if got, err := c.Ready(ctx, testProject, "SHOP-1", api.ReadyRequest{Folder: repo, For: "over"}); err != nil || got.Stored != "SpecDoneAccepted" {
		t.Fatalf("ready: %+v, %v", got, err)
	}

	writeFile(t, repo, "app.txt", "closed\n")

	waiveRow(t, c, repo, "G1")

	before, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil || before.Rows[1].State != api.CheckWaived {
		t.Fatalf("the owner's yes waived nothing: %+v, %v", before.Rows, err)
	}

	refusedBefore := refusedMove(t, c)

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	c, _ = start(t, dataDir)

	after, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("after a restart: %v\n%+v\nwant\n%+v", err, after, before)
	}

	if got := refusedMove(t, c); !reflect.DeepEqual(got, refusedBefore) || len(got.Missing) != 1 {
		t.Fatalf("after a restart: %+v\nwant %+v", got, refusedBefore)
	}
}

// The panel hears when a row or a plan may read otherwise.
func TestChecks_TellThePanel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	repo := t.TempDir()
	c, a := startGuarded(t, t.TempDir(), repo)

	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	t.Cleanup(cancel)

	heard := subscribeSSE(ctx, t, srv.URL+"/v1/events")

	move(t, c, "Build")
	waitForSSEEvent(t, heard, "spec_checks_changed", testProject)

	checks, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil {
		t.Fatal(err)
	}

	confirmRows(t, c, checks)

	for range checks.Rows {
		waitForSSEEvent(t, heard, "spec_checks_changed", testProject)
	}

	writeFile(t, repo, "app.txt", "closed\n")
	waiveRow(t, c, repo, "G1")
	waitForSSEEvent(t, heard, "spec_checks_changed", testProject)

	round := api.ReviewRoundRequest{Folder: repo, Round: 1, Scope: api.ReviewFull, Model: "opus", Findings: []api.ReviewFinding{}}
	if _, err := c.ReviewRound(ctx, testProject, "SHOP-1", round); err != nil {
		t.Fatal(err)
	}

	waitForSSEEvent(t, heard, "spec_checks_changed", testProject)

	if got, err := c.ReviewReport(ctx, testProject, "SHOP-1"); err != nil || len(got.Rounds) != 1 {
		t.Fatalf("report: %+v, %v", got, err)
	}

	// The flow closes a spec with a question to the hub and no move.
	if checks, err = c.SpecChecks(ctx, testProject, "SHOP-1", repo); err != nil {
		t.Fatal(err)
	}

	confirmRows(t, c, checks)

	for range checks.Rows {
		waitForSSEEvent(t, heard, "spec_checks_changed", testProject)
	}

	if got, err := c.Ready(ctx, testProject, "SHOP-1", api.ReadyRequest{Folder: repo, For: "over"}); err != nil || got.Stored == "" {
		t.Fatalf("ready: %+v, %v", got, err)
	}

	waitForSSEEvent(t, heard, "spec_checks_changed", testProject)
}

// What only the owner may do has no route that an agent can reach.
func TestOwnerRoutes_WebOnly(t *testing.T) {
	t.Parallel()

	t.Run("a check passed by hand", passOnlyInThePanel)
	t.Run("the improvement runs", improveOnlyInThePanel)
	t.Run("the judge's instructions", judgeOnlyInThePanel)
}

func passOnlyInThePanel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo := t.TempDir()

	c, a := startGuarded(t, t.TempDir(), repo)

	checks, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil {
		t.Fatal(err)
	}

	body, err := json.Marshal(api.PassCheckRequest{
		Folder: repo, Fingerprint: checks.Fingerprint, Identity: checks.Rows[1].Identity, Outcome: api.CheckConfirmed, Reason: "I looked",
	})
	if err != nil {
		t.Fatal(err)
	}

	const pass = "/v1/projects/" + testProject + "/specs/SHOP-1/checks/G1/pass"

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, pass, bytes.NewReader(body)))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("on the socket: %d %s", rec.Code, rec.Body)
	}

	if rec := doWebReqWithRemote(t, a, http.MethodPost, pass, "192.0.2.7:4242", intJSONContentType, string(body)); rec.Code != http.StatusForbidden {
		t.Fatalf("from another machine: %d %s", rec.Code, rec.Body)
	}

	if rec := doLoopbackWebReq(t, a, http.MethodPost, pass, intJSONContentType, string(body)); rec.Code != http.StatusOK {
		t.Fatalf("in the panel: %d %s", rec.Code, rec.Body)
	}

	if checks, err = c.SpecChecks(ctx, testProject, "SHOP-1", repo); err != nil || checks.Rows[1].State != api.CheckConfirmed || checks.Rows[1].Basis != api.BasisOwner {
		t.Fatalf("checks: %+v, %v", checks, err)
	}

	move(t, c, "Build")
	confirmRows(t, c, checks)

	spec, err := c.SpecDetail(ctx, testProject, "SHOP-1")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.MoveSpec(ctx, testProject, "SHOP-1", api.MoveSpecRequest{SpecHash: spec.SpecHash, Column: "Over", Status: testStageDone}); err != nil {
		t.Fatal(err)
	}

	if rec := doLoopbackWebReq(t, a, http.MethodPost, pass, intJSONContentType, string(body)); rec.Code != http.StatusConflict {
		t.Fatalf("on a closed spec: %d %s", rec.Code, rec.Body)
	}
}

// Improvement runs send the owner's decisions to a model: agents cannot start, read
// or decide them.
func improveOnlyInThePanel(t *testing.T) {
	t.Parallel()

	_, a := start(t, t.TempDir())

	const (
		runs     = "/v1/improve/runs"
		settings = "/v1/improve/settings"
	)

	for _, route := range [][2]string{
		{http.MethodPost, runs},
		{http.MethodGet, runs},
		{http.MethodGet, runs + "/imp-1"},
		{http.MethodPost, runs + "/imp-1/stop"},
		{http.MethodPost, runs + "/imp-1/proposals/1/accept"},
		{http.MethodPost, runs + "/imp-1/proposals/1/reject"},
		{http.MethodGet, settings},
		{http.MethodPut, settings},
		{http.MethodGet, "/v1/improve/preview"},
	} {
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), route[0], route[1], strings.NewReader("{}")))

		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "imp-1") {
			t.Errorf("%s on the socket: %d %s", route, rec.Code, rec.Body)
		}

		if rec := doWebReqWithRemote(t, a, route[0], route[1], "192.0.2.7:4242", intJSONContentType, "{}"); rec.Code != http.StatusForbidden {
			t.Errorf("%s from another machine: %d %s", route, rec.Code, rec.Body)
		}
	}
}

// waiveRow asks the owner to let the row go, and the owner does.
func waiveRow(t *testing.T, c *client.Client, repo, row string) {
	t.Helper()

	waived, err := c.WaiveCheck(t.Context(), testProject, "SHOP-1", row, api.WaiveCheckRequest{Folder: repo, Why: "no key here"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.ConfirmAnswer(t.Context(), waived.QuestionID, api.ConfirmAnswerRequest{
		QuestionRev: 1, Words: "B", Fields: map[string]api.AnswerField{choiceField: {Kind: choiceField, Value: "B", Confidence: 1, Confirmed: true}},
	}); err != nil {
		t.Fatal(err)
	}
}

// confirmRows records that every row passed on the code as checks has it.
func confirmRows(t *testing.T, c *client.Client, checks api.SpecChecks) {
	t.Helper()

	for _, row := range checks.Rows {
		if _, err := c.RecordCheck(context.Background(), checks.Project, checks.SpecID, row.ID, api.RecordCheckRequest{
			ResultID: eventlog.NewID(time.Now()), Folder: checks.Folder, Identity: row.Identity,
			Basis: api.BasisRan, Outcome: api.CheckConfirmed, Fingerprint: checks.Fingerprint,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func move(t *testing.T, c *client.Client, column string) {
	t.Helper()

	if err := tryMove(t, c, column, ""); err != nil {
		t.Fatalf("-> %s: %v", column, err)
	}
}

func tryMove(t *testing.T, c *client.Client, column, folder string) error {
	t.Helper()

	spec, err := c.SpecDetail(context.Background(), testProject, "SHOP-1")
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.MoveSpec(context.Background(), testProject, "SHOP-1", api.MoveSpecRequest{SpecHash: spec.SpecHash, Column: column, Folder: folder})

	return err
}

func refusedMove(t *testing.T, c *client.Client) api.CheckRefusal {
	t.Helper()

	var refused *client.APIError
	if err := tryMove(t, c, "Over", ""); !errors.As(err, &refused) || refused.Status != 409 || refused.Refusal == nil {
		t.Fatalf("got %v, want a refusal", err)
	}

	return *refused.Refusal
}

// A folder that is no checkout of the project judges nothing.
func TestChecks_FolderOfAnotherRepository(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repo, other := t.TempDir(), t.TempDir()

	for _, dir := range []string{repo, other} {
		writeFile(t, dir, ".agentink/workflow.json", guardedWorkflow)
		writeFile(t, dir, "docs/specs/SHOP-1-a-shop.md", guardedSpec)
		gitCommit(t, dir)
	}

	c, _ := start(t, t.TempDir())
	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: repo}); err != nil {
		t.Fatal(err)
	}

	assertAPIStatus(t, tryMove(t, c, "Build", other), 400, "move")

	_, err := c.AcceptPlan(ctx, testProject, "SHOP-1", other)
	assertAPIStatus(t, err, 400, "plan")

	_, err = c.Ready(ctx, testProject, "SHOP-1", api.ReadyRequest{Folder: other, For: "build"})
	assertAPIStatus(t, err, 400, "ready")

	_, err = c.Ready(ctx, testProject, "SHOP-1", api.ReadyRequest{Folder: repo, For: "nowhere"})
	assertAPIStatus(t, err, 400, "ready for no stage")

	if !strings.Contains(err.Error(), "nowhere") {
		t.Fatalf("it does not name the stage: %v", err)
	}
}
