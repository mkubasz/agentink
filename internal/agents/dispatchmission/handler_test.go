package dispatchmission_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

type fakeProjects struct{ bySlug map[string]api.Project }

func (f fakeProjects) Get(slug string) (api.Project, error) {
	p, ok := f.bySlug[slug]
	if !ok {
		return api.Project{}, errors.New("not found")
	}

	return p, nil
}

type fakeRuntime struct {
	mu            sync.Mutex
	launchCalls   int
	stopCalls     int
	focusCalls    int
	launchErr     error
	lastReq       domain.LaunchRequest
	lastStopData  map[string]string
	launchStarted chan string
	releaseLaunch chan struct{}
}

func (*fakeRuntime) Kind() string { return "rex" }

func (*fakeRuntime) Capabilities() domain.RuntimeCapabilities {
	return domain.RuntimeCapabilities{SupportsFocus: true, SupportsStop: true, SupportsInteractiveTerminal: true}
}

func (f *fakeRuntime) Launch(_ context.Context, req domain.LaunchRequest) (domain.LaunchHandle, error) {
	f.mu.Lock()
	f.launchCalls++
	f.lastReq = req
	started := f.launchStarted
	release := f.releaseLaunch
	launchErr := f.launchErr
	f.mu.Unlock()

	if started != nil {
		started <- req.MissionID
	}

	if release != nil {
		<-release
	}

	if launchErr != nil {
		return domain.LaunchHandle{}, launchErr
	}

	return domain.LaunchHandle{
		RuntimeKind: "rex",
		Data: map[string]string{
			"rex_session": "session:1",
			"rex_window":  "window:1",
			"rex_block":   "block:" + req.MissionID,
		},
	}, nil
}

func (*fakeRuntime) Inspect(context.Context, domain.LaunchHandle) (domain.InspectResult, error) {
	return domain.InspectResult{State: domain.InspectRunning}, nil
}

func (f *fakeRuntime) Focus(_ context.Context, _ domain.LaunchHandle) (domain.FocusResult, error) {
	f.mu.Lock()
	f.focusCalls++
	f.mu.Unlock()

	return domain.FocusResult{Focused: true, AppSwitched: false, Hint: "switch manually"}, nil
}

func (f *fakeRuntime) Stop(_ context.Context, h domain.LaunchHandle) error {
	f.mu.Lock()
	f.stopCalls++
	f.lastStopData = h.Data
	f.mu.Unlock()

	return nil
}

