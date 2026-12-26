package dispatchmission_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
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

func (f fakeProjects) List() []api.Project { return slices.Collect(maps.Values(f.bySlug)) }

type fakeRuntime struct {
	mu            sync.Mutex
	launchCalls   int
	stopCalls     int
	focusCalls    int
	sendCalls     int
	sendKeyCalls  int
	inspectCalls  int
	launchErr     error
	stopErr       error
	inspectErr    error
	inspectState  runtime.InspectState // running when empty
	inspectHeld   chan struct{}        // when set, an answer comes only after it closes
	lifeCalls     int
	lifeErr       error // Rex is silent
	sendErr       error
	lastReq       runtime.LaunchRequest
	launched      []string // the missions, as they came
	lastStopData  map[string]string
	lastSentText  string
	lastSentKey   string
	lastSentData  map[string]string
	onLaunch      func() // what the agent does at once
	launchStarted chan string
	releaseLaunch chan struct{}
}

func (*fakeRuntime) Kind() string { return "rex" }

func (*fakeRuntime) Capabilities() runtime.RuntimeCapabilities {
	return runtime.RuntimeCapabilities{
		SupportsFocus:               true,
		SupportsStop:                true,
		SupportsSendInput:           true,
		SupportsInteractiveTerminal: true,
	}
}

func (f *fakeRuntime) Launch(ctx context.Context, req runtime.LaunchRequest) (runtime.LaunchHandle, error) {
	f.mu.Lock()
	f.launchCalls++
	f.lastReq = req
	f.launched = append(f.launched, req.MissionID)
	started := f.launchStarted
	release := f.releaseLaunch
	launchErr := f.launchErr
	onLaunch := f.onLaunch
	f.mu.Unlock()

	if onLaunch != nil {
		onLaunch()
	}

	if started != nil {
		started <- req.MissionID
	}

	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return runtime.LaunchHandle{}, &runtime.LaunchCutError{Err: ctx.Err()}
		}
	}

	if launchErr != nil {
		return runtime.LaunchHandle{}, launchErr
	}

	return runtime.LaunchHandle{
		RuntimeKind: "rex",
		Data: map[string]string{
			testKeyRexSession: testRexSession,
			"rex_window":      "window:1",
			testKeyRexBlock:   "block:" + req.MissionID,
		},
	}, nil
}

func (f *fakeRuntime) Inspect(context.Context, runtime.LaunchHandle) (runtime.InspectResult, error) {
	f.mu.Lock()
	f.inspectCalls++
	state, err, held := cmp.Or(f.inspectState, runtime.InspectRunning), f.inspectErr, f.inspectHeld
	f.mu.Unlock()

	if held != nil {
		<-held
	}

	return runtime.InspectResult{State: state}, err
}

func (f *fakeRuntime) Answers(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.lifeCalls++

	return f.lifeErr
}

func (f *fakeRuntime) Focus(_ context.Context, _ runtime.LaunchHandle) (runtime.FocusResult, error) {
	f.mu.Lock()
	f.focusCalls++
	f.mu.Unlock()

	return runtime.FocusResult{Focused: true, AppSwitched: false, Hint: "switch manually"}, nil
}

func (f *fakeRuntime) SendInput(_ context.Context, h runtime.LaunchHandle, text string) error {
	f.mu.Lock()
	f.sendCalls++
	f.lastSentText = text
	f.lastSentData = h.Data
	err := f.sendErr
	f.mu.Unlock()

	return err
}

func (f *fakeRuntime) SendKey(_ context.Context, h runtime.LaunchHandle, key string) error {
	f.mu.Lock()
	f.sendKeyCalls++
	f.lastSentKey = key
	f.lastSentData = h.Data
	err := f.sendErr
	f.mu.Unlock()

	return err
}

func (f *fakeRuntime) Stop(_ context.Context, h runtime.LaunchHandle) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.stopCalls++
	f.lastStopData = h.Data

	return f.stopErr
}

