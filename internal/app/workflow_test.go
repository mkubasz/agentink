package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

const colVerified = "Verified"

const customWorkflowJSON = `{
  "id": "bug-ops",
  "label": "Bug Ops",
  "stages": [
    {"id": "triage", "label": "Triage", "allowed_statuses": ["todo", "doing"], "default_status": "todo", "role": "backlog"},
    {"id": "investigate", "label": "Investigate", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "research"},
    {"id": "fix", "label": "Fix", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "development"},
    {"id": "verified", "label": "Verified", "allowed_statuses": ["done"], "default_status": "done", "terminal": true, "role": "done"}
  ],
  "transitions": [
    {"from": "triage", "to": "investigate"},
    {"from": "investigate", "to": "fix"},
    {"from": "investigate", "to": "verified", "guards": ["require_no_open_critical_questions", "require_note"]}
  ]
}`

const researchCardMD = `---
id: RESEARCH-1
title: Investigate cache stampede
step: investigate
status: doing
branch: main
updated: 2026-12-15
tags: [spec/RESEARCH-1, step/investigate, branch/main, status/doing]
---
<!-- spec-card -->

# RESEARCH-1 — Investigate cache stampede

## Summary
Track cache behavior.

## Log
- 2026-12-15 10:00 — opened
`

const opsPlanMD = `# Ops Plan

<!-- spec-queue -->
1. RESEARCH-1 — Investigate cache stampede
2. Plain item without spec id
`

func TestApp_CustomWorkflowGuardedMoveAndMalformedIsolation(t *testing.T) {
	t.Parallel()

	bugRepo := t.TempDir()
	writeFile(t, bugRepo, ".agentink/workflow.json", customWorkflowJSON)
	writeFile(t, bugRepo, "docs/specs/RESEARCH-1-cache.md", researchCardMD)
	writeFile(t, bugRepo, "docs/plans/ops.md", opsPlanMD)

	brokenRepo := t.TempDir()
	writeFile(t, brokenRepo, ".agentink/workflow.json", `{not valid json`)
	writeFile(t, brokenRepo, "docs/specs/BRK-1-card.md", stringsReplace(researchCardMD, "RESEARCH-1", "BRK-1"))

	c, _ := start(t, t.TempDir())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: "bug-ops", Path: bugRepo}); err != nil {
		t.Fatalf("register bug-ops: %v", err)
	}

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: "broken", Path: brokenRepo}); err != nil {
		t.Fatalf("register broken: %v", err)
	}

	wfResp, err := c.Workflows(ctx, "")
	if err != nil || len(wfResp.Workflows) != 2 {
		t.Fatalf("Workflows: (%+v, %v)", wfResp, err)
	}

	assertWorkflowDiagnostics(t, wfResp)

	// Ask one critical question linked to RESEARCH-1.
	qRaw := json.RawMessage(`{"kind":"decision","title":"Ship cache fix?","critical":true,"spec_id":"RESEARCH-1","options":[{"key":"A","label":"Yes"},{"key":"B","label":"No"}]}`)

	askRes, err := c.Ask(ctx, api.AskRequest{Project: "bug-ops", Question: qRaw})
	if err != nil {
		t.Fatalf("Ask critical: %v", err)
	}

	assertCustomWorkflowGuardsAndTerminal(ctx, t, c, askRes.QuestionID)
	assertMalformedWorkflowFailClosed(ctx, t, c, bugRepo, brokenRepo)
}

