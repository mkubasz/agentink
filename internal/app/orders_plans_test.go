package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

const (
	testPlansProject  = "orders-plans-demo"
	testOrderID       = "ord-custom-flow"
	testPlanID        = "q2-roadmap"
	testContentJSON   = "application/json"
	testHealthOnTrack = "on_track"
	testHealthAtRisk  = "at_risk"
	testCLIClaude     = "claude"
)

func TestOrdersAndPlans_FullHTTPFlow(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	h := a.Handler()

	registerTestProject(t, h, testPlansProject, repoDir)
	exerciseOrdersCRUD(t, h)
	exerciseOrdersDelete(t, h)
	exercisePlansFlow(t, h)

	if err := a.Close(); err != nil {
		t.Fatalf("app.Close: %v", err)
	}

	assertOrdersAndPlansSurvivedRestart(t, dataDir)
}

func registerTestProject(t *testing.T, h http.Handler, slug, repoDir string) {
	t.Helper()

	body, err := json.Marshal(api.RegisterProjectRequest{
		Slug: slug,
		Name: "Demo Project",
		Path: repoDir,
	})
	if err != nil {
		t.Fatalf("marshal register project: %v", err)
	}

	rec := doAppJSON(t, h, http.MethodPost, "/v1/projects", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/projects = %d: %s", rec.Code, rec.Body.String())
	}
}

func exerciseOrdersCRUD(t *testing.T, h http.Handler) {
	t.Helper()

	// Fresh store starts uninitialized and empty.
	rec := doAppJSON(t, h, http.MethodGet, "/v1/orders", nil)

	var listRes api.OrdersListResponse
	mustStatusDecode(t, rec, http.StatusOK, &listRes)

	if listRes.Initialized || len(listRes.Orders) != 0 {
		t.Fatalf("initial GET /v1/orders = %+v, want uninitialized empty", listRes)
	}

	// Import with seed_defaults seeds starter orders once.
	rec = doAppJSON(t, h, http.MethodPost, "/v1/orders/import", []byte(`{"orders":[],"seed_defaults":true}`))

	var importRes api.ImportOrdersResponse
	mustStatusDecode(t, rec, http.StatusOK, &importRes)

	if !importRes.Seeded || !importRes.Initialized || len(importRes.Orders) == 0 {
		t.Fatalf("POST /v1/orders/import seed_defaults = %+v", importRes)
	}

	// Create a new Order.
	createPayload, _ := json.Marshal(api.CreateOrderRequest{
		ID:     testOrderID,
		Name:   "Custom Flow Order",
		Role:   "Developer",
		Model:  "haiku",
		Tags:   []string{"backend", "api"},
		Prompt: "Implement {{feature}} cleanly.",
		Rubric: []api.OrderRubricItem{{Name: "Cites exact files", Weight: 50}},
		GoldenTests: []api.OrderGoldenTest{
			{ID: "gt-1", Input: "Add endpoint", Expected: "Returns 200", ProdStatus: "PASS"},
		},
	})

	rec = doAppJSON(t, h, http.MethodPost, "/v1/orders", createPayload)

	var createRes api.OrderResponse
	mustStatusDecode(t, rec, http.StatusCreated, &createRes)

	if createRes.Order.ID != testOrderID || createRes.Order.Version != "v1" {
		t.Fatalf("created order = %+v", createRes.Order)
	}

	// GET single order.
	rec = doAppJSON(t, h, http.MethodGet, "/v1/orders/"+testOrderID, nil)

	var getRes api.OrderResponse
	mustStatusDecode(t, rec, http.StatusOK, &getRes)

	if getRes.Order.Name != "Custom Flow Order" {
		t.Fatalf("GET /v1/orders/%s = %+v", testOrderID, getRes.Order)
	}

	// PUT partial update preserves tags while updating prompt.
	rec = doAppJSON(t, h, http.MethodPut, "/v1/orders/"+testOrderID, []byte(`{"prompt":"Implement {{feature}} with tests."}`))

	var updRes api.OrderResponse
	mustStatusDecode(t, rec, http.StatusOK, &updRes)

	if updRes.Order.Prompt != "Implement {{feature}} with tests." || len(updRes.Order.Tags) != 2 {
		t.Fatalf("PUT partial update = %+v", updRes.Order)
	}
}

