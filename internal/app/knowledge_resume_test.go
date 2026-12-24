package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestApp_SessionResumeKnowledgeGraphAndBusinessReport(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	h := a.Handler()

	regBody, _ := json.Marshal(api.RegisterProjectRequest{
		Slug: testProjectAgentInk,
		Name: "AgentInk",
		Path: t.TempDir(),
	})
	doJSONRequest(t, h, http.MethodPost, "/v1/projects", string(regBody), http.StatusCreated, nil)

	missionID := seedRexMissionWithTurn(t, a, h)
	askOneAnsweredOnePending(t, h, missionID)

	assertMissionResume(t, h, missionID)
	assertHeuristicGraph(t, h)
	assertSavedBusinessReport(t, h)
}

func seedRexMissionWithTurn(t *testing.T, a *app.App, h http.Handler) string {
	t.Helper()

	now := time.Now().UTC()
	missionID := eventlog.NewID(now)
	queuedData, _ := json.Marshal(agentsdomain.MissionQueuedData{
		MissionID:   missionID,
		Project:     testProjectAgentInk,
		Profile:     testProfileAgy,
		Prompt:      "Build DuckPGQ decision graph",
		RuntimeKind: "rex",
	})

	runningData, _ := json.Marshal(agentsdomain.MissionRunningData{
		MissionID: missionID,
		Handle:    map[string]string{"block": "block:test-resume-1"},
	})
	for _, env := range []eventlog.Envelope{
		{ID: eventlog.NewID(now), Type: agentsdomain.EventMissionQueued, At: now, Project: testProjectAgentInk, Subject: "mission/" + missionID, Rev: 1, Data: queuedData},
		{ID: eventlog.NewID(now.Add(time.Second)), Type: agentsdomain.EventMissionRunning, At: now.Add(time.Second), Project: testProjectAgentInk, Subject: "mission/" + missionID, Rev: 1, Data: runningData},
	} {
		if err := a.Bus().Publish(context.Background(), env); err != nil {
			t.Fatalf("publish %s: %v", env.Type, err)
		}
	}

	actBody, _ := json.Marshal(api.MissionActivity{
		At:        now.Add(2 * time.Second),
		MissionID: missionID,
		Project:   testProjectAgentInk,
		Agent:     testProfileAgy,
		Kind:      api.ActivityTurnEnd,
		Text:      &api.ClippedText{Text: "Sent decision-graph-r1 questions to Inbox."},
	})
	doJSONRequest(t, h, http.MethodPost, "/v1/missions/"+missionID+"/activity", string(actBody), http.StatusAccepted, nil)

	return missionID
}

// askOneAnsweredOnePending links the answered question by mission_id and the
// pending one by the mission's rex block.
func askOneAnsweredOnePending(t *testing.T, h http.Handler, missionID string) {
	t.Helper()

	var asked api.AskResponse

	doJSONRequest(t, h, http.MethodPost, "/v1/questions",
		`{"project":"agentink","question":{"kind":"decision","title":"Use dedicated knowledge module?","mission_id":"`+missionID+`","area":"architecture","options":[{"key":"A","label":"Dedicated internal/knowledge","recommended":true},{"key":"B","label":"Inline in app"}]}}`,
		http.StatusCreated, &asked)

	ansBody, _ := json.Marshal(api.ConfirmAnswerRequest{
		QuestionRev: 1,
		Fields:      map[string]api.AnswerField{choiceField: {Kind: choiceField, Value: "A", Confidence: 1, Confirmed: true}},
		Words:       "A — yes, separate knowledge module",
		Actor:       "owner",
	})
	doJSONRequest(t, h, http.MethodPost, "/v1/questions/"+asked.QuestionID+"/answer", string(ansBody), http.StatusOK, nil)

	doJSONRequest(t, h, http.MethodPost, "/v1/questions",
		`{"project":"agentink","question":{"kind":"decision","title":"Enable DuckPGQ SQL/PGQ?","agent":{"orchestrator":"rex","rex":{"block":"block:test-resume-1"}},"options":[{"key":"A","label":"Yes with CTE fallback","recommended":true},{"key":"B","label":"SQL only"}]}}`,
		http.StatusCreated, nil)
}

