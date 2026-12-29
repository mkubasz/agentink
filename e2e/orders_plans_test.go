//go:build e2e

package e2e_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/uiserver"
	"github.com/mkubasz/agentink/internal/app"
	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	e2eOrdersProjectSlug = "agentink"
	e2eOrderArchitectID  = "ord-spec-architect"
	e2ePlanDogfoodID     = "dogfooding-hub"
	e2ePlanRoadmapID     = "q2-release-roadmap"
	e2eHealthOnTrack     = "on_track"
	e2eHealthAtRisk      = "at_risk"
	e2eModeHeuristic     = "heuristic"
	e2eModeAI            = "ai"

	e2eOrdersPlansSpecDoc = `---
id: INK-12
title: Orders and base plans backend
step: developer
status: doing
level: high
mode: session
branch: feature/orders-plans
updated: 2026-12-18
tags: [spec/INK-12, step/developer, branch/feature-orders-plans, status/doing]
---
<!-- spec-card -->

# INK-12 — Orders and base plans backend

## Summary
Durable Orders and writable Base Plans E2E fixture.
`

	e2eDogfoodingPlanDoc = `# AgentInk Dogfooding Hub Plan

Durable roadmap fixture without YAML frontmatter.

<!-- spec-queue -->
1. INK-12 — Orders and base plans backend

## Progress
- 2026-12-18 — E2E fixture seeded.
`
)

type e2eOrdersCompleter struct {
	provider string
	model    string
	output   string
}

func (f e2eOrdersCompleter) Complete(
	_ context.Context,
	_, _, _, _ string,
) (output, usedProvider, usedModel string, err error) {
	return f.output, f.provider, f.model, nil
}