func setupDispatch(t *testing.T, enableLaunch bool, maxActive int) (*dispatchmission.Handler, *fakeRuntime, string) {
	t.Helper()

	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("# rules"), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := domain.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	skills, err := domain.ParseSkillsJSON([]byte(`{"rules":[{"id":"r1","match":{"project_types":["go"]},"items":[{"kind":"doc","path":"CLAUDE.md","label":"Rules"},{"kind":"doc","path":"missing.md"}]}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	rt := &fakeRuntime{}
	now := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)

	h := dispatchmission.New(dispatchmission.Options{
		Bus:          b,
		Projects:     fakeProjects{bySlug: map[string]api.Project{"agentink": {Slug: "agentink", Path: repo, Type: "go"}}},
		Missions:     missions,
		Skills:       skills,
		Runtime:      rt,
		EnableLaunch: enableLaunch,
		MaxActive:    maxActive,
		Now: func() time.Time {
			now = now.Add(time.Millisecond)

			return now
		},
	})

	return h, rt, repo
}

func TestDispatchMission_OptInDisabledAllowsPreviewRefusesLaunch(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, false, 4)

	// Preview works when launch is disabled and injects CLAUDE.md while warning about missing.md.
	prev, err := h.Preview("agentink", api.MissionPreviewRequest{Prompt: "run /spec INK-4"})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}

	if len(prev.Items) != 1 || len(prev.Warnings) != 1 || !strings.Contains(prev.CommandPreview, "CLAUDE.md") || !strings.Contains(prev.BriefPreview, "CLAUDE.md") {
		t.Fatalf("Preview = %+v", prev)
	}

	// Launch is refused with ErrLaunchDisabled (403) and zero runtime calls.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/missions", h.HandleLaunch)

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/projects/agentink/missions", bytes.NewBufferString(`{"prompt":"go"}`))
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden || rt.launchCalls != 0 {
		t.Fatalf("disabled launch code=%d calls=%d", rec.Code, rt.launchCalls)
	}
}

func TestDispatchMission_LaunchDedupConcurrencyCapFocusStopAndFailure(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, true, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/missions", h.HandleLaunch)
	mux.HandleFunc("GET /v1/missions", h.HandleList)
	mux.HandleFunc("POST /v1/missions/{id}/focus", h.HandleFocus)
	mux.HandleFunc("POST /v1/missions/{id}/stop", h.HandleStop)

	postJSON := func(target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, target, bytes.NewBufferString(body))
		mux.ServeHTTP(rec, req)

		return rec
	}

	// Launch #1 -> 201 Created.
	r1 := postJSON("/v1/projects/agentink/missions", `{"prompt":"work on INK-4","idempotency_key":"k1","spec_id":"INK-4"}`)
	if r1.Code != http.StatusCreated {
		t.Fatalf("launch 1 status=%d body=%s", r1.Code, r1.Body.String())
	}

	var m1 api.MissionView
	if err := json.Unmarshal(r1.Body.Bytes(), &m1); err != nil {
		t.Fatal(err)
	}

	if m1.Status != domain.MissionStatusRunning || m1.Handle["rex_session"] != "session:1" {
		t.Fatalf("m1 = %+v", m1)
	}

	// Duplicate idempotency_key "k1" -> 200 OK without spawning a second mission.
	rDup := postJSON("/v1/projects/agentink/missions", `{"prompt":"work on INK-4","idempotency_key":"k1"}`)
	if rDup.Code != http.StatusOK || rt.launchCalls != 1 {
		t.Fatalf("dedup status=%d calls=%d", rDup.Code, rt.launchCalls)
	}

	// Different key while maxActive=1 is occupied -> 409 Conflict.
	rCap := postJSON("/v1/projects/agentink/missions", `{"prompt":"second","idempotency_key":"k2"}`)
	if rCap.Code != http.StatusConflict {
		t.Fatalf("cap status=%d, want 409", rCap.Code)
	}

	// Focus active mission -> 200 OK.
	assertFocusStopAndRecovery(t, postJSON, rt, m1.MissionID)
}

func assertFocusStopAndRecovery(
	t *testing.T,
	postJSON func(target, body string) *httptest.ResponseRecorder,
	rt *fakeRuntime,
	missionID string,
) {
	t.Helper()

	rFoc := postJSON("/v1/missions/"+missionID+"/focus", `{}`)
	if rFoc.Code != http.StatusOK || rt.focusCalls != 1 {
		t.Fatalf("focus status=%d calls=%d body=%s", rFoc.Code, rt.focusCalls, rFoc.Body.String())
	}

	// Stop active mission -> 200 OK, status stopped; second Stop -> 409 Conflict.
	rStop := postJSON("/v1/missions/"+missionID+"/stop", `{}`)
	if rStop.Code != http.StatusOK || rt.stopCalls != 1 {
		t.Fatalf("stop status=%d calls=%d body=%s", rStop.Code, rt.stopCalls, rStop.Body.String())
	}

	rStop2 := postJSON("/v1/missions/"+missionID+"/stop", `{}`)
	if rStop2.Code != http.StatusConflict {
		t.Fatalf("second stop status=%d, want 409", rStop2.Code)
	}

	// Runtime unavailable -> 503 Service Unavailable and slot released.
	rt.launchErr = domain.ErrRuntimeUnavailable

	rFail := postJSON("/v1/projects/agentink/missions", `{"prompt":"retry","idempotency_key":"k3"}`)
	if rFail.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status=%d, want 503", rFail.Code)
	}

	// Retry after runtime recovers succeeds with new key -> 201 Created.
	rt.launchErr = nil

	rRetry := postJSON("/v1/projects/agentink/missions", `{"prompt":"retry ok","idempotency_key":"k4"}`)
	if rRetry.Code != http.StatusCreated {
		t.Fatalf("retry status=%d, want 201", rRetry.Code)
	}
}

func TestDispatchMission_ConcurrentStopDuringInFlightLaunchClosesSpawnedBlock(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, true, 4)
	rt.launchStarted = make(chan string, 1)
	rt.releaseLaunch = make(chan struct{})

	var (
		wg       sync.WaitGroup
		launchMv api.MissionView
		launchEr error
	)

	wg.Add(1)

	go func() {
		defer wg.Done()

		launchMv, _, launchEr = h.Launch(context.Background(), "agentink", api.LaunchMissionRequest{
			Prompt:         "work on INK-4",
			IdempotencyKey: "race-k1",
		})
	}()

	// Deterministic latch: hold Launch mid-flight while Stop transitions mission to sticky stopped.
	missionID := <-rt.launchStarted

	stopped, err := h.Stop(context.Background(), missionID)
	if err != nil || stopped.Status != domain.MissionStatusStopped {
		t.Fatalf("concurrent Stop = (%+v, %v)", stopped, err)
	}

	close(rt.releaseLaunch)
	wg.Wait()

	if launchEr != nil || launchMv.Status != domain.MissionStatusStopped {
		t.Fatalf("Launch after concurrent Stop = (%+v, %v)", launchMv, launchEr)
	}

	rt.mu.Lock()
	stopCalls := rt.stopCalls
	stoppedBlock := rt.lastStopData["rex_block"]
	rt.mu.Unlock()

	if stopCalls != 1 || stoppedBlock != "block:"+missionID {
		t.Fatalf("expected spawned block %q to be closed once on concurrent stop, got calls=%d block=%q", "block:"+missionID, stopCalls, stoppedBlock)
	}
}
