package app_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

func writeFakeRexAPI(t *testing.T, stateDir string) string {
	t.Helper()

	script := `#!/bin/sh
set -e
STATE="` + stateDir + `"
if echo "$*" | grep -q "session.list"; then
  if [ -f "$STATE/session_created" ]; then
    echo '{"sessions":[{"session_id":"session:s1","label":"agentink-demo"}]}'
  else
    echo '{"sessions":[]}'
  fi
  exit 0
fi
if echo "$*" | grep -q "session.create"; then
  cat >/dev/null
  touch "$STATE/session_created"
  echo '{"session_id":"session:s1","initial_windows":[{"window_id":"window:w1","block_ids":["block:b1"],"revision":1}]}'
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
  if [ -f "$STATE/block_missing" ]; then
    echo 'Error: stream response "control-3" failed: block not found: block:b1 (status=404 code=not_found)' >&2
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
  touch "$STATE/block_closed"
  echo '{"block_id":"block:b1","revision":4}'
  exit 0
fi
if echo "$*" | grep -q "send-key"; then
  exit 0
fi
exit 0
`

	bin := filepath.Join(t.TempDir(), "fake-rex")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // test executable stub
		t.Fatal(err)
	}

	return bin
}

func TestApp_MissionLifecycleRestartReconcileAndHTTPAllowAnyRefusal(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	repoDir := t.TempDir()
	rexState := t.TempDir()
	fakeRex := writeFakeRexAPI(t, rexState)

	cfg := config.Config{
		DataDir:           dataDir,
		RenderOff:         true,
		RexBin:            fakeRex,
		EnableAgentLaunch: true,
		MaxActiveMissions: 4,
	}

	a, err := app.New(cfg, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProjectDemo, Path: repoDir}); err != nil {
		t.Fatalf("RegisterProject: %v", err)
	}

	st, err := c.Status(ctx)
	if err != nil || !st.AgentLaunchEnabled || st.MaxActiveMissions != 4 || len(st.AgentProfiles) != 3 {
		t.Fatalf("Status = (%+v, %v)", st, err)
	}

	// Launch and focus mission via Unix-equivalent Handler.
	assertLaunchAndFocusMission(ctx, t, c)

	// Close hub, delete hub.duckdb, mark Rex block missing, and restart:
	// post-replay reconciliation MUST mark M1 failed without re-launching.
	srv.Close()

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	assertRestartReconcileAndAllowAnyRefusal(t, cfg, dataDir, rexState)
}

func assertLaunchAndFocusMission(ctx context.Context, t *testing.T, c *client.Client) {
	t.Helper()

	m, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{
		Prompt:         "work on INK-4",
		IdempotencyKey: "k1",
		SpecID:         "INK-4",
	})
	if err != nil || m.Status != "running" || m.Handle["rex_block"] != "block:b1" {
		t.Fatalf("LaunchMission = (%+v, %v)", m, err)
	}

	// Focus works and returns graceful hint when no Rex.app client is attached.
	foc, err := c.FocusMission(ctx, m.MissionID)
	if err != nil || !foc.Focused || foc.AppSwitched || foc.Hint == "" {
		t.Fatalf("FocusMission = (%+v, %v)", foc, err)
	}
}