func TestE2E_OrdersAndPlans(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	socket := filepath.Join(dir, "hub.sock")
	repo := filepath.Join(dir, "repos", e2eOrdersProjectSlug)

	seedOrdersPlansRepo(t, repo)

	a, err := app.New(config.Config{
		DataDir:        dataDir,
		SocketPath:     socket,
		RenderOff:      true,
		ObsidianBackup: e2eModeOff,
		RexBin:         e2eModeOff,
	}, "e2e-orders-plans", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	webURL, stopServers := serveUnixAndWeb(t, a, socket)
	ink := binary(t, "agentink-cli")

	env := append(os.Environ(), "AGENTINK_SOCKET="+socket)

	mustRun(t, inkCmd(ink, "project", "add", repo, "--slug", e2eOrdersProjectSlug, "--orchestrator", "rex", "--type", "go"), env, repo)

	assertOrdersPlansWebAssets(t)
	assertOrdersE2EFlow(t, a, dataDir, socket, webURL)

	createdHash, dogfoodHash := assertBasePlansE2EFlow(t, repo, webURL)

	stopServers()

	if err := a.Close(); err != nil {
		t.Fatalf("a.Close: %v", err)
	}

	assertOrdersAndPlansRestartSurvival(t, dataDir, createdHash, dogfoodHash)
	assertFreshOrdersSeedDefaultsAndNoResurrection(t)
	assertOrdersAndPlansHTTPAllowAnyGuards(t, repo)
}

func seedOrdersPlansRepo(t *testing.T, repo string) {
	t.Helper()

	files := []struct {
		rel  string
		body string
		perm os.FileMode
	}{
		{"docs/specs/INK-12-orders-plans.md", e2eOrdersPlansSpecDoc, 0o644},
		{"docs/plans/dogfooding-hub.md", e2eDogfoodingPlanDoc, 0o644},
	}

	for _, f := range files {
		full := filepath.Join(repo, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}

		if err := os.WriteFile(full, []byte(f.body), f.perm); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

// assertOrdersPlansWebAssets checks the UI assets as the desktop shell serves them (INK-54, ADR 0057);
// the hub itself serves no UI. The shell's handler needs a hub socket only for /v1/ proxying, which
// these asset routes never reach.
func assertOrdersPlansWebAssets(t *testing.T) {
	t.Helper()

	shell := httptest.NewServer(uiserver.Handler(uiserver.Options{HubSocket: filepath.Join(t.TempDir(), "unused.sock")}))
	t.Cleanup(shell.Close)

	webURL := shell.URL

	assets := []struct {
		path          string
		forbidSubstr  string
		requireSubstr string
	}{
		{"/", "orders-local-badge", "/assets/styles.css"},
		{"/assets/styles.css", "", ".kanban-collapsed-dock"},
		{"/assets/app/orders.js", "", "/v1/orders"},
	}

	for _, tc := range assets {
		resp := doHTTP(t, http.MethodGet, webURL+tc.path, nil, nil)

		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if err != nil {
			t.Fatalf("read %s: %v", tc.path, err)
		}

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", tc.path, resp.StatusCode)
		}

		if csp := resp.Header.Get("Content-Security-Policy"); csp == "" {
			t.Fatalf("GET %s missing Content-Security-Policy header", tc.path)
		}

		body := string(raw)
		if tc.forbidSubstr != "" && strings.Contains(body, tc.forbidSubstr) {
			t.Fatalf("GET %s unexpectedly contains %q", tc.path, tc.forbidSubstr)
		}

		if tc.requireSubstr != "" && !strings.Contains(body, tc.requireSubstr) {
			t.Fatalf("GET %s missing expected content %q", tc.path, tc.requireSubstr)
		}
	}
}

func assertOrdersE2EFlow(t *testing.T, a *app.App, dataDir, socket, webURL string) {
	t.Helper()

	// Fresh DataDir starts uninitialized and empty over both TCP and UDS.
	var initial api.OrdersListResponse
	doJSONDecode(t, http.MethodGet, webURL+"/v1/orders", nil, nil, http.StatusOK, &initial)

	if initial.Initialized || len(initial.Orders) != 0 {
		t.Fatalf("fresh TCP GET /v1/orders = %+v, want initialized=false orders=[]", initial)
	}

	var udsInitial api.OrdersListResponse
	doUnixJSONDecode(t, socket, http.MethodGet, "/v1/orders", http.StatusOK, &udsInitial)

	if udsInitial.Initialized || len(udsInitial.Orders) != 0 {
		t.Fatalf("fresh UDS GET /v1/orders = %+v, want initialized=false orders=[]", udsInitial)
	}

	assertLegacyImportAndFileMode(t, dataDir, webURL)
	assertOrdersPartialUpdateAndClear(t, webURL)
	assertOrdersHeuristicAndAIRuns(t, a, webURL)
	assertOrdersRejectAndPromote(t, webURL)
	assertOrdersDeleteContentTypeGuard(t, webURL)
}

func assertLegacyImportAndFileMode(t *testing.T, dataDir, webURL string) {
	t.Helper()

	// Legacy localStorage camelCase payload with customized ord-spec-architect + 1 malformed entry.
	legacyPayload := `{
		"seed_defaults": true,
		"orders": [
			{
				"id": "ord-spec-architect",
				"name": "Custom Spec Architect",
				"role": "Architect · Custom",
				"tags": ["spec-flow", "adr"],
				"version": "v3",
				"score": 90,
				"passRate": "1/1",
				"model": "claude-opus-4-6",
				"prompt": "You are the custom architect for {{project}}.",
				"rubric": ["Cites verified file:line paths", {"name": "Lists rollback cost", "weight": 40}],
				"goldenTests": [
					{
						"id": "gt-1",
						"input": "Draft contract for new API",
						"expected": "Includes status codes and CAS rule",
						"prodStatus": "PASS",
						"candStatus": "PASS"
					}
				],
				"pipeline": {
					"stage": 1,
					"candidateVer": "v4-rc1",
					"candidateScore": 92,
					"candidatePassRate": "1/1",
					"candidatePrompt": "You are the custom architect for {{project}}.",
					"feedbackLog": [{"text": "Keep concise", "at": "2026-12-18T09:00:00Z"}]
				}
			},
			{
				"id": "ord-malformed",
				"prompt": "Missing required name"
			}
		]
	}`

	var imp api.ImportOrdersResponse
	doJSONDecode(t, http.MethodPost, webURL+"/v1/orders/import", strings.NewReader(legacyPayload), loopbackHeaders(webURL), http.StatusOK, &imp)

	if !imp.Initialized || imp.Imported != 1 || len(imp.Skipped) != 1 || len(imp.Orders) != 1 {
		t.Fatalf("POST /v1/orders/import = %+v, want initialized=true imported=1 skipped=1 orders=1", imp)
	}

	got := imp.Orders[0]
	if got.ID != e2eOrderArchitectID || got.Name != "Custom Spec Architect" || got.PassRate != "1/1" ||
		len(got.Rubric) != 2 || len(got.GoldenTests) != 1 || got.GoldenTests[0].ProdStatus != "PASS" {
		t.Fatalf("imported camelCase order mismatch: %+v", got)
	}

	ordersFile := profilePath(dataDir, "orders.json")

	info, err := os.Stat(ordersFile)
	if err != nil {
		t.Fatalf("stat %s: %v", ordersFile, err)
	}

	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("orders.json mode = %#o, want 0600", perm)
	}
}

func assertOrdersPartialUpdateAndClear(t *testing.T, webURL string) {
	t.Helper()

	// Partial PUT updates prompt while preserving tags, rubric, and golden_tests.
	var partial api.OrderResponse
	doJSONDecode(
		t,
		http.MethodPut,
		webURL+"/v1/orders/"+e2eOrderArchitectID,
		strings.NewReader(`{"prompt":"Updated architect brief for {{project}} with CAS rules."}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&partial,
	)

	if partial.Order.Prompt != "Updated architect brief for {{project}} with CAS rules." {
		t.Fatalf("partial PUT prompt = %q", partial.Order.Prompt)
	}

	if len(partial.Order.Tags) != 2 || len(partial.Order.Rubric) != 2 || len(partial.Order.GoldenTests) != 1 {
		t.Fatalf("partial PUT clobbered omitted collections: %+v", partial.Order)
	}

	// Explicit empty golden_tests slice clears golden_tests while preserving tags and rubric.
	var cleared api.OrderResponse
	doJSONDecode(
		t,
		http.MethodPut,
		webURL+"/v1/orders/"+e2eOrderArchitectID,
		strings.NewReader(`{"golden_tests":[]}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&cleared,
	)

	if len(cleared.Order.GoldenTests) != 0 {
		t.Fatalf("explicit clear golden_tests = %+v, want empty", cleared.Order.GoldenTests)
	}

	if len(cleared.Order.Tags) != 2 || len(cleared.Order.Rubric) != 2 {
		t.Fatalf("explicit clear golden_tests unexpectedly altered tags/rubric: %+v", cleared.Order)
	}
}

func assertOrdersHeuristicAndAIRuns(t *testing.T, a *app.App, webURL string) {
	t.Helper()

	// Zero-value Config{} defaults to deterministic heuristic evaluation without spawning host CLIs.
	var heur api.RunOrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders/"+e2eOrderArchitectID+"/run",
		strings.NewReader(`{}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&heur,
	)

	if heur.Run.Mode != e2eModeHeuristic || heur.Order.Pipeline.LastRunMode != e2eModeHeuristic || heur.Order.Pipeline.Stage != 4 {
		t.Fatalf("heuristic run = (%+v, stage=%d mode=%q)", heur.Run, heur.Order.Pipeline.Stage, heur.Order.Pipeline.LastRunMode)
	}

	// Inject deterministic fake completer via SetOrdersCompleter and run in AI mode.
	a.SetOrdersCompleter(e2eOrdersCompleter{
		provider: "fake-ai",
		model:    "fake-haiku",
		output:   `{"candidate_prompt":"Refined AI architect brief for {{project}} citing rollback steps.","rationale":"Added explicit rollback verification.","candidate_score":97,"golden_results":[]}`,
	})

	var aiRun api.RunOrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders/"+e2eOrderArchitectID+"/run",
		strings.NewReader(`{"mode":"auto"}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&aiRun,
	)

	if aiRun.Run.Mode != e2eModeAI || aiRun.Run.ProviderID != "fake-ai" || aiRun.Run.Model != "fake-haiku" {
		t.Fatalf("AI run meta = %+v", aiRun.Run)
	}

	if aiRun.Order.Pipeline.LastRunMode != e2eModeAI || aiRun.Order.Pipeline.Stage != 4 {
		t.Fatalf("AI run pipeline = %+v", aiRun.Order.Pipeline)
	}
}

func assertOrdersRejectAndPromote(t *testing.T, webURL string) {
	t.Helper()

	// Reject with feedback moves stage to 2 and records feedback without changing version.
	var rejected api.OrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders/"+e2eOrderArchitectID+"/decision",
		strings.NewReader(`{"action":"reject","feedback":"Cite rollback steps explicitly"}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&rejected,
	)

	if rejected.Order.Version != "v3" || rejected.Order.Pipeline.Stage != 2 {
		t.Fatalf("reject decision state = (ver=%q stage=%d)", rejected.Order.Version, rejected.Order.Pipeline.Stage)
	}

	if len(rejected.Order.Pipeline.FeedbackLog) == 0 || rejected.Order.Pipeline.FeedbackLog[0].Text != "Cite rollback steps explicitly" {
		t.Fatalf("reject decision feedback_log = %+v", rejected.Order.Pipeline.FeedbackLog)
	}

	// Re-run AI cycle to reach stage 4, then promote to bump version and prepend history.
	var aiRun2 api.RunOrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders/"+e2eOrderArchitectID+"/run",
		strings.NewReader(`{"mode":"ai"}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&aiRun2,
	)

	if aiRun2.Order.Pipeline.Stage != 4 {
		t.Fatalf("second AI run stage = %d, want 4", aiRun2.Order.Pipeline.Stage)
	}

	var promoted api.OrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders/"+e2eOrderArchitectID+"/decision",
		strings.NewReader(`{"action":"promote"}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&promoted,
	)

	if promoted.Order.Version != "v4" || promoted.Order.Pipeline.Stage != 1 || promoted.Order.Score != 97 {
		t.Fatalf("promote decision header = (ver=%q stage=%d score=%d)", promoted.Order.Version, promoted.Order.Pipeline.Stage, promoted.Order.Score)
	}

	if !strings.Contains(promoted.Order.Prompt, "Refined AI architect brief") ||
		len(promoted.Order.History) == 0 || promoted.Order.History[0].Ver != "v4" {
		t.Fatalf("promote decision body/history = %+v", promoted.Order)
	}
}

func assertOrdersDeleteContentTypeGuard(t *testing.T, webURL string) {
	t.Helper()

	var created api.OrderResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/orders",
		strings.NewReader(`{"id":"ord-ephemeral","name":"Ephemeral Order","prompt":"Temporary prompt"}`),
		loopbackHeaders(webURL),
		http.StatusCreated,
		&created,
	)

	// TCP DELETE without Content-Type: application/json must return 415.
	noCTHeaders := loopbackHeaders(webURL)
	delete(noCTHeaders, e2eHeaderContentType)

	noCTResp := doHTTP(t, http.MethodDelete, webURL+"/v1/orders/ord-ephemeral", nil, noCTHeaders)
	_ = noCTResp.Body.Close()

	if noCTResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("TCP DELETE without Content-Type = %d, want 415", noCTResp.StatusCode)
	}

	var delRes api.DeleteOrderResponse
	doJSONDecode(t, http.MethodDelete, webURL+"/v1/orders/ord-ephemeral", nil, loopbackHeaders(webURL), http.StatusOK, &delRes)

	if delRes.Deleted != "ord-ephemeral" {
		t.Fatalf("DELETE response = %+v, want deleted=ord-ephemeral", delRes)
	}
}

func assertBasePlansE2EFlow(t *testing.T, repo, webURL string) (createdHash, dogfoodHash string) {
	t.Helper()

	// POST creates docs/plans/<slug>.md (0644) with valid frontmatter and spec-queue marker.
	var created api.PlanResponse
	doJSONDecode(
		t,
		http.MethodPost,
		webURL+"/v1/projects/"+e2eOrdersProjectSlug+"/plans",
		strings.NewReader(`{"id":"q2-release-roadmap","title":"Q2 Release Roadmap","health":"on_track","summary":"Deliver Orders and writable Base Plans."}`),
		loopbackHeaders(webURL),
		http.StatusCreated,
		&created,
	)

	if created.Plan.ID != e2ePlanRoadmapID || created.Plan.Health != e2eHealthOnTrack || created.Plan.PlanHash == "" {
		t.Fatalf("POST plan = %+v", created.Plan)
	}

	newPlanPath := filepath.Join(repo, "docs", "plans", e2ePlanRoadmapID+".md")

	info, err := os.Stat(newPlanPath)
	if err != nil {
		t.Fatalf("stat new plan %s: %v", newPlanPath, err)
	}

	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("new plan file mode = %#o, want 0644", perm)
	}

	newDisk := string(mustRead(t, newPlanPath))
	if !strings.HasPrefix(newDisk, "---\n") || !strings.Contains(newDisk, "health: on_track") || !strings.Contains(newDisk, "<!-- spec-queue -->") {
		t.Fatalf("unexpected new plan markdown:\n%s", newDisk)
	}

	// Verify both plans are immediately visible in GET /v1/plans.
	plans := fetchPlans(t, webURL)
	dogfood := mustFindPlan(t, plans, e2ePlanDogfoodID)
	roadmap := mustFindPlan(t, plans, e2ePlanRoadmapID)

	if roadmap.PlanHash != created.Plan.PlanHash || roadmap.Health != e2eHealthOnTrack {
		t.Fatalf("GET /v1/plans roadmap = %+v, want hash=%s health=%s", roadmap, created.Plan.PlanHash, e2eHealthOnTrack)
	}

	if dogfood.PlanHash == "" || dogfood.Health != "" {
		t.Fatalf("initial dogfooding-hub plan = %+v, want non-empty hash and empty health", dogfood)
	}

	dogfoodPath := filepath.Join(repo, "docs", "plans", e2ePlanDogfoodID+".md")
	origBytes := mustRead(t, dogfoodPath)

	dogfoodHash = assertDogfoodPlanHealthCAS(t, webURL, dogfoodPath, origBytes, dogfood.PlanHash)

	return created.Plan.PlanHash, dogfoodHash
}

func assertDogfoodPlanHealthCAS(t *testing.T, webURL, dogfoodPath string, origBytes []byte, origHash string) string {
	t.Helper()

	// PATCH sets health: at_risk with valid plan_hash and keeps markdown body byte-for-byte intact.
	var atRisk api.PlanResponse
	doJSONDecode(
		t,
		http.MethodPatch,
		webURL+"/v1/projects/"+e2eOrdersProjectSlug+"/plans/"+e2ePlanDogfoodID,
		strings.NewReader(`{"plan_hash":"`+origHash+`","health":"at_risk"}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&atRisk,
	)

	if atRisk.Plan.Health != e2eHealthAtRisk || atRisk.Plan.PlanHash == "" || atRisk.Plan.PlanHash == origHash {
		t.Fatalf("PATCH at_risk plan = %+v", atRisk.Plan)
	}

	wantWithFM := "---\nhealth: at_risk\n---\n" + string(origBytes)
	if diskAfter := string(mustRead(t, dogfoodPath)); diskAfter != wantWithFM {
		t.Fatalf("frontmatter insertion altered body:\ngot:\n%s\nwant:\n%s", diskAfter, wantWithFM)
	}

	// Stale plan_hash must return 409 Conflict.
	staleResp := doHTTP(
		t,
		http.MethodPatch,
		webURL+"/v1/projects/"+e2eOrdersProjectSlug+"/plans/"+e2ePlanDogfoodID,
		strings.NewReader(`{"plan_hash":"`+origHash+`","health":"off_track"}`),
		loopbackHeaders(webURL),
	)
	_ = staleResp.Body.Close()

	if staleResp.StatusCode != http.StatusConflict {
		t.Fatalf("stale plan_hash PATCH = %d, want 409", staleResp.StatusCode)
	}

	// Clearing health to "" removes frontmatter health and GET /v1/plans omits health again.
	var cleared api.PlanResponse
	doJSONDecode(
		t,
		http.MethodPatch,
		webURL+"/v1/projects/"+e2eOrdersProjectSlug+"/plans/"+e2ePlanDogfoodID,
		strings.NewReader(`{"plan_hash":"`+atRisk.Plan.PlanHash+`","health":""}`),
		loopbackHeaders(webURL),
		http.StatusOK,
		&cleared,
	)

	if cleared.Plan.Health != "" || cleared.Plan.PlanHash != origHash {
		t.Fatalf("cleared plan = %+v, want empty health and restored hash %s", cleared.Plan, origHash)
	}

	if diskCleared := string(mustRead(t, dogfoodPath)); diskCleared != string(origBytes) {
		t.Fatalf("clearing health did not restore exact original bytes:\ngot:\n%s\nwant:\n%s", diskCleared, string(origBytes))
	}

	assertDogfoodPlanOmitsHealthJSON(t, webURL)

	return cleared.Plan.PlanHash
}

func assertDogfoodPlanOmitsHealthJSON(t *testing.T, webURL string) {
	t.Helper()

	resp := doHTTP(t, http.MethodGet, webURL+"/v1/plans?project="+e2eOrdersProjectSlug, nil, nil)

	raw, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/plans = (%d, %v)", resp.StatusCode, err)
	}

	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode raw plans: %v", err)
	}

	for _, row := range rows {
		if row["id"] == e2ePlanDogfoodID {
			if _, hasHealth := row["health"]; hasHealth {
				t.Fatalf("expected cleared dogfooding-hub plan to omit health key in JSON, got %+v", row)
			}

			return
		}
	}

	t.Fatalf("dogfooding-hub missing from GET /v1/plans response")
}

