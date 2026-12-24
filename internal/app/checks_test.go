package app_test

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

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

	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "a shop"}} {
		if out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// What was accepted and shown is the same after a restart, and so is what is refused.
func TestChecks_SurviveRestart(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dataDir, repo := t.TempDir(), t.TempDir()

	writeFile(t, repo, ".agentink/workflow.json", guardedWorkflow)
	writeFile(t, repo, "docs/specs/SHOP-1-a-shop.md", guardedSpec)
	writeFile(t, repo, "app.txt", "open\n")
	gitCommit(t, repo)

	c, a := start(t, dataDir)
	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: repo}); err != nil {
		t.Fatal(err)
	}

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

	before, err := c.SpecChecks(ctx, testProject, "SHOP-1", repo)
	if err != nil {
		t.Fatal(err)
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

	if got := refusedMove(t, c); !reflect.DeepEqual(got, refusedBefore) || len(got.Missing) != 2 {
		t.Fatalf("after a restart: %+v\nwant %+v", got, refusedBefore)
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