func assertRestartReconcileAndAllowAnyRefusal(t *testing.T, cfg config.Config, dataDir, rexState string) {
	t.Helper()

	ctx := context.Background()

	_ = os.Remove(profilePath(dataDir, "index.duckdb"))

	if err := os.WriteFile(filepath.Join(rexState, "block_missing"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfgAllowAny := cfg
	cfgAllowAny.HTTPAllowAny = true

	a2, err := app.New(cfgAllowAny, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New restart: %v", err)
	}
	defer func() { _ = a2.Close() }()

	srv2 := httptest.NewServer(a2.Handler())
	defer srv2.Close()

	c2 := client.NewHTTP(srv2.URL, srv2.Client())

	list, err := c2.Missions(ctx, map[string]string{"project": testProjectDemo})
	if err != nil || len(list) != 1 || list[0].Status != "failed" {
		t.Fatalf("Missions after restart reconcile = (%+v, %v)", list, err)
	}

	// MS-1: TCP WebHandler with HTTPAllowAny=true MUST refuse launch & preview with 403.
	for _, path := range []string{"/v1/missions", "/v1/missions/preview", "/v1/projects/demo/missions", "/v1/projects/demo/missions/preview", "/v1/missions/m1/requeue", "/v1/missions/m1/release"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8090"+path, bytes.NewBufferString(`{"prompt":"x"}`))
		req.Host = testLoopbackHost
		req.RemoteAddr = testLoopbackRemote
		req.Header.Set("Content-Type", "application/json")
		a2.WebHandler().ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("WebHandler %s with HTTPAllowAny=true got %d, want 403", path, rec.Code)
		}
	}
}

func waitMissionStatusByAPI(ctx context.Context, t *testing.T, c *client.Client, project, missionID, want string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		list, err := c.Missions(ctx, map[string]string{"project": project})
		if err == nil {
			for _, mv := range list {
				if mv.MissionID == missionID && mv.Status == want {
					return
				}
			}
		}

		time.Sleep(15 * time.Millisecond)
	}

	list, _ := c.Missions(ctx, map[string]string{"project": project})
	t.Fatalf("mission %s did not transition to %q: %+v", missionID, want, list)
}

func TestApp_ProfileMaxActiveMissionsUpdatesLiveAndDispatchesQueued(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	repoDir := t.TempDir()
	fakeRex := writeFakeRexAPI(t, t.TempDir())

	cfg := config.Config{
		DataDir:           dataDir,
		RenderOff:         true,
		RexBin:            fakeRex,
		EnableAgentLaunch: true,
		MaxActiveMissions: 1,
	}

	a, err := app.New(cfg, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProjectDemo, Path: repoDir}); err != nil {
		t.Fatalf("RegisterProject: %v", err)
	}

	m1, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{Prompt: "first", IdempotencyKey: "p1"})
	if err != nil || m1.Status != "running" {
		t.Fatalf("m1 = (%+v, %v), want running", m1, err)
	}

	m2, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{Prompt: "second", IdempotencyKey: "p2", ShareFolder: true})
	if err != nil || m2.Status != "queued" {
		t.Fatalf("m2 = (%+v, %v), want queued", m2, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, srv.URL+"/v1/steward/config", bytes.NewBufferString(`{"max_active_missions":100}`))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("PUT /v1/steward/config: %v", err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/steward/config status=%d, want 200", resp.StatusCode)
	}

	st, err := c.Status(ctx)
	if err != nil || st.MaxActiveMissions != 100 {
		t.Fatalf("Status after profile update = (%+v, %v), want max_active_missions=100", st, err)
	}

	waitMissionStatusByAPI(ctx, t, c, testProjectDemo, m2.MissionID, "running")
}

// TestApp_SecondMissionOfAFolderWaitsForTheOwner: the panel sees what a mission waits
// for, and starts it anyway from the same computer.
func TestApp_SecondMissionOfAFolderWaitsForTheOwner(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{
		DataDir:           t.TempDir(),
		RenderOff:         true,
		RexBin:            writeFakeRexAPI(t, t.TempDir()),
		EnableAgentLaunch: true,
		MaxActiveMissions: 4,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := t.Context()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProjectDemo, Path: t.TempDir()}); err != nil {
		t.Fatalf("RegisterProject: %v", err)
	}

	first, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{Prompt: "first"})
	if err != nil || first.Status != mission.MissionStatusRunning {
		t.Fatalf("first = (%+v, %v), want running", first, err)
	}

	second, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{Prompt: "second"})
	if err != nil {
		t.Fatal(err)
	}

	want := api.MissionWait{Reason: "folder", MissionID: first.MissionID}
	if second.Status != mission.MissionStatusQueued || second.WaitsFor == nil || *second.WaitsFor != want {
		t.Fatalf("second = %+v, want queued behind %s", second, first.MissionID)
	}

	rec := doTCPRequest(t, a.WebHandler(), http.MethodPost, "/v1/missions/"+second.MissionID+"/requeue", []byte(`{"share_folder":true}`), testContentJSON)
	if rec.Code != http.StatusOK {
		t.Fatalf("requeue from the panel = %d: %s", rec.Code, rec.Body)
	}

	waitMissionStatusByAPI(ctx, t, c, testProjectDemo, second.MissionID, mission.MissionStatusRunning)

	rec = doTCPRequest(t, a.Handler(), http.MethodPost, "/v1/missions/"+second.MissionID+"/requeue", []byte(`{"share_folder":true}`), testContentJSON)
	if rec.Code != http.StatusConflict {
		t.Errorf("requeue of a running mission on the socket = %d: %s, want 409", rec.Code, rec.Body)
	}
}

