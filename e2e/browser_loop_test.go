//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	e2eSecretWords = "SECRET_BROWSER_WORDS_XYZ"
	e2eSpecDoc     = `---
id: INK-3
title: Browser hub E2E
step: developer
status: doing
level: high
mode: session
branch: feature/hub
updated: 2026-12-10
tags: [spec/INK-3, step/developer, branch/feature-hub, status/doing, area/security]
---
<!-- spec-card -->

# INK-3 — Browser hub E2E

## Summary
End-to-end browser dogfooding loop.

## Plan
- [x] 1. Contracts
- [ ] 2. Live panel

## Log
- 2026-12-10 10:00 — opened
`
	e2ePlanDoc = `# Dogfooding Hub

<!-- spec-queue -->
1. INK-3 — Browser hub E2E
2. INK-4 — Rex launcher
`
)

func TestE2E_BrowserLoop(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	socket := filepath.Join(dir, "hub.sock")
	repo := filepath.Join(dir, "repos", "agentink")
	rexLog := filepath.Join(dir, "rex.log")
	fakeRex := writeFakeRexScript(t, dir, rexLog)

	seedBrowserRepo(t, repo)

	a, err := app.New(config.Config{
		DataDir:        dataDir,
		SocketPath:     socket,
		RenderOff:      true,
		ObsidianBackup: e2eModeOff,
		RexBin:         fakeRex,
	}, "e2e", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	webURL, stopServers := serveUnixAndWeb(t, a, socket)
	ink := binary(t, "agentink-cli")

	env := append(os.Environ(), "AGENTINK_SOCKET="+socket, "REX_BLOCK=blk-e2e")

	mustRun(t, inkCmd(ink, "project", "add", repo, "--slug", "agentink", "--orchestrator", "rex", "--type", "go", "--tag", "hub"), env, repo)

	assertWebPanelAndSecurity(t, webURL)
	assertSpecMoveAndPlanNext(t, ink, env, repo, filepath.Join(repo, "docs", "specs", "INK-3-hub.md"))

	qID := runWaitAskAndBrowserConfirm(t, ink, env, repo, webURL)
	assertFakeRexWakeup(t, rexLog, qID)
	assertAnsweredTab(t, webURL, qID)
	assertPlansReflectMove(t, webURL)

	// Hold an active /v1/events SSE stream open across stopServers() to prove
	// BaseContext terminates SSE streams without hanging shutdown.
	sseResp := openSSEStream(t, webURL+"/v1/events")
	defer func() { _ = sseResp.Body.Close() }()

	stopServers()

	if err := a.Close(); err != nil {
		t.Fatalf("a.Close: %v", err)
	}

	assertDuckDBDeleteAndRebuild(t, dataDir, qID)
}

func assertPlansReflectMove(t *testing.T, webURL string) {
	t.Helper()

	resp := doHTTP(t, http.MethodGet, webURL+"/v1/plans?project=agentink", nil, nil)
	defer func() { _ = resp.Body.Close() }()

	var plans []api.PlanView
	if err := json.NewDecoder(resp.Body).Decode(&plans); err != nil || len(plans) != 1 || len(plans[0].Items) < 1 || plans[0].Items[0].Column != "QA" {
		t.Fatalf("GET /v1/plans after move = err:%v plans:%+v", err, plans)
	}
}

func openSSEStream(t *testing.T, target string) *http.Response {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 0}

	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("open SSE %s: err=%v resp=%v", target, err, resp)
	}

	return resp
}

