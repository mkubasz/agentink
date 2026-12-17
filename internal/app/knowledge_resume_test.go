package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	a, err := app.New(config.Config{
		DataDir:    dataDir,
		RenderOff:  true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	h := a.Handler()

	// 1. Register project.
	regBody, _ := json.Marshal(api.RegisterProjectRequest{
		Slug: "agentink",
		Name: "AgentInk",
		Path: repoDir,
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/projects", bytes.NewReader(regBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/projects = %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Seed a mission with a Rex block handle.
	now := time.Now().UTC()
	missionID := eventlog.NewID(now)
	queuedData, _ := json.Marshal(agentsdomain.MissionQueuedData{
		MissionID:   missionID,
		Project:     "agentink",
		Profile:     "agy",
		Prompt:      "Build DuckPGQ decision graph",
		RuntimeKind: "rex",
	})
	runningData, _ := json.Marshal(agentsdomain.MissionRunningData{
		MissionID: missionID,
		Handle:    map[string]string{"block": "block:test-resume-1"},
	})
	for _, env := range []eventlog.Envelope{
		{ID: eventlog.NewID(now), Type: agentsdomain.EventMissionQueued, At: now, Project: "agentink", Subject: "mission/" + missionID, Rev: 1, Data: queuedData},
		{ID: eventlog.NewID(now.Add(time.Second)), Type: agentsdomain.EventMissionRunning, At: now.Add(time.Second), Project: "agentink", Subject: "mission/" + missionID, Rev: 1, Data: runningData},
	} {
		if err := a.Bus().Publish(context.Background(), env); err != nil {
			t.Fatalf("publish %s: %v", env.Type, err)
		}
	}

	// 3. Record one activity turn + ask two questions (one linked by mission_id & answered, one linked by rex block & pending).
	actBody, _ := json.Marshal(api.MissionActivity{
		At:        now.Add(2 * time.Second),
		MissionID: missionID,
		Project:   "agentink",
		Agent:     "agy",
		Kind:      api.ActivityTurnEnd,
		Text:      &api.ClippedText{Text: "Sent decision-graph-r1 questions to Inbox."},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/missions/"+missionID+"/activity", bytes.NewReader(actBody)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST activity = %d: %s", rec.Code, rec.Body.String())
	}

	ask1 := `{"project":"agentink","question":{"kind":"decision","title":"Use dedicated knowledge module?","mission_id":"` + missionID + `","area":"architecture","options":[{"key":"A","label":"Dedicated internal/knowledge","recommended":true},{"key":"B","label":"Inline in app"}]}}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions", bytes.NewBufferString(ask1)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST q1 = %d: %s", rec.Code, rec.Body.String())
	}

	var q1Res api.AskResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &q1Res)

	ansBody, _ := json.Marshal(api.ConfirmAnswerRequest{
		QuestionRev: 1,
		Fields:      map[string]api.AnswerField{"choice": {Kind: "choice", Value: "A", Confidence: 1, Confirmed: true}},
		Words:       "A — yes, separate knowledge module",
		Actor:       "owner",
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/"+q1Res.QuestionID+"/answer", bytes.NewReader(ansBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST answer q1 = %d: %s", rec.Code, rec.Body.String())
	}

	ask2 := `{"project":"agentink","question":{"kind":"decision","title":"Enable DuckPGQ SQL/PGQ?","agent":{"orchestrator":"rex","rex":{"block":"block:test-resume-1"}},"options":[{"key":"A","label":"Yes with CTE fallback","recommended":true},{"key":"B","label":"SQL only"}]}}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions", bytes.NewBufferString(ask2)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST q2 = %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Test GET /v1/missions/{id}/resume.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/missions/"+missionID+"/resume", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET resume = %d: %s", rec.Code, rec.Body.String())
	}

	var resume api.MissionResume
	if err := json.Unmarshal(rec.Body.Bytes(), &resume); err != nil {
		t.Fatalf("decode resume: %v", err)
	}

	if len(resume.AnsweredQuestions) != 1 || len(resume.PendingQuestions) != 1 {
		t.Fatalf("expected 1 answered and 1 pending question, got answered=%d pending=%d", len(resume.AnsweredQuestions), len(resume.PendingQuestions))
	}

	if resume.WhereLeftOff.LastAgentReply == "" {
		t.Errorf("expected LastAgentReply in WhereLeftOff, got %+v", resume.WhereLeftOff)
	}

	// 5. Enrich heuristically, fetch Knowledge Graph, and generate Business Report.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/knowledge/enrich", bytes.NewBufferString(`{"project":"agentink","mode":"heuristic"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/knowledge/enrich = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/knowledge/graph?project=agentink", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/knowledge/graph = %d: %s", rec.Code, rec.Body.String())
	}

	var graph api.KnowledgeGraphResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("decode graph: %v", err)
	}

	if graph.Summary.EnrichedDecisions != 2 {
		t.Errorf("EnrichedDecisions = %d, want 2", graph.Summary.EnrichedDecisions)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/knowledge/report", bytes.NewBufferString(`{"project":"agentink","language":"pl"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/knowledge/report = %d: %s", rec.Code, rec.Body.String())
	}

	var report api.BusinessReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}

	if report.MermaidBefore == "" || report.MermaidAfter == "" || report.Markdown == "" || len(report.DecisionGroups) == 0 {
		t.Fatalf("incomplete business report: groups=%d beforeLen=%d afterLen=%d mdLen=%d",
			len(report.DecisionGroups), len(report.MermaidBefore), len(report.MermaidAfter), len(report.Markdown))
	}

	// 6. Verify saved report is immediately retrievable via GET /v1/knowledge/reports.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/knowledge/reports?project=agentink", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/knowledge/reports = %d: %s", rec.Code, rec.Body.String())
	}

	var repList api.BusinessReportListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &repList); err != nil {
		t.Fatalf("decode report list: %v", err)
	}

	if len(repList.Reports) != 1 || repList.Reports[0].ReportID != report.ReportID {
		t.Fatalf("expected 1 saved report %q, got %+v", report.ReportID, repList.Reports)
	}
}