func assertMissionResume(t *testing.T, h http.Handler, missionID string) {
	t.Helper()

	var resume api.MissionResume

	doJSONRequest(t, h, http.MethodGet, "/v1/missions/"+missionID+"/resume", "", http.StatusOK, &resume)

	if len(resume.AnsweredQuestions) != 1 || len(resume.PendingQuestions) != 1 {
		t.Fatalf("expected 1 answered and 1 pending question, got answered=%d pending=%d", len(resume.AnsweredQuestions), len(resume.PendingQuestions))
	}

	if resume.WhereLeftOff.LastAgentReply == "" {
		t.Errorf("expected LastAgentReply in WhereLeftOff, got %+v", resume.WhereLeftOff)
	}
}

func assertHeuristicGraph(t *testing.T, h http.Handler) {
	t.Helper()

	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/enrich", `{"project":"agentink","mode":"heuristic"}`, http.StatusOK, nil)

	var graph api.KnowledgeGraphResponse

	doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/graph?project=agentink", "", http.StatusOK, &graph)

	if graph.Summary.EnrichedDecisions != 2 {
		t.Errorf("EnrichedDecisions = %d, want 2", graph.Summary.EnrichedDecisions)
	}
}

func assertSavedBusinessReport(t *testing.T, h http.Handler) {
	t.Helper()

	var report api.BusinessReport

	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/report", `{"project":"agentink","language":"pl"}`, http.StatusOK, &report)

	if report.MermaidBefore == "" || report.MermaidAfter == "" || report.Markdown == "" || len(report.DecisionGroups) == 0 {
		t.Fatalf("incomplete business report: groups=%d beforeLen=%d afterLen=%d mdLen=%d",
			len(report.DecisionGroups), len(report.MermaidBefore), len(report.MermaidAfter), len(report.Markdown))
	}

	var repList api.BusinessReportListResponse

	doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/reports?project=agentink", "", http.StatusOK, &repList)

	if len(repList.Reports) != 1 || repList.Reports[0].ReportID != report.ReportID {
		t.Fatalf("expected 1 saved report %q, got %+v", report.ReportID, repList.Reports)
	}
}

func TestApp_KnowledgeGraphFiveScopesAndMissionIsolation(t *testing.T) {
	t.Parallel()

	repoDir := seedScopedKnowledgeRepo(t)

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	defer func() { _ = a.Close() }()

	h := a.Handler()

	missionID, scoutID := seedScopedEntities(t, a, h, repoDir)

	// 1. Enrich Spec INK-99 (creates spec_doc node).
	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/enrich",
		`{"project":"agentink","scope_kind":"spec","spec_id":"INK-99","mode":"heuristic"}`, http.StatusOK, nil)

	// 2. Enrich Mission ONLY: must create mission_log node and NEVER pull spec_doc.
	var mEnrich api.KnowledgeEnrichResponse
	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/enrich",
		`{"project":"agentink","scope_kind":"mission","mission_id":"`+missionID+`","mode":"heuristic"}`, http.StatusOK, &mEnrich)

	if mEnrich.ScopeKind != "mission" || mEnrich.Processed != 1 {
		t.Fatalf("mission enrich = %+v, want processed=1", mEnrich)
	}

	assertMissionGraphIsolated(t, h, missionID)
	assertScoutGraphIsolated(t, h, scoutID)
	assertProjectMissionsOnlyAndMissionReport(t, h, missionID)
}

