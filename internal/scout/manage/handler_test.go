package manage_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
	"github.com/mkubasz/agentink/internal/scout/manage"
)

type stubProjects struct {
	bySlug map[string]api.Project
}

func (s stubProjects) Get(slug string) (api.Project, error) {
	p, ok := s.bySlug[slug]
	if !ok {
		return api.Project{}, errors.New("not found")
	}

	return p, nil
}

type fakeLauncher struct {
	enabled  bool
	launched []domain.ScoutLaunchInput
	sent     []string
	sentKeys []string
	stopped  int
}

func (f *fakeLauncher) Enabled() bool { return f.enabled }

func (f *fakeLauncher) PreviewCommand(profile, _, _, _ string) (string, error) {
	if profile == "" {
		profile = "agy"
	}

	return profile + " --prompt-interactive='<brief>'", nil
}

func (f *fakeLauncher) Launch(_ context.Context, in domain.ScoutLaunchInput) (domain.ScoutLaunchResult, error) {
	f.launched = append(f.launched, in)

	return domain.ScoutLaunchResult{
		MissionID: "01MISSION",
		Handle:    map[string]string{"block_id": "blk-1"},
	}, nil
}

func (f *fakeLauncher) Focus(_ context.Context, _ map[string]string) (api.FocusMissionResponse, error) {
	return api.FocusMissionResponse{Focused: true}, nil
}

func (f *fakeLauncher) SendInput(_ context.Context, _ map[string]string, text string) error {
	f.sent = append(f.sent, text)

	return nil
}

func (f *fakeLauncher) SendKey(_ context.Context, _ map[string]string, key string) error {
	f.sentKeys = append(f.sentKeys, key)

	return nil
}

func (f *fakeLauncher) Stop(_ context.Context, _ map[string]string) error {
	f.stopped++

	return nil
}

func newTestScoutHandler(t *testing.T, projDir string) (*manage.Handler, *eventlog.Store, *fakeLauncher) {
	t.Helper()

	dataDir := t.TempDir()

	store, err := eventlog.OpenStore(dataDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	t.Cleanup(func() { _ = store.Close() })

	exps := domain.NewExpeditions()
	b := bus.New(store, nil)
	b.Subscribe("scout.expeditions", func(_ context.Context, e eventlog.Envelope) error {
		return exps.Apply(e)
	})

	vault, err := domain.OpenEquipmentVault(filepath.Join(dataDir, "scout-equipment.json"))
	if err != nil {
		t.Fatalf("OpenEquipmentVault: %v", err)
	}

	launcher := &fakeLauncher{enabled: true}
	h := manage.New(manage.Options{
		Bus:         b,
		Projects:    stubProjects{bySlug: map[string]api.Project{"demo": {Slug: "demo", Path: projDir}}},
		Expeditions: exps,
		Vault:       vault,
		Reports:     domain.NewReportStore(dataDir),
		Launcher:    launcher,
		DataDir:     dataDir,
		Now:         func() time.Time { return time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC) },
	})

	return h, store, launcher
}

func TestHandler_EndToEndScoutWorkflowAndSecretIsolation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	projDir := t.TempDir()
	h, store, launcher := newTestScoutHandler(t, projDir)

	apiKey := "brave-fixture-4455"
	en := true

	if _, err := h.UpsertEquipment("brave", api.UpsertScoutEquipmentRequest{
		Enabled: &en,
		Token:   &apiKey,
	}); err != nil {
		t.Fatalf("UpsertEquipment: %v", err)
	}

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{
		Topic:        "tokenizer from scratch",
		Objective:    "Understand BPE merge tables and byte-level fallback",
		EquipmentIDs: []string{"agent-browser", "brave"},
		Profile:      "agy",
		AutoStart:    true,
	})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	if exp.Status != domain.StatusRunning || len(launcher.launched) != 1 || launcher.launched[0].Env["BRAVE_API_KEY"] != apiKey {
		t.Fatalf("unexpected auto-start state: status=%q launched=%d", exp.Status, len(launcher.launched))
	}

	if gotBase := filepath.Base(launcher.launched[0].Cwd); gotBase != "scouts" {
		t.Fatalf("global scout Cwd = %q, want stable .../scouts workspace directory", launcher.launched[0].Cwd)
	}

	logBytes, err := os.ReadFile(store.LogPath(domain.GlobalStreamSlug))
	if err != nil || strings.Contains(string(logBytes), apiKey) {
		t.Fatalf("eventlog check failed: err=%v leaked=%v", err, strings.Contains(string(logBytes), apiKey))
	}

	assertReportAndExport(ctx, t, h, exp.ID, projDir)
}