func writeFakeRexScript(t *testing.T, dir, logPath string) string {
	t.Helper()

	scriptPath := filepath.Join(dir, "fake-rex.sh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + logPath + "\"\n"

	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil { //nolint:gosec // executable test helper script in temp dir
		t.Fatal(err)
	}

	return scriptPath
}

func seedBrowserRepo(t *testing.T, repo string) {
	t.Helper()

	specFile := filepath.Join(repo, "docs", "specs", "INK-3-hub.md")
	planFile := filepath.Join(repo, "docs", "plans", "dogfooding-hub.md")

	if err := os.MkdirAll(filepath.Dir(specFile), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(planFile), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(specFile, []byte(e2eSpecDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(planFile, []byte(e2ePlanDoc), 0o600); err != nil {
		t.Fatal(err)
	}
}

func serveUnixAndWeb(t *testing.T, a *app.App, socket string) (string, func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())

	unixLn, err := httpapi.ListenUnix(ctx, socket)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	tcpLn, err := httpapi.ListenLoopback(ctx, "127.0.0.1:0", false)
	if err != nil {
		cancel()

		_ = unixLn.Close()

		t.Fatal(err)
	}

	done := make(chan struct{}, 2)

	go func() { _ = httpapi.Serve(ctx, unixLn, a.Handler()); done <- struct{}{} }()
	go func() { _ = httpapi.Serve(ctx, tcpLn, a.WebHandler()); done <- struct{}{} }()

	stopped := false
	stop := func() {
		if stopped {
			return
		}

		stopped = true
		start := time.Now()

		cancel()
		<-done
		<-done

		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Errorf("server shutdown took %v, want < 2s", elapsed)
		}
	}

	t.Cleanup(func() { stop(); _ = a.Close() })

	return "http://" + tcpLn.Addr().String(), stop
}

func assertWebPanelAndSecurity(t *testing.T, webURL string) {
	t.Helper()

	resp := doHTTP(t, http.MethodGet, webURL+"/", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", resp.StatusCode)
	}

	_ = resp.Body.Close()

	fontResp := doHTTP(t, http.MethodGet, webURL+"/fonts/Vollkorn-Variable.ttf", nil, nil)
	if fontResp.StatusCode != http.StatusOK {
		t.Fatalf("GET font = %d", fontResp.StatusCode)
	}

	_ = fontResp.Body.Close()

	// /v1/devices must be hidden over TCP (404).
	devResp := doHTTP(t, http.MethodGet, webURL+"/v1/devices", nil, nil)
	if devResp.StatusCode != http.StatusNotFound {
		t.Fatalf("TCP GET /v1/devices = %d, want 404", devResp.StatusCode)
	}

	_ = devResp.Body.Close()

	// Cross-origin POST rejected with 403.
	csrfResp := doHTTP(t, http.MethodPost, webURL+"/v1/workspace/refresh", strings.NewReader(`{}`), map[string]string{
		e2eHeaderContentType: "application/json",
		"Origin":             "http://evil.example",
		"Sec-Fetch-Site":     "cross-site",
	})
	if csrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST = %d, want 403", csrfResp.StatusCode)
	}

	_ = csrfResp.Body.Close()

	// Non-JSON POST rejected with 415.
	ctResp := doHTTP(t, http.MethodPost, webURL+"/v1/workspace/refresh", strings.NewReader("hi"), map[string]string{
		"Content-Type": "text/plain",
	})
	if ctResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON POST = %d, want 415", ctResp.StatusCode)
	}

	_ = ctResp.Body.Close()
}

func assertSpecMoveAndPlanNext(t *testing.T, ink string, env []string, repo, specFile string) {
	t.Helper()

	mv := string(mustRun(t, inkCmd(ink, "spec", "move", "INK-3", "qa", "--note", "ready for qa"), env, repo))
	if !strings.Contains(mv, "-> QA (doing)") {
		t.Fatalf("spec move output = %q", mv)
	}

	disk := string(mustRead(t, specFile))
	if !strings.Contains(disk, "tags: [spec/INK-3, step/qa, branch/feature-hub, status/doing, area/security]") {
		t.Fatalf("tags not preserved:\n%s", disk)
	}

	next := string(mustRun(t, inkCmd(ink, "plan", "next", "dogfooding-hub"), env, repo))
	if !strings.Contains(next, "INK-3") || !strings.Contains(next, "QA") {
		t.Fatalf("plan next = %q", next)
	}
}

func runWaitAskAndBrowserConfirm(t *testing.T, ink string, env []string, repo, webURL string) string {
	t.Helper()

	question := `{"kind":"decision","title":"Ship browser hub?","spec_id":"INK-3","area":"security","options":[{"key":"A","label":"Yes","recommended":true},{"key":"B","label":"Wait"}]}`

	type waitRes struct {
		out []byte
		err error
	}

	done := make(chan waitRes, 1)

	go func() {
		cmd := inkCmd(ink, "--json", "ask", "--wait", "8s", "-")
		cmd.Env = env
		cmd.Dir = repo
		cmd.Stdin = strings.NewReader(question)

		out, err := cmd.CombinedOutput()
		done <- waitRes{out: out, err: err}
	}()

	var qID string

	waitFor(t, 4*time.Second, func() bool {
		resp := doHTTP(t, http.MethodGet, webURL+"/v1/inbox?status=pending&plan_id=dogfooding-hub", nil, nil)
		defer func() { _ = resp.Body.Close() }()

		var rows []api.InboxRow
		if json.NewDecoder(resp.Body).Decode(&rows) == nil && len(rows) == 1 {
			qID = rows[0].QuestionID

			return true
		}

		return false
	})

	payload := `{"question_rev":1,"fields":{"choice":{"kind":"choice","value":"A","confidence":1,"confirmed":true}},"words":"` + e2eSecretWords + `","actor":"owner"}`

	ansResp := doHTTP(t, http.MethodPost, webURL+"/v1/questions/"+qID+"/answer", strings.NewReader(payload), map[string]string{
		"Content-Type":   "application/json",
		"Origin":         webURL,
		"Sec-Fetch-Site": "same-origin",
	})
	defer func() { _ = ansResp.Body.Close() }()

	if ansResp.StatusCode != http.StatusOK {
		t.Fatalf("browser answer POST = %d", ansResp.StatusCode)
	}

	res := <-done
	if res.err != nil {
		t.Fatalf("agentink-cli ask --wait failed: %v\n%s", res.err, string(res.out))
	}

	if !strings.Contains(string(res.out), e2eSecretWords) {
		t.Fatalf("agentink-cli ask --wait output missing answer words: %s", string(res.out))
	}

	return qID
}