func setupDispatch(t *testing.T, enableLaunch bool, maxActive int) (*dispatchmission.Handler, *fakeRuntime, string) {
	t.Helper()

	return setupDispatchWith(t, enableLaunch, maxActive, func(*dispatchmission.Options) {})
}

func setupDispatchWith(t *testing.T, enableLaunch bool, maxActive int, with func(*dispatchmission.Options)) (*dispatchmission.Handler, *fakeRuntime, string) {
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
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	skills, err := profiles.ParseSkillsJSON([]byte(`{"rules":[{"id":"r1","match":{"project_types":["go"]},"items":[{"kind":"doc","path":"CLAUDE.md","label":"Rules"},{"kind":"doc","path":"missing.md"}]}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	rt := &fakeRuntime{}
	now := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)

	opts := dispatchmission.Options{
		Bus:          b,
		Projects:     fakeProjects{bySlug: map[string]api.Project{testProjectAgentInk: {Slug: testProjectAgentInk, Path: repo, Type: "go"}}},
		Missions:     missions,
		Skills:       skills,
		Runtime:      rt,
		EnableLaunch: enableLaunch,
		MaxActive:    maxActive,
		DataDir:      t.TempDir(),
		Now: func() time.Time {
			now = now.Add(time.Millisecond)

			return now
		},
	}
	with(&opts)

	return dispatchmission.New(opts), rt, repo
}

func TestDispatchMission_OptInDisabledAllowsPreviewRefusesLaunch(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, false, 4)

	// Preview works when launch is disabled and injects CLAUDE.md while warning about missing.md.
	prev, err := h.Preview(t.Context(), "agentink", api.MissionPreviewRequest{Prompt: "run /spec INK-4"})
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

	if m1.Status != mission.MissionStatusRunning || m1.Handle[testKeyRexSession] != testRexSession {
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
	rt.launchErr = runtime.ErrRuntimeUnavailable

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
	if err != nil || stopped.Status != mission.MissionStatusStopped {
		t.Fatalf("concurrent Stop = (%+v, %v)", stopped, err)
	}

	close(rt.releaseLaunch)
	wg.Wait()

	if launchEr != nil || launchMv.Status != mission.MissionStatusStopped {
		t.Fatalf("Launch after concurrent Stop = (%+v, %v)", launchMv, launchEr)
	}

	rt.mu.Lock()
	stopCalls := rt.stopCalls
	stoppedBlock := rt.lastStopData[testKeyRexBlock]
	rt.mu.Unlock()

	if stopCalls != 1 || stoppedBlock != "block:"+missionID {
		t.Fatalf("expected spawned block %q to be closed once on concurrent stop, got calls=%d block=%q", "block:"+missionID, stopCalls, stoppedBlock)
	}
}

func newGlobalMissionMux(h *dispatchmission.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/missions/preview", h.HandlePreview)
	mux.HandleFunc("POST /v1/missions", h.HandleLaunch)
	mux.HandleFunc("GET /v1/missions", h.HandleList)
	mux.HandleFunc("POST /v1/missions/{id}/input", h.HandleSendInput)
	mux.HandleFunc("POST /v1/missions/{id}/stop", h.HandleStop)

	return mux
}

func postMissionJSON(mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewBufferString(body))
	mux.ServeHTTP(rec, req)

	return rec
}

func TestDispatchMission_GlobalStandaloneMissionDefaultCwd(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, true, 4)
	mux := newGlobalMissionMux(h)

	// Preview without project resolves default <dataDir>/missions cwd.
	prevRec := postMissionJSON(mux, "/v1/missions/preview", `{"prompt":"standalone audit"}`)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("global preview code=%d body=%s", prevRec.Code, prevRec.Body.String())
	}

	var prev api.MissionPreviewResponse
	if err := json.Unmarshal(prevRec.Body.Bytes(), &prev); err != nil || filepath.Base(prev.Cwd) != "missions" {
		t.Fatalf("global preview = (%+v, %v), want cwd .../missions", prev, err)
	}

	// Launch with default cwd succeeds with Project="" and valid stream project.
	r1 := postMissionJSON(mux, "/v1/missions", `{"prompt":"solo task","idempotency_key":"solo-1"}`)
	if r1.Code != http.StatusCreated {
		t.Fatalf("global launch code=%d body=%s", r1.Code, r1.Body.String())
	}

	var m1 api.MissionView
	if err := json.Unmarshal(r1.Body.Bytes(), &m1); err != nil {
		t.Fatalf("decode m1: %v", err)
	}

	if m1.Project != "" || filepath.Base(m1.Cwd) != "missions" || m1.Status != mission.MissionStatusRunning {
		t.Fatalf("global m1 = %+v", m1)
	}

	if rt.lastReq.Project != mission.GlobalMissionProject {
		t.Fatalf("runtime project = %q, want %q", rt.lastReq.Project, mission.GlobalMissionProject)
	}

	// Dedup by idempotency key works for global missions too.
	if rDup := postMissionJSON(mux, "/v1/missions", `{"prompt":"solo task","idempotency_key":"solo-1"}`); rDup.Code != http.StatusOK {
		t.Fatalf("global dedup code=%d, want 200", rDup.Code)
	}

	// Stopping a global mission succeeds cleanly without empty eventlog project errors.
	if stopRec := postMissionJSON(mux, "/v1/missions/"+m1.MissionID+"/stop", `{}`); stopRec.Code != http.StatusOK {
		t.Fatalf("stop global mission code=%d body=%s", stopRec.Code, stopRec.Body.String())
	}
}

func TestDispatchMission_GlobalStandaloneMissionCustomCwdAndValidation(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, true, 4)
	mux := newGlobalMissionMux(h)

	// Relative and missing custom cwds are rejected with 400.
	for _, body := range []string{
		`{"prompt":"bad cwd","cwd":"relative/dir"}`,
		`{"prompt":"missing cwd","cwd":"/nonexistent/agentink/dir-xyz"}`,
	} {
		if rec := postMissionJSON(mux, "/v1/missions", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid cwd %s code=%d, want 400", body, rec.Code)
		}
	}

	// Launch with explicit custom cwd preserves custom cwd and lists under missions-global filter.
	customDir := t.TempDir()
	bodyBytes, _ := json.Marshal(api.LaunchMissionRequest{
		Prompt:         "work in custom folder",
		Cwd:            customDir,
		IdempotencyKey: "solo-2",
	})

	r2 := postMissionJSON(mux, "/v1/missions", string(bodyBytes))
	if r2.Code != http.StatusCreated {
		t.Fatalf("custom cwd launch code=%d body=%s", r2.Code, r2.Body.String())
	}

	var m2 api.MissionView
	if err := json.Unmarshal(r2.Body.Bytes(), &m2); err != nil {
		t.Fatalf("decode m2: %v", err)
	}

	if m2.Project != "" || m2.Cwd != customDir || rt.lastReq.Cwd != customDir {
		t.Fatalf("custom cwd m2 = %+v (lastReq.Cwd=%q)", m2, rt.lastReq.Cwd)
	}

	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/missions?project="+mission.GlobalMissionProject, nil))

	var listed []api.MissionView
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].MissionID != m2.MissionID {
		t.Fatalf("list global missions = (%+v, %v), want 1 (%s)", listed, err, m2.MissionID)
	}
}

func TestDispatchMission_SendInputValidationAndStateTransition(t *testing.T) {
	t.Parallel()

	hOff, _, _ := setupDispatch(t, false, 4)
	muxOff := newGlobalMissionMux(hOff)

	if rec := postMissionJSON(muxOff, "/v1/missions/M1/input", `{"text":"hello"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled SendInput code=%d, want 403", rec.Code)
	}

	h, rt, _ := setupDispatch(t, true, 4)
	mux := newGlobalMissionMux(h)

	m := launchGlobalMissionForTest(t, mux, `{"prompt":"initial task","idempotency_key":"chat-1"}`)

	for _, tc := range []struct {
		name string
		path string
		body string
		want int
	}{
		{"empty input", "/v1/missions/" + m.MissionID + "/input", `{"text":"   "}`, http.StatusBadRequest},
		{"unknown mission", "/v1/missions/UNKNOWN/input", `{"text":"hi"}`, http.StatusNotFound},
	} {
		if rec := postMissionJSON(mux, tc.path, tc.body); rec.Code != tc.want {
			t.Fatalf("%s code=%d, want %d", tc.name, rec.Code, tc.want)
		}
	}

	rec := postMissionJSON(mux, "/v1/missions/"+m.MissionID+"/input", `{"text":"line 1\r\nline 2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid SendInput code=%d body=%s", rec.Code, rec.Body.String())
	}

	var resp api.SendMissionInputResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.Sent || resp.MissionID != m.MissionID {
		t.Fatalf("SendInput resp = (%+v, %v)", resp, err)
	}

	if rt.sendCalls != 1 || rt.lastSentText != "line 1\nline 2" {
		t.Fatalf("runtime got sendCalls=%d text=%q", rt.sendCalls, rt.lastSentText)
	}

	if stopRec := postMissionJSON(mux, "/v1/missions/"+m.MissionID+"/stop", `{}`); stopRec.Code != http.StatusOK {
		t.Fatalf("stop code=%d", stopRec.Code)
	}

	if afterStop := postMissionJSON(mux, "/v1/missions/"+m.MissionID+"/input", `{"text":"too late"}`); afterStop.Code != http.StatusConflict {
		t.Fatalf("stopped mission SendInput code=%d, want 409", afterStop.Code)
	}
}

func launchGlobalMissionForTest(t *testing.T, mux *http.ServeMux, body string) api.MissionView {
	t.Helper()

	rec := postMissionJSON(mux, "/v1/missions", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("launch code=%d body=%s", rec.Code, rec.Body.String())
	}

	var m api.MissionView
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode mission: %v", err)
	}

	return m
}

const (
	testProjectAgentInk = "agentink"
	testProfileClaude   = "claude"

	testKeyRexSession   = "rex_session"
	testRexSession      = "session:1"
	testKeyRexBlock     = "rex_block"
	testBlockExt2       = "block:ext-2"
	testClaudeSessionID = "claude-uuid-1"
)

func TestDispatchMission_InjectsInboxProtocolOnlyForCodingAgents(t *testing.T) {
	t.Parallel()

	h, rt, repo := setupDispatch(t, true, 4)

	prev, err := h.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{
		Profile: profileAgy,
		SpecID:  "INK-9",
		Prompt:  "implement sync",
	})
	if err != nil {
		t.Fatalf("Preview agy: %v", err)
	}

	for _, want := range []string{"AgentInk mission protocol:", "agentink-cli ask --project agentink --spec-id INK-9", "ask_question", "CLAUDE.md"} {
		if !strings.Contains(prev.BriefPreview, want) || !strings.Contains(prev.Preamble, want) {
			t.Errorf("Preview missing %q in preamble/brief:\n%s", want, prev.BriefPreview)
		}
	}

	_, _, err = h.Launch(context.Background(), testProjectAgentInk, api.LaunchMissionRequest{
		Profile:        profileAgy,
		SpecID:         "INK-9",
		IdempotencyKey: "k-inbox-proto",
		Prompt:         "implement sync",
	})
	if err != nil {
		t.Fatalf("Launch agy: %v", err)
	}

	joined := strings.Join(rt.lastReq.Command, " ")
	if !strings.Contains(joined, "agentink-cli ask --project agentink --spec-id INK-9") {
		t.Fatalf("launched command missing inbox protocol: %s", joined)
	}

	// Non-coding-agent profile (/bin/sh probe) must NOT receive English preamble.
	probeProfiles, err := profiles.ParseProfilesJSON([]byte(`{"profiles":[{"id":"probe","binary":"/bin/sh","prompt_flag":"-c"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	probeHandler := dispatchmission.New(dispatchmission.Options{
		Projects: fakeProjects{bySlug: map[string]api.Project{testProjectAgentInk: {Slug: testProjectAgentInk, Path: repo}}},
		Profiles: probeProfiles,
	})

	probePrev, err := probeHandler.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{
		Profile: "probe",
		Prompt:  "echo ok",
	})
	if err != nil {
		t.Fatalf("Preview probe: %v", err)
	}

	if probePrev.BriefPreview != "echo ok" || strings.Contains(probePrev.CommandPreview, "AgentInk mission protocol") {
		t.Fatalf("probe preview unexpectedly injected protocol: %+v", probePrev)
	}
}

// The module block comes from outside the context. It is in the prompt of a
// launch and of a reopen with a prompt; it shrinks, then goes, before a launch
// would fail on the prompt limit.
func TestDispatchMission_ModuleContextGivesWayToThePromptLimit(t *testing.T) {
	t.Parallel()

	const (
		fullBlock  = "- modules with the other project's commits"
		briefBlock = "- modules"
	)

	repo := t.TempDir()
	h := dispatchmission.New(dispatchmission.Options{
		Projects: fakeProjects{bySlug: map[string]api.Project{testProjectAgentInk: {Slug: testProjectAgentInk, Path: repo}}},
		Modules: func(_ context.Context, project string) profiles.ModuleContext {
			if project != testProjectAgentInk {
				t.Errorf("modules asked for %q", project)
			}

			return profiles.ModuleContext{Full: fullBlock, Brief: briefBlock, Warnings: []string{"other project is slow"}}
		},
	})

	preview := func(prompt string) api.MissionPreviewResponse {
		t.Helper()

		prev, err := h.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{Profile: testProfileClaude, Prompt: prompt})
		if err != nil {
			t.Fatalf("Preview with %d bytes: %v", len(prompt), err)
		}

		return prev
	}

	short := preview("x")
	if !strings.Contains(short.BriefPreview, "project.\n"+fullBlock+"\n- For any") || len(short.Warnings) != 1 {
		t.Fatalf("short prompt = %q, warnings %v", short.BriefPreview, short.Warnings)
	}

	// The longest goal that fits with the full block, then one byte more.
	room := profiles.MaxPromptBytes - len(short.BriefPreview) + 1

	if got := preview(strings.Repeat("x", room)); !strings.Contains(got.BriefPreview, fullBlock) {
		t.Fatal("the full block was dropped from a prompt that fits")
	}

	if got := preview(strings.Repeat("x", room+1)); strings.Contains(got.BriefPreview, fullBlock) || !strings.Contains(got.BriefPreview, briefBlock+"\n") || len(got.Warnings) != 2 {
		t.Fatalf("over the limit by one byte: warnings %v", got.Warnings)
	}

	room += len(fullBlock) + 1
	if got := preview(strings.Repeat("x", room)); strings.Contains(got.BriefPreview, briefBlock) || len(got.BriefPreview) != profiles.MaxPromptBytes {
		t.Fatalf("the longest prompt has %d bytes and still holds a block", len(got.BriefPreview))
	}
}

func TestDispatchMission_LaunchAndReopenCarryTheModuleContext(t *testing.T) {
	t.Parallel()

	const block = "- modules of this project"

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	rt := &reconnectRuntime{}
	h := dispatchmission.New(dispatchmission.Options{
		Bus:          b,
		Projects:     stubProjects{items: []api.Project{{Slug: testProjectAgentInk, Path: t.TempDir()}}},
		Missions:     missions,
		Runtime:      rt,
		EnableLaunch: true,
		DataDir:      t.TempDir(),
		Modules: func(context.Context, string) profiles.ModuleContext {
			return profiles.ModuleContext{Full: block, Brief: block}
		},
	})

	m, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Profile: testProfileClaude, IdempotencyKey: "k-modules", Prompt: "go"})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	if _, err := h.Stop(t.Context(), m.MissionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if _, err := h.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{Prompt: "go on"}); err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	if len(rt.launches) != 2 {
		t.Fatalf("launches = %d, want 2", len(rt.launches))
	}

	for i, l := range rt.launches {
		if !strings.Contains(strings.Join(l.Command, " "), "project.\n"+block+"\n- For any") {
			t.Errorf("launch %d has no module block: %v", i, l.Command)
		}
	}
}

func TestDispatchMission_SendInputKeyForClaudePermission(t *testing.T) {
	t.Parallel()

	h, rt, _ := setupDispatch(t, true, 4)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/missions", h.HandleLaunch)
	mux.HandleFunc("POST /v1/missions/{id}/input", h.HandleSendInput)

	launchRec := postMissionJSON(mux, "/v1/projects/agentink/missions", `{"prompt":"check build","profile":"claude","idempotency_key":"k-claude-key"}`)
	if launchRec.Code != http.StatusCreated {
		t.Fatalf("launch code=%d body=%s", launchRec.Code, launchRec.Body.String())
	}

	var m api.MissionView
	if err := json.Unmarshal(launchRec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}

	// Reject both text and key, or unsafe key.
	for _, body := range []string{`{"text":"hi","key":"1"}`, `{"key":"ctrl+c"}`} {
		if rec := postMissionJSON(mux, "/v1/missions/"+m.MissionID+"/input", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s code=%d, want 400", body, rec.Code)
		}
	}

	// Valid numbered choice key "2" sends via KeySender without SendInput paste.
	if rec := postMissionJSON(mux, "/v1/missions/"+m.MissionID+"/input", `{"key":"2"}`); rec.Code != http.StatusOK {
		t.Fatalf("send key 2 code=%d body=%s", rec.Code, rec.Body.String())
	}

	if rt.sendKeyCalls != 1 || rt.lastSentKey != "2" || rt.sendCalls != 0 {
		t.Fatalf("runtime keyCalls=%d lastKey=%q textCalls=%d", rt.sendKeyCalls, rt.lastSentKey, rt.sendCalls)
	}
}

func TestDispatchMission_InjectsProjectWorkspaceAndSpecFlowInstructions(t *testing.T) {
	t.Parallel()

	h, rt, repo := setupDispatch(t, true, 4)

	prev, err := h.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{
		Profile:  testProfileClaude,
		Workflow: "spec-flow",
		Prompt:   "Add drag and drop production plan",
	})
	if err != nil {
		t.Fatalf("Preview spec-flow: %v", err)
	}

	for _, want := range []string{
		"Target workspace: project agentink",
		repo,
		"do not guess another project",
		"Workflow: `spec-flow`",
		"spec-new",
		"agentink-cli spec new",
		"agentink-cli spec move",
		"Quest Board",
	} {
		if !strings.Contains(prev.BriefPreview, want) {
			t.Errorf("spec-flow BriefPreview missing %q:\n%s", want, prev.BriefPreview)
		}
	}

	_, _, err = h.Launch(context.Background(), testProjectAgentInk, api.LaunchMissionRequest{
		Profile:        testProfileClaude,
		Workflow:       "spec-flow",
		IdempotencyKey: "k-spec-flow",
		Prompt:         "Add drag and drop production plan",
	})
	if err != nil {
		t.Fatalf("Launch spec-flow: %v", err)
	}

	joined := strings.Join(rt.lastReq.Command, " ")
	if !strings.Contains(joined, "Workflow: `spec-flow`") || !strings.Contains(joined, repo) {
		t.Fatalf("launched spec-flow command missing workflow or cwd context: %s", joined)
	}

	// Single Mission should still include project workspace without forcing spec-flow instructions.
	singlePrev, err := h.Preview(t.Context(), testProjectAgentInk, api.MissionPreviewRequest{
		Profile:  testProfileClaude,
		Workflow: "Single Mission",
		Prompt:   "Check production drag and drop view",
	})
	if err != nil {
		t.Fatalf("Preview Single Mission: %v", err)
	}

	if !strings.Contains(singlePrev.BriefPreview, repo) {
		t.Errorf("Single Mission missing workspace cwd %q:\n%s", repo, singlePrev.BriefPreview)
	}

	if strings.Contains(singlePrev.BriefPreview, "agentink-cli spec new") {
		t.Errorf("Single Mission unexpectedly injected spec-flow instructions:\n%s", singlePrev.BriefPreview)
	}
}