func seedScopedKnowledgeRepo(t *testing.T) string {
	t.Helper()

	repoDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(repoDir, "docs", "specs"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(repoDir, "docs", "plans"), 0o750); err != nil {
		t.Fatal(err)
	}

	specMD := "---\nid: INK-99\ntitle: Scoped Knowledge Graph\nstep: developer\nstatus: doing\narea: data\n---\n\n## Summary\nScoped graph spec.\n\n## Decisions\n- D1 — Spec-only choice → A, keep in spec markdown\n"
	if err := os.WriteFile(filepath.Join(repoDir, "docs", "specs", "INK-99-scoped.md"), []byte(specMD), 0o600); err != nil {
		t.Fatal(err)
	}

	planMD := "# Core Plan\n\n- [ ] `INK-99` — Scoped Knowledge Graph\n"
	if err := os.WriteFile(filepath.Join(repoDir, "docs", "plans", "core-plan.md"), []byte(planMD), 0o600); err != nil {
		t.Fatal(err)
	}

	return repoDir
}

func seedScopedEntities(t *testing.T, a *app.App, h http.Handler, repoDir string) (missionID, scoutID string) {
	t.Helper()

	ctx := t.Context()

	regBody, _ := json.Marshal(api.RegisterProjectRequest{
		Slug:     testProjectAgentInk,
		Name:     "AgentInk",
		Path:     repoDir,
		SpecsDir: "docs/specs",
	})
	doJSONRequest(t, h, http.MethodPost, "/v1/projects", string(regBody), http.StatusCreated, nil)

	now := time.Now().UTC()
	missionID = eventlog.NewID(now)

	queuedData, _ := json.Marshal(agentsdomain.MissionQueuedData{
		MissionID:   missionID,
		Project:     testProjectAgentInk,
		SpecID:      "INK-99",
		Profile:     testProfileAgy,
		Prompt:      "Build isolated mission graph",
		RuntimeKind: "rex",
	})
	if err := a.Bus().Publish(ctx, eventlog.Envelope{
		ID: eventlog.NewID(now), Type: agentsdomain.EventMissionQueued, At: now,
		Project: testProjectAgentInk, Subject: "mission/" + missionID, Rev: 1, Data: queuedData,
	}); err != nil {
		t.Fatalf("publish MissionQueued: %v", err)
	}

	actBody, _ := json.Marshal(api.MissionActivity{
		At:        now.Add(time.Second),
		MissionID: missionID,
		Project:   testProjectAgentInk,
		Agent:     testProfileAgy,
		Kind:      api.ActivityTurnEnd,
		Text:      &api.ClippedText{Text: "Added strict mission-only isolation for DuckPGQ graph builder."},
	})
	doJSONRequest(t, h, http.MethodPost, "/v1/missions/"+missionID+"/activity", string(actBody), http.StatusAccepted, nil)

	scoutBody, _ := json.Marshal(api.CreateScoutExpeditionRequest{
		Topic:     "Graph Scope Benchmark",
		Objective: "Evaluate scoped knowledge graphs",
		Project:   testProjectAgentInk,
		Waypoints: []api.ScoutWaypoint{{ID: "wp-1", Title: "Measure DuckPGQ", Status: "done", Note: "Sub-5ms query."}},
	})

	var scoutExp api.ScoutExpedition
	doJSONRequest(t, h, http.MethodPost, "/v1/scout/expeditions", string(scoutBody), http.StatusCreated, &scoutExp)

	return missionID, scoutExp.ID
}

func assertMissionGraphIsolated(t *testing.T, h http.Handler, missionID string) {
	t.Helper()

	var mGraph api.KnowledgeGraphResponse
	doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/graph?project=agentink&scope_kind=mission&mission_id="+missionID, "", http.StatusOK, &mGraph)

	if mGraph.Summary.TotalDecisions != 1 || mGraph.Summary.ScopeKind != "mission" {
		t.Fatalf("mission graph summary = %+v, want 1 mission node only", mGraph.Summary)
	}

	for _, n := range mGraph.Nodes {
		if n.Kind == "decision" && n.SourceKind != "mission_log" && n.SourceKind != "question" {
			t.Fatalf("mission graph included non-mission node: %+v", n)
		}
	}
}