func assertOrdersAndPlansRestartSurvival(t *testing.T, dataDir, createdHash, dogfoodHash string) {
	t.Helper()

	// Delete disposable hub.duckdb so restart rebuilds projections strictly from disk.
	dbPath := profilePath(dataDir, "index.duckdb")
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + ".wal")

	restarted, err := app.New(config.Config{
		DataDir:        dataDir,
		RenderOff:      true,
		ObsidianBackup: e2eModeOff,
		RexBin:         e2eModeOff,
	}, "e2e-restart", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("restart app.New: %v", err)
	}

	webURL, stopWeb := serveWebOnly(t, restarted)

	// Promoted Order survives restart.
	var list api.OrdersListResponse
	doJSONDecode(t, http.MethodGet, webURL+"/v1/orders", nil, nil, http.StatusOK, &list)

	if !list.Initialized || len(list.Orders) != 1 || list.Orders[0].ID != e2eOrderArchitectID || list.Orders[0].Version != "v4" {
		t.Fatalf("orders after restart = %+v, want 1 promoted v4 order", list)
	}

	// Both Base Plans, health, plan_hash, and spec-queue items survive DuckDB rebuild.
	plans := fetchPlans(t, webURL)
	roadmap := mustFindPlan(t, plans, e2ePlanRoadmapID)
	dogfood := mustFindPlan(t, plans, e2ePlanDogfoodID)

	if roadmap.Health != e2eHealthOnTrack || roadmap.PlanHash != createdHash {
		t.Fatalf("restarted roadmap plan = %+v, want health=%s hash=%s", roadmap, e2eHealthOnTrack, createdHash)
	}

	if dogfood.Health != "" || dogfood.PlanHash != dogfoodHash || len(dogfood.Items) != 1 || dogfood.Items[0].SpecID != "INK-12" {
		t.Fatalf("restarted dogfooding-hub plan = %+v, want empty health, hash=%s, 1 INK-12 item", dogfood, dogfoodHash)
	}

	// Delete all remaining orders, then close and verify zero resurrection on next restart.
	var delRes api.DeleteOrderResponse
	doJSONDecode(t, http.MethodDelete, webURL+"/v1/orders/"+e2eOrderArchitectID, nil, loopbackHeaders(webURL), http.StatusOK, &delRes)

	stopWeb()

	if err := restarted.Close(); err != nil {
		t.Fatalf("restarted.Close: %v", err)
	}

	assertOrdersEmptyAfterRestart(t, dataDir)
}