func TestFinishMission_LocalLaunchGuardRefusesRemote(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	fakeRex := writeFakeRexAPI(t, t.TempDir())

	// 1. HTTPAllowAny=true refuses POST /v1/missions/{id}/finish on WebHandler with 403.
	aAllowAny, err := app.New(config.Config{
		DataDir: t.TempDir(), RenderOff: true, RexBin: fakeRex,
		EnableAgentLaunch: true, HTTPAllowAny: true,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New allowAny: %v", err)
	}

	t.Cleanup(func() { _ = aAllowAny.Close() })

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://"+testLoopbackHost+"/v1/missions/m1/finish", http.NoBody)
	req.Host = testLoopbackHost
	req.RemoteAddr = testLoopbackRemote
	req.Header.Set("Content-Type", testContentJSON)
	aAllowAny.WebHandler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("WebHandler finish with HTTPAllowAny=true = %d, want 403", rec.Code)
	}

	// 2. Non-loopback RemoteAddr refuses POST /v1/missions/{id}/finish on WebHandler with 403.
	aLocal, err := app.New(config.Config{
		DataDir: t.TempDir(), RenderOff: true, RexBin: fakeRex,
		EnableAgentLaunch: true,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New local: %v", err)
	}

	t.Cleanup(func() { _ = aLocal.Close() })

	recNonLoop := httptest.NewRecorder()
	reqNonLoop := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://"+testLoopbackHost+"/v1/missions/m1/finish", http.NoBody)
	reqNonLoop.Host = testLoopbackHost
	reqNonLoop.RemoteAddr = "192.0.2.50:54321"
	reqNonLoop.Header.Set("Content-Type", testContentJSON)
	aLocal.WebHandler().ServeHTTP(recNonLoop, reqNonLoop)

	if recNonLoop.Code != http.StatusForbidden {
		t.Fatalf("WebHandler finish from non-loopback = %d, want 403", recNonLoop.Code)
	}

	// 3. RemoteHandler (bearer-authenticated remote client) refuses finish with 403.
	srv := httptest.NewServer(aLocal.Handler())
	t.Cleanup(srv.Close)

	c := client.NewHTTP(srv.URL, srv.Client())

	dev, err := c.AddDevice(ctx, api.AddDeviceRequest{Name: "tablet", Kind: "client"})
	if err != nil {
		t.Fatalf("AddDevice: %v", err)
	}

	recRem := httptest.NewRecorder()
	reqRem := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://"+testLoopbackHost+"/v1/missions/m1/finish", http.NoBody)
	reqRem.Host = testLoopbackHost
	reqRem.RemoteAddr = testLoopbackRemote
	reqRem.Header.Set("Content-Type", testContentJSON)
	reqRem.Header.Set("Authorization", "Bearer "+dev.Token)
	aLocal.RemoteHandler().ServeHTTP(recRem, reqRem)

	if recRem.Code != http.StatusForbidden {
		t.Fatalf("RemoteHandler finish = %d, want 403", recRem.Code)
	}

	// 4. Loopback WebHandler succeeds for a running local mission.
	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProjectDemo, Path: t.TempDir()}); err != nil {
		t.Fatalf("RegisterProject: %v", err)
	}

	m, err := c.LaunchMission(ctx, testProjectDemo, api.LaunchMissionRequest{Prompt: "finish me"})
	if err != nil || m.Status != mission.MissionStatusRunning {
		t.Fatalf("LaunchMission = (%+v, %v)", m, err)
	}

	recOK := doTCPRequest(t, aLocal.WebHandler(), http.MethodPost, "/v1/missions/"+m.MissionID+"/finish", nil, testContentJSON)
	if recOK.Code != http.StatusOK {
		t.Fatalf("loopback WebHandler finish = %d: %s, want 200", recOK.Code, recOK.Body)
	}
}