func assertFakeRexWakeup(t *testing.T, rexLog, qID string) {
	t.Helper()

	waitFor(t, 4*time.Second, func() bool {
		b, err := os.ReadFile(rexLog) //nolint:gosec // temp file path

		return err == nil && strings.Contains(string(b), "send-key")
	})

	logged := string(mustRead(t, rexLog))
	if !strings.Contains(logged, "--autostart=false") || !strings.Contains(logged, "--block blk-e2e") || !strings.Contains(logged, "agentink-cli answer "+qID+" --json") {
		t.Fatalf("unexpected rex log:\n%s", logged)
	}

	if strings.Contains(logged, e2eSecretWords) {
		t.Fatalf("SECURITY VIOLATION: answer words leaked into rex:\n%s", logged)
	}
}

func assertAnsweredTab(t *testing.T, webURL, qID string) {
	t.Helper()

	resp := doHTTP(t, http.MethodGet, webURL+"/v1/inbox?status=answered", nil, nil)
	defer func() { _ = resp.Body.Close() }()

	var rows []api.InboxRow
	if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || rows[0].QuestionID != qID {
		t.Fatalf("answered inbox = %+v, want %s", rows, qID)
	}
}

func assertDuckDBDeleteAndRebuild(t *testing.T, dataDir, qID string) {
	t.Helper()

	dbPath := filepath.Join(dataDir, "hub.duckdb")
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + ".wal")

	a2, err := app.New(config.Config{DataDir: dataDir, RenderOff: true, ObsidianBackup: "off", RexBin: "off"}, "e2e", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("restart app.New: %v", err)
	}

	tcpLn, err := httpapi.ListenLoopback(context.Background(), "127.0.0.1:0", false)
	if err != nil {
		_ = a2.Close()

		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { _ = httpapi.Serve(ctx, tcpLn, a2.WebHandler()); close(done) }()

	webURL := "http://" + tcpLn.Addr().String()
	assertAnsweredTab(t, webURL, qID)
	assertSpecsAfterRebuild(t, webURL)

	cancel()
	<-done

	if err := a2.Close(); err != nil {
		t.Fatal(err)
	}

	assertRebuiltDuckCounts(t, dbPath)
}

func assertSpecsAfterRebuild(t *testing.T, webURL string) {
	t.Helper()

	specResp := doHTTP(t, http.MethodGet, webURL+"/v1/specs?plan_id=dogfooding-hub", nil, nil)
	defer func() { _ = specResp.Body.Close() }()

	var specs []api.SpecSummary
	if err := json.NewDecoder(specResp.Body).Decode(&specs); err != nil || len(specs) != 1 || specs[0].Column != "QA" {
		t.Fatalf("specs after DuckDB rebuild: err=%v specs=%+v", err, specs)
	}
}

func assertRebuiltDuckCounts(t *testing.T, dbPath string) {
	t.Helper()

	rawDB, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatalf("open rebuilt hub.duckdb: %v", err)
	}
	defer func() { _ = rawDB.Close() }()

	var qCount, sCount, pCount int

	if err := rawDB.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM questions").Scan(&qCount); err != nil {
		t.Fatal(err)
	}

	if err := rawDB.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM specs").Scan(&sCount); err != nil {
		t.Fatal(err)
	}

	if err := rawDB.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM plans").Scan(&pCount); err != nil {
		t.Fatal(err)
	}

	if qCount != 1 || sCount != 1 || pCount != 1 {
		t.Fatalf("rebuilt DuckDB counts = q:%d s:%d p:%d, want 1/1/1", qCount, sCount, pCount)
	}
}

func doHTTP(t *testing.T, method, target string, body *strings.Reader, headers map[string]string) *http.Response {
	t.Helper()

	var reader *bytes.Reader

	if body != nil {
		var buf bytes.Buffer

		_, _ = buf.ReadFrom(body)
		reader = bytes.NewReader(buf.Bytes())
	} else {
		reader = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(context.Background(), method, target, reader)
	if err != nil {
		t.Fatal(err)
	}

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}

	return resp
}