func assertOrdersEmptyAfterRestart(t *testing.T, dataDir string) {
	t.Helper()

	restarted, err := app.New(config.Config{
		DataDir:        dataDir,
		RenderOff:      true,
		ObsidianBackup: e2eModeOff,
		RexBin:         e2eModeOff,
	}, "e2e-restart-empty", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("second restart app.New: %v", err)
	}

	webURL, stopWeb := serveWebOnly(t, restarted)

	var emptyList api.OrdersListResponse
	doJSONDecode(t, http.MethodGet, webURL+"/v1/orders", nil, nil, http.StatusOK, &emptyList)

	if !emptyList.Initialized || len(emptyList.Orders) != 0 {
		t.Fatalf("orders after delete-all + restart = %+v, want initialized=true orders=[]", emptyList)
	}

	var noResurrect api.ImportOrdersResponse
	doJSONDecode(t, http.MethodPost, webURL+"/v1/orders/import", strings.NewReader(`{"orders":[],"seed_defaults":true}`), loopbackHeaders(webURL), http.StatusOK, &noResurrect)

	if noResurrect.Seeded || len(noResurrect.Orders) != 0 || !noResurrect.Initialized {
		t.Fatalf("seed_defaults after delete-all resurrected orders: %+v", noResurrect)
	}

	stopWeb()

	if err := restarted.Close(); err != nil {
		t.Fatalf("restarted.Close: %v", err)
	}
}