func assertReportAndExport(ctx context.Context, t *testing.T, h *manage.Handler, expID, projDir string) {
	t.Helper()

	src := 5
	if _, err := h.UpdateWaypoint(ctx, expID, "wp-1", api.UpdateScoutWaypointRequest{
		Status:       domain.WaypointDone,
		Note:         "BPE fundamentals mapped",
		SourcesCount: &src,
	}); err != nil {
		t.Fatalf("UpdateWaypoint: %v", err)
	}

	md := "# Tokenizer From Scratch\n\nDetailed synthesis of BPE and Unigram.\n"

	saved, err := h.SaveReport(ctx, expID, api.SaveScoutReportRequest{
		Markdown: md,
		Complete: true,
		Summary:  "Ready for implementation",
	})
	if err != nil || saved.Status != domain.StatusDone || saved.ReportMarkdown != md {
		t.Fatalf("SaveReport failed: err=%v status=%q", err, saved.Status)
	}

	exported, err := h.ExportReport(ctx, expID, api.ExportScoutReportRequest{Project: "demo"})
	if err != nil || exported.Path != "docs/research/tokenizer-from-scratch.md" {
		t.Fatalf("ExportReport: err=%v path=%q", err, exported.Path)
	}

	diskBytes, err := os.ReadFile(filepath.Join(projDir, "docs", "research", "tokenizer-from-scratch.md")) //nolint:gosec // test TempDir path
	if err != nil || string(diskBytes) != md {
		t.Fatalf("exported file mismatch: err=%v content=%q", err, string(diskBytes))
	}
}

func TestHandler_InitSandboxAndSyncsReport(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	projDir := t.TempDir()
	h, _, _ := newTestScoutHandler(t, projDir)

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{
		Topic:     "Speculative Decoding",
		Objective: "Prototype draft-model verification loop",
		Sandbox:   &api.ScoutSandboxConfig{Enabled: true, MarimoPort: 2744},
	})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	if exp.Sandbox == nil || exp.Sandbox.Status != domain.SandboxStatusReady || exp.Sandbox.MarimoPort != 2744 {
		t.Fatalf("expected provisioned sandbox on create, got %+v", exp.Sandbox)
	}

	st, err := h.GetSandbox(exp.ID)
	if err != nil {
		t.Fatalf("GetSandbox: %v", err)
	}

	if !strings.Contains(st.Commands.CreateCmd, "openshell sandbox create") || len(st.Files) < 8 {
		t.Fatalf("unexpected sandbox status: cmds=%+v files=%v", st.Commands, st.Files)
	}

	md := "# Speculative Decoding\n\n| Metric | Value |\n| --- | --- |\n| Speedup | 2.4x |\n"
	if _, err := h.SaveReport(ctx, exp.ID, api.SaveScoutReportRequest{Markdown: md, Complete: true}); err != nil {
		t.Fatalf("SaveReport: %v", err)
	}

	labReport, err := os.ReadFile(filepath.Join(st.Config.WorkspaceDir, "report.md"))
	if err != nil || string(labReport) != md {
		t.Fatalf("expected report.md synced into lab workspace, err=%v got=%q", err, string(labReport))
	}
}

func TestHandler_SendInputExpedition(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	projDir := t.TempDir()
	h, _, launcher := newTestScoutHandler(t, projDir)

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{
		Topic:     "Chat follow-up",
		Objective: "Verify sending chat messages to a running Scout expedition",
	})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	// Planned expedition rejects input with ErrExpeditionNotRunning.
	if _, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Text: "hello"}); !errors.Is(err, domain.ErrExpeditionNotRunning) {
		t.Fatalf("planned SendInput err = %v, want ErrExpeditionNotRunning", err)
	}

	if _, err := h.LaunchExpedition(ctx, exp.ID); err != nil {
		t.Fatalf("LaunchExpedition: %v", err)
	}

	// Empty message rejected.
	if _, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Text: "  "}); !errors.Is(err, domain.ErrEmptyMessage) {
		t.Fatalf("empty SendInput err = %v, want ErrEmptyMessage", err)
	}

	resp, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Text: "check benchmarks too"})
	if err != nil || !resp.Sent || resp.MissionID != exp.ID {
		t.Fatalf("SendInputExpedition = (%+v, %v)", resp, err)
	}

	if len(launcher.sent) != 1 || launcher.sent[0] != "check benchmarks too" {
		t.Fatalf("launcher.sent = %q, want 1 message", launcher.sent)
	}
}

func TestSendInputExpedition_RejectsArbitraryChords(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h, _, launcher := newTestScoutHandler(t, t.TempDir())

	exp, err := h.CreateExpedition(ctx, api.CreateScoutExpeditionRequest{
		Topic:     "Key validation",
		Objective: "Keep Scout expedition keys bounded to base allowlist",
	})
	if err != nil {
		t.Fatalf("CreateExpedition: %v", err)
	}

	if _, err := h.LaunchExpedition(ctx, exp.ID); err != nil {
		t.Fatalf("LaunchExpedition: %v", err)
	}

	for _, bad := range []string{"ctrl+k", "alt+j", "ctrl+c", "ctrl+shift+c", "shift+tab", "ctrl+z"} {
		if _, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Key: bad}); !errors.Is(err, domain.ErrEmptyMessage) {
			t.Fatalf("SendInputExpedition(%q) err = %v, want ErrEmptyMessage", bad, err)
		}
	}

	if len(launcher.sentKeys) != 0 {
		t.Fatalf("rejected chords reached launcher: %v", launcher.sentKeys)
	}

	if _, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Key: "ESC"}); err != nil {
		t.Fatalf("SendInputExpedition(ESC): %v", err)
	}

	if _, err := h.SendInputExpedition(ctx, exp.ID, api.SendMissionInputRequest{Key: "1"}); err != nil {
		t.Fatalf("SendInputExpedition(1): %v", err)
	}

	if len(launcher.sentKeys) != 2 || launcher.sentKeys[0] != "escape" || launcher.sentKeys[1] != "1" {
		t.Fatalf("launcher.sentKeys = %v, want [escape 1]", launcher.sentKeys)
	}
}
