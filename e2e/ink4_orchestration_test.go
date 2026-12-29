//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	ink4SecretWords = "SECRET_ROUND_WORDS_999"
	ink4Workflow    = `{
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
    {"from": "investigate", "to": "verified", "guards": ["require_no_open_critical_questions", "require_note"]}
  ]
}`
	ink4ResearchCard = `---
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
Verify custom workflow guards and terminal tracking.

## Log
- 2026-12-15 10:00 — opened
`
	ink4Plan = `# Bug Ops Plan

<!-- spec-queue -->
1. RESEARCH-1 — Investigate cache stampede
`
	ink4Skills = `{
  "rules": [
    {
      "id": "go-docs",
      "match": {"project_types": ["go"]},
      "items": [
        {"kind": "doc", "path": "CLAUDE.md", "label": "Repo rules"},
        {"kind": "doc", "path": "missing.md", "label": "Missing doc"}
      ]
    }
  ]
}`
)

func writeFakeRexFullScript(t *testing.T, dir, logPath, stateDir string) string {
	t.Helper()

	script := `#!/bin/sh
set -e
LOG="` + logPath + `"
STATE="` + stateDir + `"
echo "$*" >> "$LOG"
if echo "$*" | grep -q "session.list"; then
  if [ -f "$STATE/session_created" ]; then
    echo '{"sessions":[{"session_id":"session:e2e1","label":"agentink-bug-ops"}]}'
  else
    echo '{"sessions":[]}'
  fi
  exit 0
fi
if echo "$*" | grep -q "session.create"; then
  cat >/dev/null
  touch "$STATE/session_created"
  echo '{"session_id":"session:e2e1","initial_windows":[{"window_id":"window:w1","block_ids":["block:b1"],"revision":1}]}'
  exit 0
fi
if echo "$*" | grep -q "session.new_window"; then
  cat >/dev/null
  echo '{"window_id":"window:w2","block_ids":["block:b2"],"revision":2}'
  exit 0
fi
if echo "$*" | grep -q "block.method"; then
  BODY=$(cat)
  if ! printf '%s' "$BODY" | grep -q '"method":"process"'; then
    echo 'Error: stream response "control-3" failed: method not found (status=404 code=method_not_found)' >&2
    exit 3
  fi
  echo '{"last_exit":null,"foreground":{"name":"agy"}}'
  exit 0
fi
if echo "$*" | grep -q "session.focus_block"; then
  cat >/dev/null
  echo '{"revision":3}'
  exit 0
fi
if echo "$*" | grep -q "client.list"; then
  cat >/dev/null
  echo '{"clients":[]}'
  exit 0
fi
if echo "$*" | grep -q "block.close"; then
  cat >/dev/null
  echo '{"block_id":"block:b1","revision":4}'
  exit 0
fi
exit 0
`

	bin := filepath.Join(dir, "fake-rex-ink4")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // test executable stub
		t.Fatal(err)
	}

	return bin
}