func assertCustomWorkflowGuardsAndTerminal(ctx context.Context, t *testing.T, c *client.Client, qid string) {
	t.Helper()

	detail, err := c.SpecDetail(ctx, "bug-ops", "RESEARCH-1")
	if err != nil || detail.Column != "Investigate" {
		t.Fatalf("SpecDetail RESEARCH-1: (%+v, %v)", detail, err)
	}

	// WF-1: move blocked by open critical question -> 409 Conflict.
	_, err = c.MoveSpec(ctx, "bug-ops", "RESEARCH-1", api.MoveSpecRequest{
		SpecHash: detail.SpecHash, Column: colVerified, Note: "ready",
	})
	assertAPIStatus(t, err, 409, "open critical guard")

	// Confirm the critical question (with boolean stamp).
	if _, err := c.ConfirmAnswer(ctx, qid, api.ConfirmAnswerRequest{
		QuestionRev: 1,
		Words:       "A",
		Fields: map[string]api.AnswerField{
			"stamp": {Kind: "stamp", Value: true, Confidence: 1, Confirmed: true},
		},
	}); err != nil {
		t.Fatalf("ConfirmAnswer: %v", err)
	}

	// Missing required note -> 400 Bad Request.
	_, err = c.MoveSpec(ctx, "bug-ops", "RESEARCH-1", api.MoveSpecRequest{
		SpecHash: detail.SpecHash, Column: colVerified,
	})
	assertAPIStatus(t, err, 400, "require_note guard")

	// Valid move with note -> 200 OK, terminal plan item updated.
	moved, err := c.MoveSpec(ctx, "bug-ops", "RESEARCH-1", api.MoveSpecRequest{
		SpecHash: detail.SpecHash, Column: colVerified, Note: "verified in test",
	})
	if err != nil || moved.Column != colVerified || moved.Status != "done" {
		t.Fatalf("MoveSpec Verified: (%+v, %v)", moved, err)
	}

	plans, err := c.Plans(ctx, "bug-ops")
	if err != nil || len(plans) != 1 || plans[0].DoneCount != 1 || !plans[0].Items[0].Terminal {
		t.Fatalf("Plans terminal tracking: (%+v, %v)", plans, err)
	}
}

func assertMalformedWorkflowFailClosed(ctx context.Context, t *testing.T, c *client.Client, bugRepo, brokenRepo string) {
	t.Helper()

	// WF-2: malformed project workflow fails closed with 409 on move.
	brkDetail, err := c.SpecDetail(ctx, "broken", "BRK-1")
	if err != nil {
		t.Fatalf("SpecDetail BRK-1: %v", err)
	}

	_, err = c.MoveSpec(ctx, "broken", "BRK-1", api.MoveSpecRequest{
		SpecHash: brkDetail.SpecHash, Column: "QA",
	})
	assertAPIStatus(t, err, 409, "malformed workflow fail-closed")

	// Deleting malformed workflow.json immediately clears cached error and allows default spec-flow move.
	if err := os.Remove(filepath.Join(brokenRepo, ".agentink", "workflow.json")); err != nil {
		t.Fatal(err)
	}

	movedBrk, err := c.MoveSpec(ctx, "broken", "BRK-1", api.MoveSpecRequest{
		SpecHash: brkDetail.SpecHash, Column: "QA",
	})
	if err != nil || movedBrk.Column != "QA" {
		t.Fatalf("MoveSpec after deleting malformed workflow.json = (%+v, %v)", movedBrk, err)
	}

	// Deleting custom workflow.json reverts GET /v1/workflows to default spec-flow.
	if err := os.Remove(filepath.Join(bugRepo, ".agentink", "workflow.json")); err != nil {
		t.Fatal(err)
	}

	wfs, err := c.Workflows(ctx, "bug-ops")
	if err != nil || len(wfs.Workflows) != 1 || wfs.Workflows[0].Definition.ID != "spec-flow" {
		t.Fatalf("Workflows after deleting custom workflow.json = (%+v, %v)", wfs, err)
	}
}

func assertWorkflowDiagnostics(t *testing.T, wfResp api.WorkflowsResponse) {
	t.Helper()

	byProj := map[string]api.ProjectWorkflow{}
	for _, w := range wfResp.Workflows {
		byProj[w.Project] = w
	}

	if byProj["bug-ops"].Error != "" || byProj["bug-ops"].Definition.ID != "bug-ops" || len(byProj["bug-ops"].Definition.Stages) != 4 {
		t.Fatalf("bug-ops workflow = %+v", byProj["bug-ops"])
	}

	if byProj["broken"].Error == "" {
		t.Fatalf("broken workflow expected diagnostic error, got %+v", byProj["broken"])
	}
}

func assertAPIStatus(t *testing.T, err error, want int, label string) {
	t.Helper()

	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != want {
		t.Fatalf("%s: err = %v, want HTTP %d", label, err, want)
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()

	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stringsReplace(s, old, repl string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if i+len(old) <= len(s) && s[i:i+len(old)] == old {
			b = append(b, repl...)
			i += len(old)

			continue
		}

		b = append(b, s[i])
		i++
	}

	return string(b)
}