func assertScoutGraphIsolated(t *testing.T, h http.Handler, scoutID string) {
	t.Helper()

	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/enrich",
		`{"project":"agentink","scope_kind":"scout","scout_id":"`+scoutID+`","mode":"heuristic"}`, http.StatusOK, nil)

	var sGraph api.KnowledgeGraphResponse
	doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/graph?project=agentink&scope_kind=scout&scout_id="+scoutID, "", http.StatusOK, &sGraph)

	if sGraph.Summary.TotalDecisions != 1 || sGraph.Summary.ScopeKind != "scout" {
		t.Fatalf("scout graph summary = %+v, want 1 scout node", sGraph.Summary)
	}
}

func assertProjectMissionsOnlyAndMissionReport(t *testing.T, h http.Handler, missionID string) {
	t.Helper()

	var pmGraph api.KnowledgeGraphResponse
	doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/graph?project=agentink&scope_kind=project&source_filter=missions", "", http.StatusOK, &pmGraph)

	if pmGraph.Summary.TotalDecisions != 1 || pmGraph.Summary.SourceFilter != "missions" {
		t.Fatalf("project missions-only graph = %+v, want 1 decision (no spec_doc)", pmGraph.Summary)
	}

	var mRep api.BusinessReport
	doJSONRequest(t, h, http.MethodPost, "/v1/knowledge/report",
		`{"project":"agentink","scope_kind":"mission","mission_id":"`+missionID+`","language":"pl"}`, http.StatusOK, &mRep)

	if mRep.ScopeKind != "mission" || mRep.MissionID != missionID || len(mRep.Changes.Specs) != 0 {
		t.Fatalf("mission report leaked specs or wrong scope: scope=%q mid=%q specs=%d", mRep.ScopeKind, mRep.MissionID, len(mRep.Changes.Specs))
	}
}

func doJSONRequest(t *testing.T, h http.Handler, method, target, body string, wantCode int, out any) {
	t.Helper()

	var rdr *bytes.Buffer
	if body != "" {
		rdr = bytes.NewBufferString(body)
	} else {
		rdr = bytes.NewBuffer(nil)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, rdr))

	if rec.Code != wantCode {
		t.Fatalf("%s %s = %d (want %d): %s", method, target, rec.Code, wantCode, rec.Body.String())
	}

	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s %s: %v", method, target, err)
		}
	}
}

func TestApp_KnowledgeAutoEnrichOptInOnMissionFinished(t *testing.T) {
	t.Parallel()

	repoDir := seedScopedKnowledgeRepo(t)

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	h := a.Handler()

	// Default must be OFF.
	var cfg api.StewardConfigPublic
	doJSONRequest(t, h, http.MethodGet, "/v1/steward/config", "", http.StatusOK, &cfg)

	if cfg.KnowledgeAutoEnrich {
		t.Fatalf("KnowledgeAutoEnrich defaulted to true, want false")
	}

	missionID, _ := seedScopedEntities(t, a, h, repoDir)

	// Enable auto-enrich via PUT /v1/steward/config.
	doJSONRequest(t, h, http.MethodPut, "/v1/steward/config", `{"knowledge_auto_enrich":true}`, http.StatusOK, &cfg)

	if !cfg.KnowledgeAutoEnrich {
		t.Fatalf("KnowledgeAutoEnrich = false after PUT true")
	}

	// Publish MissionFinished -> background worker enriches mission scope automatically.
	now := time.Now().UTC()

	finData, _ := json.Marshal(agentsdomain.MissionFinishedData{MissionID: missionID, ExitCode: 0})
	if err := a.Bus().Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: agentsdomain.EventMissionFinished, At: now,
		Project: testProjectAgentInk, Subject: "mission/" + missionID, Rev: 1, Data: finData,
	}); err != nil {
		t.Fatalf("publish MissionFinished: %v", err)
	}

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		var mGraph api.KnowledgeGraphResponse
		doJSONRequest(t, h, http.MethodGet, "/v1/knowledge/graph?project=agentink&scope_kind=mission&mission_id="+missionID, "", http.StatusOK, &mGraph)

		if mGraph.Summary.EnrichedDecisions >= 1 {
			return
		}

		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for background auto-enrich on MissionFinished")
}