func exerciseOrdersDelete(t *testing.T, h http.Handler) {
	t.Helper()

	rec := doAppJSON(t, h, http.MethodDelete, "/v1/orders/"+testOrderID, nil)

	var delRes api.DeleteOrderResponse
	mustStatusDecode(t, rec, http.StatusOK, &delRes)

	if delRes.Deleted != testOrderID {
		t.Fatalf("DELETE response = %+v", delRes)
	}
}

func exercisePlansFlow(t *testing.T, h http.Handler) {
	t.Helper()

	createBody, _ := json.Marshal(api.CreatePlanRequest{
		ID:      testPlanID,
		Title:   "Q2 Release Roadmap",
		Health:  testHealthOnTrack,
		Summary: "Core deliverables for Q2.",
	})

	rec := doAppJSON(t, h, http.MethodPost, "/v1/projects/"+testPlansProject+"/plans", createBody)

	var created api.PlanResponse
	mustStatusDecode(t, rec, http.StatusCreated, &created)

	if created.Plan.ID != testPlanID || created.Plan.Health != testHealthOnTrack || created.Plan.PlanHash == "" {
		t.Fatalf("created plan = %+v", created.Plan)
	}

	// GET /v1/plans roundtrip returns additive health and plan_hash.
	rec = doAppJSON(t, h, http.MethodGet, "/v1/plans?project="+testPlansProject, nil)

	var plans []api.PlanView
	mustStatusDecode(t, rec, http.StatusOK, &plans)

	if len(plans) != 1 || plans[0].Health != testHealthOnTrack || plans[0].PlanHash != created.Plan.PlanHash {
		t.Fatalf("GET /v1/plans = %+v", plans)
	}

	// Stale plan_hash returns 409 Conflict.
	staleHealth := testHealthAtRisk
	staleBody, _ := json.Marshal(api.UpdatePlanRequest{
		PlanHash: "0000000000000000000000000000000000000000000000000000000000000000",
		Health:   &staleHealth,
	})
	rec = doAppJSON(t, h, http.MethodPatch, "/v1/projects/"+testPlansProject+"/plans/"+testPlanID, staleBody)

	if rec.Code != http.StatusConflict {
		t.Fatalf("PATCH stale hash = %d (%s), want 409", rec.Code, rec.Body.String())
	}

	// Valid PATCH updates health and rotates plan_hash.
	nextHealth := testHealthAtRisk
	patchBody, _ := json.Marshal(api.UpdatePlanRequest{
		PlanHash: created.Plan.PlanHash,
		Health:   &nextHealth,
	})

	rec = doAppJSON(t, h, http.MethodPatch, "/v1/projects/"+testPlansProject+"/plans/"+testPlanID, patchBody)

	var patched api.PlanResponse
	mustStatusDecode(t, rec, http.StatusOK, &patched)

	if patched.Plan.Health != testHealthAtRisk || patched.Plan.PlanHash == "" || patched.Plan.PlanHash == created.Plan.PlanHash {
		t.Fatalf("PATCH plan = %+v", patched.Plan)
	}
}

func assertOrdersAndPlansSurvivedRestart(t *testing.T, dataDir string) {
	t.Helper()

	info, err := os.Stat(filepath.Join(dataDir, "orders.json"))
	if err != nil {
		t.Fatalf("stat orders.json: %v", err)
	}

	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("orders.json mode = %04o, want 0600", mode)
	}

	a2, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("restart app.New: %v", err)
	}
	defer func() { _ = a2.Close() }()

	h2 := a2.Handler()

	rec := doAppJSON(t, h2, http.MethodGet, "/v1/orders", nil)

	var listRes api.OrdersListResponse
	mustStatusDecode(t, rec, http.StatusOK, &listRes)

	if !listRes.Initialized || len(listRes.Orders) == 0 {
		t.Fatalf("orders after restart = %+v", listRes)
	}

	for _, o := range listRes.Orders {
		if o.ID == testOrderID {
			t.Fatalf("deleted order %q resurrected after restart", testOrderID)
		}
	}

	rec = doAppJSON(t, h2, http.MethodGet, "/v1/plans?project="+testPlansProject, nil)

	var plans []api.PlanView
	mustStatusDecode(t, rec, http.StatusOK, &plans)

	if len(plans) != 1 || plans[0].Health != testHealthAtRisk {
		t.Fatalf("plans after restart = %+v", plans)
	}
}

