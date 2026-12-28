package knowledgebridge

import (
	"encoding/json"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	knowledgescope "github.com/mkubasz/agentink/internal/knowledge/domain/scope"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
)

func envelope(t *testing.T, typ, project, subject string, data any) eventlog.Envelope {
	t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}

	return eventlog.Envelope{Type: typ, Project: project, Subject: subject, Data: raw}
}

func TestBuildAutoEnrichRequest_MissionFinished(t *testing.T) {
	t.Parallel()

	e := envelope(t, mission.EventMissionFinished, mission.GlobalMissionProject, "mission/m-1", mission.FinishedData{})

	req, ok := buildAutoEnrichRequest(e, "auto")
	if !ok {
		t.Fatal("a finished mission must queue an enrichment")
	}

	if req.MissionID != "m-1" || req.Project != "" || req.ScopeKind != knowledgescope.ScopeMission || req.Mode != "auto" || req.Limit != 40 {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestBuildAutoEnrichRequest_SpecDoneOnly(t *testing.T) {
	t.Parallel()

	open := envelope(t, specdomain.EventSpecChanged, "p", "spec/S-1", specdomain.SpecChangedData{SpecID: "S-1", Status: "open"})
	if _, ok := buildAutoEnrichRequest(open, "auto"); ok {
		t.Fatal("a spec that is not done must not queue an enrichment")
	}

	done := envelope(t, specdomain.EventSpecChanged, "p", "spec/S-1", specdomain.SpecChangedData{SpecID: "S-1", Status: specdomain.StatusDone})

	req, ok := buildAutoEnrichRequest(done, "heuristic")
	if !ok || req.SpecID != "S-1" || req.Project != "p" || req.ScopeKind != knowledgescope.ScopeSpec {
		t.Fatalf("unexpected request: %+v ok=%v", req, ok)
	}
}

func TestBuildAutoEnrichRequest_IgnoresOtherEvents(t *testing.T) {
	t.Parallel()

	if _, ok := buildAutoEnrichRequest(eventlog.Envelope{Type: "Other"}, "auto"); ok {
		t.Fatal("unrelated events must be ignored")
	}
}

func TestAutoWorker_NilAndDisabledAreNoOps(t *testing.T) {
	t.Parallel()

	var w *AutoWorker

	if err := w.Handle(t.Context(), eventlog.Envelope{}); err != nil {
		t.Fatal(err)
	}

	w.Close()

	live := NewAutoWorker(nil, nil, nil, nil, "auto")
	if err := live.Handle(t.Context(), eventlog.Envelope{Type: mission.EventMissionFinished}); err != nil {
		t.Fatal(err)
	}

	live.Close()
	live.Close()
}

func TestCheapestModelForProvider(t *testing.T) {
	t.Parallel()

	cases := map[string]stewardprovider.Config{
		"haiku":                 {ID: "claude-cli", Model: "x"},
		"gemini-4-carbon-low":   {ID: "agy-cli"},
		"gemini-3.5-flash-lite": {ID: "pi-cli"},
		"custom":                {ID: "pi-cli", Model: "custom"},
		"gpt-4.1-mini":          {ID: "codex-cli"},
		"first":                 {ID: "openai", Models: []string{"first", "second"}},
		"set":                   {ID: "openai", Model: "set", Models: []string{"first"}},
		"":                      {ID: "unknown"},
	}

	for want, cfg := range cases {
		if got := cheapestModelForProvider(cfg); got != want {
			t.Errorf("%s: got %q, want %q", cfg.ID, got, want)
		}
	}
}

func TestStewardCompleter_NilVault(t *testing.T) {
	t.Parallel()

	if _, _, _, err := (StewardCompleter{}).Complete(t.Context(), "", "", "s", "u"); err == nil {
		t.Fatal("a missing vault must fail")
	}
}