func assertFreshOrdersSeedDefaultsAndNoResurrection(t *testing.T) {
	t.Helper()

	dataDir := filepath.Join(t.TempDir(), "data")

	a, err := app.New(config.Config{
		DataDir:        dataDir,
		RenderOff:      true,
		ObsidianBackup: e2eModeOff,
		RexBin:         e2eModeOff,
	}, "e2e-seed", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("seed app.New: %v", err)
	}

	webURL, stopWeb := serveWebOnly(t, a)

	var seeded api.ImportOrdersResponse
	doJSONDecode(t, http.MethodPost, webURL+"/v1/orders/import", strings.NewReader(`{"orders":[],"seed_defaults":true}`), loopbackHeaders(webURL), http.StatusOK, &seeded)

	if !seeded.Seeded || !seeded.Initialized || len(seeded.Orders) != 3 {
		t.Fatalf("seed_defaults on fresh store = %+v, want seeded=true initialized=true 3 orders", seeded)
	}

	wantIDs := map[string]bool{
		e2eOrderArchitectID: false,
		"ord-pr-reviewer":   false,
		"ord-scout-synth":   false,
	}

	for _, o := range seeded.Orders {
		if _, ok := wantIDs[o.ID]; ok {
			wantIDs[o.ID] = true
		}
	}

	for id, found := range wantIDs {
		if !found {
			t.Fatalf("seeded defaults missing expected starter order %q", id)
		}
	}

	stopWeb()

	if err := a.Close(); err != nil {
		t.Fatalf("seed a.Close: %v", err)
	}
}

