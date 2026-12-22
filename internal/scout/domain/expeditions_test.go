package domain_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

func TestExpeditions_ReplayAndLifecycle(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 22, 30, 0, 0, time.UTC)
	proj := domain.NewExpeditions()

	v, err := domain.OpenEquipmentVault("")
	if err != nil {
		t.Fatalf("OpenEquipmentVault: %v", err)
	}

	items, _, _ := v.ResolveLoadout([]string{"agent-browser", "duckduckgo"})

	created, err := domain.DecideCreate("01EXP1", api.CreateScoutExpeditionRequest{
		Topic:        "tokenizer from scratch",
		Objective:    "Compare BPE, WordPiece, and Unigram in Go",
		EquipmentIDs: []string{"agent-browser", "duckduckgo"},
	}, items)
	if err != nil || len(created.Waypoints) != 5 {
		t.Fatalf("DecideCreate: err=%v wps=%d", err, len(created.Waypoints))
	}

	mustApplyScoutEvent(t, proj, domain.EventExpeditionCreated, created, now)
	mustApplyScoutEvent(t, proj, domain.EventExpeditionLaunched, domain.ExpeditionLaunchedData{
		ID:          "01EXP1",
		RuntimeMode: domain.RuntimeModeRex,
		MissionID:   "01MISS1",
	}, now.Add(time.Minute))

	exp, ok := proj.Get("01EXP1")
	if !ok || exp.Status != domain.StatusRunning || exp.Waypoints[0].Status != domain.WaypointActive {
		t.Fatalf("after launch: ok=%v status=%q wp0=%q", ok, exp.Status, exp.Waypoints[0].Status)
	}

	sources := 7

	wpDec, err := domain.DecideUpdateWaypoint(exp, "wp-1", api.UpdateScoutWaypointRequest{
		Status:       domain.WaypointDone,
		Note:         "Surveyed tiktoken, SentencePiece, and Karpathy minbpe",
		SourcesCount: &sources,
	})
	if err != nil {
		t.Fatalf("DecideUpdateWaypoint: %v", err)
	}

	mustApplyScoutEvent(t, proj, domain.EventWaypointUpdated, wpDec, now.Add(2*time.Minute))
	mustApplyScoutEvent(t, proj, domain.EventReportSaved, domain.ReportSavedData{
		ID:       "01EXP1",
		Complete: true,
		Summary:  "Full BPE + Unigram synthesis complete",
	}, now.Add(5*time.Minute))

	exp, _ = proj.Get("01EXP1")
	if exp.Status != domain.StatusDone || !exp.HasReport || exp.FinishedAt == nil || exp.Waypoints[0].SourcesCount != 7 {
		t.Fatalf("after complete report: status=%q hasReport=%v fin=%v src=%d", exp.Status, exp.HasReport, exp.FinishedAt, exp.Waypoints[0].SourcesCount)
	}
}

func mustApplyScoutEvent(t *testing.T, proj *domain.Expeditions, evType string, payload any, at time.Time) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s: %v", evType, err)
	}

	if err := proj.Apply(eventlog.Envelope{
		ID:      eventlog.NewID(at),
		Type:    evType,
		At:      at,
		Project: domain.GlobalStreamSlug,
		Subject: "scout/01EXP1",
		Rev:     1,
		Data:    raw,
	}); err != nil {
		t.Fatalf("Apply %s: %v", evType, err)
	}
}

func TestDecideCreate_ValidatesTopicAndRuntimeMode(t *testing.T) {
	t.Parallel()

	if _, err := domain.DecideCreate("01X", api.CreateScoutExpeditionRequest{Topic: "   "}, nil); !errors.Is(err, domain.ErrEmptyTopic) {
		t.Fatalf("empty topic err = %v, want ErrEmptyTopic", err)
	}

	if _, err := domain.DecideCreate("01X", api.CreateScoutExpeditionRequest{Topic: "ok", RuntimeMode: "bogus"}, nil); !errors.Is(err, domain.ErrBadRuntimeMode) {
		t.Fatalf("bad runtime err = %v, want ErrBadRuntimeMode", err)
	}
}

func TestDecideCreate_CampaignRef(t *testing.T) {
	t.Parallel()

	got, err := domain.DecideCreate("01X", api.CreateScoutExpeditionRequest{Topic: "Cannae", CampaignRef: " punic-wars/cannae "}, nil)
	if err != nil || got.CampaignRef != "punic-wars/cannae" {
		t.Fatalf("ref = %q, err = %v; want trimmed punic-wars/cannae", got.CampaignRef, err)
	}

	if got, err = domain.DecideCreate("01X", api.CreateScoutExpeditionRequest{Topic: "t"}, nil); err != nil || got.CampaignRef != "" {
		t.Fatalf("empty ref must stay empty, got %q, %v", got.CampaignRef, err)
	}

	for _, bad := range []string{"cannae", "Punic/Cannae", "a/b/c", "a b/c", "/x", "x/"} {
		if _, err := domain.DecideCreate("01X", api.CreateScoutExpeditionRequest{Topic: "t", CampaignRef: bad}, nil); !errors.Is(err, domain.ErrBadCampaignRef) {
			t.Errorf("ref %q: err = %v, want ErrBadCampaignRef", bad, err)
		}
	}
}

func TestExpeditions_CampaignRefSurvivesReplay(t *testing.T) {
	t.Parallel()

	data, err := domain.DecideCreate("01EXP2", api.CreateScoutExpeditionRequest{Topic: "Alesia", CampaignRef: "gaul/alesia"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	proj := domain.NewExpeditions()
	mustApplyScoutEvent(t, proj, domain.EventExpeditionCreated, data, time.Now())

	exp, ok := proj.Get("01EXP2")
	if !ok || exp.CampaignRef != "gaul/alesia" {
		t.Fatalf("replayed expedition = %+v (found %v), want campaign_ref gaul/alesia", exp, ok)
	}
}