func seedBugOpsRepo(t *testing.T, repo string) {
	t.Helper()

	files := map[string]string{
		".agentink/workflow.json":        ink4Workflow,
		"CLAUDE.md":                      "# Bug Ops rules\n",
		"docs/specs/RESEARCH-1-cache.md": ink4ResearchCard,
		"docs/plans/bug-ops-plan.md":     ink4Plan,
	}

	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestE2E_INK4_Orchestration(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	socket := filepath.Join(dir, "hub.sock")
	bugRepo := filepath.Join(dir, "repos", "bug-ops")
	stdRepo := filepath.Join(dir, "repos", "agentink")
	rexLog := filepath.Join(dir, "rex.log")
	rexState := filepath.Join(dir, "rex-state")
	skillsFile := filepath.Join(dir, "skills.json")

	if err := os.MkdirAll(rexState, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(skillsFile, []byte(ink4Skills), 0o600); err != nil {
		t.Fatal(err)
	}

	seedBugOpsRepo(t, bugRepo)
	seedBrowserRepo(t, stdRepo)

	fakeRex := writeFakeRexFullScript(t, dir, rexLog, rexState)

	a, err := app.New(config.Config{
		DataDir:           dataDir,
		SocketPath:        socket,
		RenderOff:         true,
		ObsidianBackup:    e2eModeOff,
		RexBin:            fakeRex,
		EnableAgentLaunch: true,
		MaxActiveMissions: 4,
		SkillsFile:        skillsFile,
	}, "e2e-ink4", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	webURL, stopServers := serveUnixAndWeb(t, a, socket)
	ink := binary(t, "agentink-cli")

	env := append(os.Environ(), "AGENTINK_SOCKET="+socket, "REX_BLOCK=blk-e2e")

	mustRun(t, inkCmd(ink, "project", "add", stdRepo, "--slug", "agentink", "--orchestrator", "rex", "--type", "go"), env, stdRepo)
	mustRun(t, inkCmd(ink, "project", "add", bugRepo, "--slug", "bug-ops", "--specs-dir", "docs/specs", "--orchestrator", "rex", "--type", "go"), env, bugRepo)

	assertINK4WorkflowsAndGuards(t, ink, env, bugRepo, webURL, rexLog)
	missionID := assertINK4MissionDispatchAndStop(t, ink, env, bugRepo, webURL, rexLog)

	stopServers()

	if err := a.Close(); err != nil {
		t.Fatalf("a.Close: %v", err)
	}

	assertINK4DuckDBRebuild(t, dataDir, missionID)
}

func assertINK4WorkflowsAndGuards(t *testing.T, ink string, env []string, bugRepo, webURL, rexLog string) {
	t.Helper()

	wfResp := doHTTP(t, http.MethodGet, webURL+"/v1/workflows", nil, nil)
	defer func() { _ = wfResp.Body.Close() }()

	var wfs api.WorkflowsResponse
	if err := json.NewDecoder(wfResp.Body).Decode(&wfs); err != nil || len(wfs.Workflows) != 2 {
		t.Fatalf("GET /v1/workflows = (%+v, %v)", wfs, err)
	}

	askQ := func(title string, critical bool) string {
		qDoc, _ := json.Marshal(map[string]any{
			"kind":     "decision",
			"title":    title,
			"critical": critical,
			"options": []map[string]any{
				{"key": "A", "label": "Approve", "recommended": true},
				{"key": "B", "label": "Reject"},
			},
		})
		cmd := inkCmd(ink, "ask", "--project", "bug-ops", "--spec-id", "RESEARCH-1", "--round-id", "ink4-r1", "-", "--json")
		cmd.Stdin = bytes.NewReader(qDoc)
		out := mustRun(t, cmd, env, bugRepo)

		var res api.AskResponse
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatalf("decode ask: %v (%s)", err, string(out))
		}

		return res.QuestionID
	}

	q1 := askQ("Critical ship gate?", true)
	q2 := askQ("Follow-up metric?", false)

	// Open critical question blocks RESEARCH-1 -> Verified (409).
	specResp := doHTTP(t, http.MethodGet, webURL+"/v1/projects/bug-ops/specs/RESEARCH-1", nil, nil)

	var detail api.SpecDetail

	_ = json.NewDecoder(specResp.Body).Decode(&detail)
	_ = specResp.Body.Close()

	moveBody, _ := json.Marshal(api.MoveSpecRequest{SpecHash: detail.SpecHash, Column: "Verified", Note: "ready"})
	blockedResp := doHTTP(t, http.MethodPost, webURL+"/v1/projects/bug-ops/specs/RESEARCH-1/move", strings.NewReader(string(moveBody)), loopbackHeaders(webURL))
	_ = blockedResp.Body.Close()

	if blockedResp.StatusCode != http.StatusConflict {
		t.Fatalf("guarded move with open critical Q got %d, want 409", blockedResp.StatusCode)
	}

	// Confirm both questions atomically in one batch.
	batchBody, _ := json.Marshal(api.ConfirmBatchRequest{
		RoundID: "ink4-r1",
		Actor:   "owner",
		Answers: []api.ConfirmBatchItem{
			{
				QuestionID: q1, QuestionRev: 1, Words: "Approved — " + ink4SecretWords,
				Fields: map[string]api.AnswerField{"stamp": {Kind: "stamp", Value: true, Confidence: 1, Confirmed: true}},
			},
			{QuestionID: q2, QuestionRev: 1, Words: "A — " + ink4SecretWords},
		},
	})
	batchResp := doHTTP(t, http.MethodPost, webURL+"/v1/questions/confirm-batch", strings.NewReader(string(batchBody)), loopbackHeaders(webURL))
	_ = batchResp.Body.Close()

	if batchResp.StatusCode != http.StatusOK {
		t.Fatalf("confirm-batch status = %d, want 200", batchResp.StatusCode)
	}

	// Trailing --json AND leading --json both exit 0 on `agentink-cli answer`.
	ans1 := string(mustRun(t, inkCmd(ink, "answer", q1, "--json"), env, bugRepo))
	ans2 := string(mustRun(t, inkCmd(ink, "--json", "answer", q2), env, bugRepo))

	if !strings.Contains(ans1, q1) || !strings.Contains(ans2, q2) {
		t.Fatalf("answer outputs mismatch: %s / %s", ans1, ans2)
	}

	// Wait for single grouped Rex wake-up and verify ZERO secret words leaked.
	waitForGroupedRexWakeUp(t, rexLog, q1, q2)

	// Move RESEARCH-1 -> Verified now succeeds and marks plan done.
	mustRun(t, inkCmd(ink, "spec", "move", "RESEARCH-1", "Verified", "--project", "bug-ops", "--note", "verified e2e"), env, bugRepo)
	planOut := string(mustRun(t, inkCmd(ink, "plan", "next", "bug-ops-plan", "--project", "bug-ops"), env, bugRepo))

	if !strings.Contains(planOut, "all 1 items done") {
		t.Fatalf("expected custom terminal stage to complete plan, got: %s", planOut)
	}
}

func waitForGroupedRexWakeUp(t *testing.T, rexLog, q1, q2 string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(rexLog) //nolint:gosec // test log path
		if err == nil && strings.Contains(string(raw), q1) && strings.Contains(string(raw), q2) {
			if strings.Contains(string(raw), ink4SecretWords) {
				t.Fatalf("owner words leaked into rex wake-up:\n%s", string(raw))
			}

			sendLines := 0

			for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				if strings.HasPrefix(ln, "send ") {
					sendLines++
				}
			}

			if sendLines != 1 {
				t.Fatalf("expected 1 grouped rex send, got %d:\n%s", sendLines, string(raw))
			}

			return
		}

		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for grouped rex wake-up in %s", rexLog)
}

func assertINK4MissionDispatchAndStop(t *testing.T, ink string, env []string, bugRepo, webURL, rexLog string) string {
	t.Helper()

	prevBody, _ := json.Marshal(api.MissionPreviewRequest{Prompt: "Investigate cache"})
	prevResp := doHTTP(t, http.MethodPost, webURL+"/v1/projects/bug-ops/missions/preview", strings.NewReader(string(prevBody)), loopbackHeaders(webURL))

	var prev api.MissionPreviewResponse

	_ = json.NewDecoder(prevResp.Body).Decode(&prev)
	_ = prevResp.Body.Close()

	if prevResp.StatusCode != http.StatusOK || len(prev.Items) != 1 || len(prev.Warnings) != 1 ||
		!strings.Contains(prev.CommandPreview, "CLAUDE.md") || !strings.Contains(prev.BriefPreview, "CLAUDE.md") {
		t.Fatalf("preview = (%d, %+v)", prevResp.StatusCode, prev)
	}

	launchBody, _ := json.Marshal(api.LaunchMissionRequest{
		Prompt: "Investigate cache", SpecID: "RESEARCH-1", IdempotencyKey: "e2e-k1",
	})
	r1 := doHTTP(t, http.MethodPost, webURL+"/v1/projects/bug-ops/missions", strings.NewReader(string(launchBody)), loopbackHeaders(webURL))

	var m1 api.MissionView

	_ = json.NewDecoder(r1.Body).Decode(&m1)
	_ = r1.Body.Close()

	if r1.StatusCode != http.StatusCreated || m1.Status != "running" {
		t.Fatalf("launch 1 = (%d, %+v)", r1.StatusCode, m1)
	}

	// Idempotent duplicate returns 200 OK with same mission ID.
	r2 := doHTTP(t, http.MethodPost, webURL+"/v1/projects/bug-ops/missions", strings.NewReader(string(launchBody)), loopbackHeaders(webURL))

	var m2 api.MissionView

	_ = json.NewDecoder(r2.Body).Decode(&m2)
	_ = r2.Body.Close()

	if r2.StatusCode != http.StatusOK || m2.MissionID != m1.MissionID {
		t.Fatalf("dedup launch = (%d, %+v)", r2.StatusCode, m2)
	}

	mustRun(t, inkCmd(ink, "mission", "focus", m1.MissionID, "--json"), env, bugRepo)
	stopOut := string(mustRun(t, inkCmd(ink, "mission", "stop", m1.MissionID, "--json"), env, bugRepo))

	if !strings.Contains(stopOut, `"status": "stopped"`) {
		t.Fatalf("mission stop output = %s", stopOut)
	}

	rawLog, _ := os.ReadFile(rexLog) //nolint:gosec // test log
	if strings.Contains(string(rawLog), "session.kill") {
		t.Fatalf("Stop must never call session.kill:\n%s", string(rawLog))
	}

	return m1.MissionID
}

func assertINK4DuckDBRebuild(t *testing.T, dataDir, missionID string) {
	t.Helper()

	dbPath := profilePath(dataDir, "index.duckdb")
	if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove hub.duckdb: %v", err)
	}

	restarted, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "e2e-rebuild", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("restart app: %v", err)
	}

	if err := restarted.Close(); err != nil {
		t.Fatalf("close restarted app: %v", err)
	}

	db, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatalf("open rebuilt duckdb: %v", err)
	}
	defer func() { _ = db.Close() }()

	var status string
	if err := db.QueryRowContext(context.Background(), `SELECT status FROM missions WHERE mission_id = ?`, missionID).Scan(&status); err != nil {
		t.Fatalf("rebuilt missions row missing: %v", err)
	}

	if status != stateStopped {
		t.Fatalf("rebuilt mission status = %q, want stopped", status)
	}
}

const (
	e2eModeOff           = "off"
	e2eHeaderContentType = "Content-Type"
	e2eJSONType          = "application/json"
)

func loopbackHeaders(webURL string) map[string]string {
	return map[string]string{
		e2eHeaderContentType: e2eJSONType,
		"Origin":             webURL,
		"Sec-Fetch-Site":     "same-origin",
	}
}