func assertOrdersAndPlansHTTPAllowAnyGuards(t *testing.T, repo string) {
	t.Helper()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	socket := filepath.Join(dir, "hub.sock")

	a, err := app.New(config.Config{
		DataDir:        dataDir,
		SocketPath:     socket,
		RenderOff:      true,
		HTTPAllowAny:   true,
		ObsidianBackup: e2eModeOff,
		RexBin:         e2eModeOff,
	}, "e2e-allow-any", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("allow-any app.New: %v", err)
	}

	webURL, stopServers := serveUnixAndWeb(t, a, socket)
	ink := binary(t, "agentink-cli")

	env := append(os.Environ(), "AGENTINK_SOCKET="+socket)

	mustRun(t, inkCmd(ink, "project", "add", repo, "--slug", e2eOrdersProjectSlug, "--orchestrator", "rex", "--type", "go"), env, repo)

	// Read endpoints return 200 even when HTTPAllowAny is enabled.
	for _, path := range []string{"/v1/orders", "/v1/plans"} {
		resp := doHTTP(t, http.MethodGet, webURL+path, nil, nil)
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTPAllowAny TCP GET %s = %d, want 200", path, resp.StatusCode)
		}
	}

	// All Orders writes/import/run/decision and Base Plans POST/PATCH return 403.
	guarded := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/v1/orders", `{"name":"Blocked","prompt":"x"}`},
		{http.MethodPost, "/v1/orders/import", `{"orders":[],"seed_defaults":true}`},
		{http.MethodPut, "/v1/orders/" + e2eOrderArchitectID, `{"name":"Blocked"}`},
		{http.MethodDelete, "/v1/orders/" + e2eOrderArchitectID, ""},
		{http.MethodPost, "/v1/orders/" + e2eOrderArchitectID + "/run", `{}`},
		{http.MethodPost, "/v1/orders/" + e2eOrderArchitectID + "/decision", `{"action":"reject"}`},
		{http.MethodPost, "/v1/projects/" + e2eOrdersProjectSlug + "/plans", `{"id":"blocked-plan","title":"Blocked"}`},
		{http.MethodPatch, "/v1/projects/" + e2eOrdersProjectSlug + "/plans/" + e2ePlanDogfoodID, `{"plan_hash":"abc","health":"on_track"}`},
	}

	for _, tc := range guarded {
		var body *strings.Reader
		if tc.body != "" {
			body = strings.NewReader(tc.body)
		}

		resp := doHTTP(t, tc.method, webURL+tc.path, body, loopbackHeaders(webURL))
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("HTTPAllowAny TCP %s %s = %d, want 403", tc.method, tc.path, resp.StatusCode)
		}
	}

	stopServers()

	if err := a.Close(); err != nil {
		t.Fatalf("allow-any a.Close: %v", err)
	}
}