func TestOrdersAndPlans_LocalLaunchGuardTCP(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	a, err := app.New(config.Config{
		DataDir:      dataDir,
		RenderOff:    true,
		HTTPAllowAny: true,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	registerTestProject(t, a.Handler(), testPlansProject, repoDir)

	web := a.WebHandler()

	// Read endpoints remain accessible over TCP even when HTTPAllowAny is true.
	for _, path := range []string{"/v1/orders", "/v1/plans"} {
		rec := doTCPRequest(t, web, http.MethodGet, path, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("TCP GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	// Every Orders write and Base Plan write route is blocked with 403.
	guarded := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/v1/orders", `{"name":"Blocked","prompt":"x"}`},
		{http.MethodPost, "/v1/orders/import", `{"orders":[],"seed_defaults":true}`},
		{http.MethodPut, "/v1/orders/ord-test", `{"name":"Blocked"}`},
		{http.MethodDelete, "/v1/orders/ord-test", ""},
		{http.MethodPost, "/v1/improve/runs", `{"kind":"prompt","order_id":"ord-test"}`},
		{http.MethodPost, "/v1/projects/" + testPlansProject + "/plans", `{"id":"blocked","title":"Blocked"}`},
		{http.MethodPatch, "/v1/projects/" + testPlansProject + "/plans/blocked", `{"plan_hash":"abc","health":"on_track"}`},
	}

	for _, tc := range guarded {
		rec := doTCPRequest(t, web, tc.method, tc.path, []byte(tc.body), testContentJSON)
		if rec.Code != http.StatusForbidden {
			t.Errorf("TCP %s %s with HTTPAllowAny=true = %d (%s), want 403", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	assertTCPLoopbackContentTypeRules(t)
}

func TestOrders_TheSocketCannotSetTheJudge(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()

	const body = `{"id":"ord-improve-judge","name":"Judge","prompt":"All is well."}`

	if rec := doAppJSON(t, a.Handler(), http.MethodPost, "/v1/orders", []byte(body)); rec.Code != http.StatusForbidden {
		t.Errorf("over the socket: %d %s, want 403", rec.Code, rec.Body.String())
	}

	if rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/orders", testContentJSON, body); rec.Code != http.StatusCreated {
		t.Errorf("in the panel: %d %s, want 201", rec.Code, rec.Body.String())
	}
}

func assertTCPLoopbackContentTypeRules(t *testing.T) {
	t.Helper()

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		HTTPAllowAny: false,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	web := a.WebHandler()

	rec := doTCPRequest(t, web, http.MethodPost, "/v1/orders", []byte(`{"id":"ord-tcp","name":"TCP Order","prompt":"Hello"}`), testContentJSON)
	if rec.Code != http.StatusCreated {
		t.Fatalf("TCP POST /v1/orders = %d: %s", rec.Code, rec.Body.String())
	}

	// A bodyless DELETE needs the Content-Type too.
	rec = doTCPRequest(t, web, http.MethodDelete, "/v1/orders/ord-tcp", nil, "")
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("TCP DELETE without Content-Type = %d, want 415", rec.Code)
	}

	rec = doTCPRequest(t, web, http.MethodDelete, "/v1/orders/ord-tcp", nil, testContentJSON)
	if rec.Code != http.StatusOK {
		t.Fatalf("TCP DELETE with JSON Content-Type = %d: %s", rec.Code, rec.Body.String())
	}
}

// watchCLIs puts stand-ins for the model programs first in PATH. The function it
// returns fails the test when one of them was started.
func watchCLIs(t *testing.T) (untouched func()) {
	t.Helper()

	bin, sentinel := t.TempDir(), filepath.Join(t.TempDir(), "cli-invoked")
	script := "#!/bin/sh\necho invoked >> \"" + sentinel + "\"\nexit 1\n"

	for _, name := range []string{testCLIClaude, testProfileAgy, "pi", "codex", "gemini"} {
		path := filepath.Join(bin, name)
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chmod(path, 0o700); err != nil { //nolint:gosec // executable test stub in t.TempDir()
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	return func() {
		t.Helper()

		if _, err := os.Stat(sentinel); !errors.Is(err, os.ErrNotExist) {
			t.Error("a model program of this computer was started")
		}
	}
}

// refusePromptRun expects that a hub which may not call a model starts no run.
func refusePromptRun(t *testing.T, a *app.App) {
	t.Helper()

	rec := doAppJSON(t, a.Handler(), http.MethodPost, "/v1/orders/import", []byte(`{"orders":[],"seed_defaults":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed: %d %s", rec.Code, rec.Body.String())
	}

	rec = doLoopbackWebReq(t, a, http.MethodPost, "/v1/improve/runs", testContentJSON, `{"kind":"prompt","project":"shop","order_id":"ord-spec-architect"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no model, no score") {
		t.Errorf("start: %d %s, want 409 no model, no score", rec.Code, rec.Body.String())
	}
}

func TestImprove_ZeroValueConfigStartsNoCLI(t *testing.T) { //nolint:paralleltest // it sets PATH
	untouched := watchCLIs(t)

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()

	refusePromptRun(t, a)
	untouched()
}

func TestImprove_OfflineStewardStartsNoCLI(t *testing.T) { //nolint:paralleltest // it sets PATH
	untouched := watchCLIs(t)

	a, err := app.New(config.Config{
		DataDir: t.TempDir(), RenderOff: true, HTTPListen: config.DefaultHTTPListen, EnableAgentLaunch: true, StewardOffline: true,
	}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()

	rec := doAppJSON(t, a.Handler(), http.MethodGet, "/v1/steward/config", nil)

	var sc api.StewardConfigPublic
	mustStatusDecode(t, rec, http.StatusOK, &sc)

	for _, p := range sc.Providers {
		if p.Kind == "cli" && p.Available {
			t.Errorf("an offline Steward offers the CLI provider %q", p.ID)
		}
	}

	refusePromptRun(t, a)
	untouched()
}

func TestPlanCreate_SSEAndPersistence(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	srv := httptest.NewServer(a.Handler())

	t.Cleanup(func() { srv.Close(); _ = a.Close() })

	registerTestProject(t, a.Handler(), testPlansProject, repoDir)

	sseCtx, cancelSSE := context.WithTimeout(context.Background(), time.Minute)
	defer cancelSSE()

	eventsCh := subscribeSSE(sseCtx, t, srv.URL+"/v1/events")

	// POST creates docs/plans/<id>.md, updates GET /v1/plans, and emits SpecsRescanned SSE.
	createBody, _ := json.Marshal(api.CreatePlanRequest{
		ID:      testPlanID,
		Title:   "Live SSE Plan",
		Health:  testHealthOnTrack,
		Summary: "Testing persistence and SSE.",
	})

	rec := doAppJSON(t, a.Handler(), http.MethodPost, "/v1/projects/"+testPlansProject+"/plans", createBody)

	var created api.PlanResponse
	mustStatusDecode(t, rec, http.StatusCreated, &created)

	planPath := filepath.Join(repoDir, "docs", "plans", testPlanID+".md")

	diskBytes, err := os.ReadFile(planPath) //nolint:gosec // test temp dir plan path
	if err != nil {
		t.Fatalf("read created plan file: %v", err)
	}

	if !strings.Contains(string(diskBytes), "health: on_track") || !strings.Contains(string(diskBytes), "<!-- spec-queue -->") {
		t.Fatalf("unexpected plan file contents:\n%s", string(diskBytes))
	}

	waitForSSEEvent(t, eventsCh, watchspecs.EventSpecsRescanned, testPlansProject)

	// PATCH updates disk, GET /v1/plans, and emits SpecsRescanned SSE again.
	newHealth := "off_track"
	patchBody, _ := json.Marshal(api.UpdatePlanRequest{
		PlanHash: created.Plan.PlanHash,
		Health:   &newHealth,
	})

	rec = doAppJSON(t, a.Handler(), http.MethodPatch, "/v1/projects/"+testPlansProject+"/plans/"+testPlanID, patchBody)

	var patched api.PlanResponse
	mustStatusDecode(t, rec, http.StatusOK, &patched)

	if patched.Plan.Health != "off_track" {
		t.Fatalf("patched plan = %+v", patched.Plan)
	}

	diskAfter, err := os.ReadFile(planPath) //nolint:gosec // test temp dir plan path
	if err != nil {
		t.Fatalf("read patched plan file: %v", err)
	}

	if !strings.Contains(string(diskAfter), "health: off_track") {
		t.Fatalf("expected updated health on disk, got:\n%s", string(diskAfter))
	}

	waitForSSEEvent(t, eventsCh, watchspecs.EventSpecsRescanned, testPlansProject)

	rec = doAppJSON(t, a.Handler(), http.MethodGet, "/v1/plans?project="+testPlansProject, nil)

	var plans []api.PlanView
	mustStatusDecode(t, rec, http.StatusOK, &plans)

	if len(plans) != 1 || plans[0].Health != "off_track" || plans[0].PlanHash != patched.Plan.PlanHash {
		t.Fatalf("GET /v1/plans after PATCH = %+v", plans)
	}

	// Verify Orders writes publish OrdersUpdated SSE as well.
	rec = doAppJSON(t, a.Handler(), http.MethodPost, "/v1/orders", []byte(`{"id":"ord-sse","name":"SSE Order","prompt":"Hello"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/orders = %d: %s", rec.Code, rec.Body.String())
	}

	waitForSSEEvent(t, eventsCh, "OrdersUpdated", "")
}

func doAppJSON(t *testing.T, h http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}

	req := httptest.NewRequestWithContext(context.Background(), method, "http://unix"+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", testContentJSON)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func doTCPRequest(t *testing.T, h http.Handler, method, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}

	req := httptest.NewRequestWithContext(context.Background(), method, "http://"+config.DefaultHTTPListen+path, reader)
	req.Host = config.DefaultHTTPListen
	req.RemoteAddr = "127.0.0.1:54321"

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func mustStatusDecode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, dst any) {
	t.Helper()

	if rec.Code != wantStatus {
		t.Fatalf("HTTP %d (%s), want %d", rec.Code, rec.Body.String(), wantStatus)
	}

	if dst == nil {
		return
	}

	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode JSON (%s): %v", rec.Body.String(), err)
	}
}

func subscribeSSE(ctx context.Context, t *testing.T, url string) <-chan api.EventStreamMessage {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open SSE stream: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()

		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}

	ch := make(chan api.EventStreamMessage, 32)
	connected := make(chan struct{})

	go readSSEStream(ctx, resp.Body, ch, connected)

	select {
	case <-connected:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE connection")
	}

	return ch
}

func readSSEStream(ctx context.Context, body io.ReadCloser, ch chan<- api.EventStreamMessage, connected chan<- struct{}) {
	defer func() {
		_ = body.Close()

		close(ch)
	}()

	scanner := bufio.NewScanner(body)
	signaled := false

	for scanner.Scan() {
		line := scanner.Text()
		if !signaled && strings.HasPrefix(line, ": connected") {
			signaled = true

			close(connected)

			continue
		}

		msg, ok := parseSSEDataLine(line)
		if !ok {
			continue
		}

		select {
		case ch <- msg:
		case <-ctx.Done():
			return
		}
	}

	if !signaled {
		close(connected)
	}
}

func parseSSEDataLine(line string) (api.EventStreamMessage, bool) {
	if !strings.HasPrefix(line, "data: ") {
		return api.EventStreamMessage{}, false
	}

	var msg api.EventStreamMessage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &msg); err != nil {
		return api.EventStreamMessage{}, false
	}

	return msg, true
}

func waitForSSEEvent(t *testing.T, ch <-chan api.EventStreamMessage, wantType, wantProject string) {
	t.Helper()

	deadline := time.After(time.Minute)

	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				t.Fatalf("SSE stream closed before receiving %s (project=%q)", wantType, wantProject)
			}

			if msg.Type == wantType && (wantProject == "" || msg.Project == wantProject) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE event %s (project=%q)", wantType, wantProject)
		}
	}
}

func TestWebHandler_TrustedProxyLiftsLaunchGuardOnlyForAllowedHost(t *testing.T) {
	t.Parallel()

	const host = "agentink.example.com"

	a, err := app.New(config.Config{
		DataDir:          t.TempDir(),
		RenderOff:        true,
		HTTPAllowAny:     true,
		HTTPTrustProxy:   true,
		HTTPAllowedHosts: []string{host},
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	web := a.WebHandler()

	send := func(reqHost string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+reqHost+"/v1/orders",
			strings.NewReader(`{"id":"ord-proxy","name":"Proxy Order","prompt":"Hello"}`))
		req.Host = reqHost
		req.RemoteAddr = "10.42.0.9:40000" // the proxy, not loopback
		req.Header.Set("Content-Type", testContentJSON)

		rec := httptest.NewRecorder()
		web.ServeHTTP(rec, req)

		return rec.Code
	}

	if got := send(host); got != http.StatusCreated {
		t.Fatalf("POST /v1/orders via allowed host = %d, want 201", got)
	}

	if got := send("evil.example.com"); got != http.StatusForbidden {
		t.Fatalf("POST /v1/orders via unlisted host = %d, want 403", got)
	}
}