func serveWebOnly(t *testing.T, a *app.App) (string, func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())

	tcpLn, err := httpapi.ListenLoopback(ctx, "127.0.0.1:0", false)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	done := make(chan struct{})

	go func() {
		_ = httpapi.Serve(ctx, tcpLn, a.WebHandler())

		close(done)
	}()

	stopped := false
	stop := func() {
		if stopped {
			return
		}

		stopped = true

		cancel()
		<-done
	}

	t.Cleanup(func() { stop(); _ = a.Close() })

	return "http://" + tcpLn.Addr().String(), stop
}

func doJSONDecode(t *testing.T, method, target string, body *strings.Reader, headers map[string]string, wantStatus int, dst any) {
	t.Helper()

	resp := doHTTP(t, method, target, body, headers)
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, target, err)
	}

	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s = %d (%s), want %d", method, target, resp.StatusCode, strings.TrimSpace(string(raw)), wantStatus)
	}

	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatalf("decode %s %s (%s): %v", method, target, string(raw), err)
		}
	}
}

func doUnixJSONDecode(t *testing.T, socket, method, path string, wantStatus int, dst any) {
	t.Helper()

	dialer := &net.Dialer{}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", socket)
			},
		},
	}

	req, err := http.NewRequestWithContext(context.Background(), method, "http://unix"+path, nil)
	if err != nil {
		t.Fatalf("new unix req: %v", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("unix %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read unix %s %s: %v", method, path, err)
	}

	if resp.StatusCode != wantStatus {
		t.Fatalf("unix %s %s = %d (%s), want %d", method, path, resp.StatusCode, strings.TrimSpace(string(raw)), wantStatus)
	}

	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatalf("decode unix %s %s: %v", method, path, err)
		}
	}
}

func fetchPlans(t *testing.T, webURL string) []api.PlanView {
	t.Helper()

	var plans []api.PlanView
	doJSONDecode(t, http.MethodGet, webURL+"/v1/plans?project="+e2eOrdersProjectSlug, nil, nil, http.StatusOK, &plans)

	return plans
}

func mustFindPlan(t *testing.T, plans []api.PlanView, id string) api.PlanView {
	t.Helper()

	for _, pl := range plans {
		if pl.ID == id {
			return pl
		}
	}

	t.Fatalf("plan %q not found in %+v", id, plans)

	return api.PlanView{}
}

var _ ordersdomain.Completer = e2eOrdersCompleter{}
