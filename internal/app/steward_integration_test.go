package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/app"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const (
	intContentTypeHeader = "Content-Type"
	intJSONContentType   = "application/json"
	intFakeProviderID    = "fake-claude"
	intWarmSessionID     = "int-tab-000001"
	intProjectSlug       = "demo"
	intRoleUser          = "user"
)

type rawSSEEvent struct {
	Event string
	Data  string
}

func TestStewardAndDeliveryEndToEnd_WebHandler(t *testing.T) {
	t.Parallel()

	runINK20WebHandlerIntegration(t)
}

func TestWebHandler_INK20Integration(t *testing.T) {
	t.Parallel()

	runINK20WebHandlerIntegration(t)
}

func runINK20WebHandlerIntegration(t *testing.T) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("unix-only fake CLI and rex process test")
	}

	t.Run("warm_steward_session_and_delete_guards", func(t *testing.T) {
		t.Parallel()

		runWarmStewardWebHandlerScenario(t)
	})

	t.Run("delivery_failed_and_retry_delivery_guards", func(t *testing.T) {
		t.Parallel()

		runDeliveryFailedWebHandlerScenario(t)
	})

	t.Run("sse_cross_slice_events", func(t *testing.T) {
		t.Parallel()

		runSSECrossSliceScenario(t)
	})
}

func runWarmStewardWebHandlerScenario(t *testing.T) {
	t.Helper()

	dir := t.TempDir()

	repoDir := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoDir, 0o750); err != nil {
		t.Fatal(err)
	}

	fakeBin, turnsLog := writeFakeResidentClaudeFixture(t, dir)

	a, err := app.New(config.Config{
		DataDir:   filepath.Join(dir, "data"),
		RenderOff: true,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	// Register a project over WebHandler for village DELETE verification.
	projBody, _ := json.Marshal(api.RegisterProjectRequest{Slug: intProjectSlug, Name: "Demo", Path: repoDir})
	if rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/projects", intJSONContentType, string(projBody)); rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("register project = %d body=%s", rec.Code, rec.Body.String())
	}

	// Non-loopback peer is rejected by LocalLaunchGuard before reaching Steward upsert.
	upsertBody, _ := json.Marshal(map[string]any{
		"label":       "Fake Resident Claude",
		"kind":        api.ProviderKindCLI,
		"cli_dialect": activity.AgentClaude,
		"binary":      fakeBin,
		"model":       "fake-haiku",
		"enabled":     true,
	})
	if rec := doWebReqWithRemote(t, a, http.MethodPut, "/v1/steward/providers/"+intFakeProviderID, "192.0.2.50:54321", intJSONContentType, string(upsertBody)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback PUT provider = %d, want 403", rec.Code)
	}

	rec := doLoopbackWebReq(t, a, http.MethodPut, "/v1/steward/providers/"+intFakeProviderID, intJSONContentType, string(upsertBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT custom provider = %d body=%s", rec.Code, rec.Body.String())
	}

	pid1 := assertWarmStewardTurnsAndTest(t, a, turnsLog)
	assertWarmStewardCloseAndDeleteGuards(t, a, pid1)
}

func assertWarmStewardTurnsAndTest(t *testing.T, a *app.App, turnsLog string) int {
	t.Helper()

	turn1Body, _ := json.Marshal(api.StewardChatRequest{
		SessionID:    intWarmSessionID,
		ProviderID:   intFakeProviderID,
		SystemPrompt: "SYS_MARKER_ONCE",
		Messages:     []api.StewardMessage{{Role: intRoleUser, Content: "Remember ALPHA"}},
	})

	pid1, text1, mode1 := runWarmChatTurn(t, a, string(turn1Body))
	if mode1 != "warm" || !strings.Contains(text1, "recalled=ALPHA") || !strings.Contains(text1, "hook=1") {
		t.Fatalf("turn 1 unexpected: pid=%d mode=%q text=%q", pid1, mode1, text1)
	}

	turn2Body, _ := json.Marshal(api.StewardChatRequest{
		SessionID:     intWarmSessionID,
		ProviderID:    intFakeProviderID,
		SystemPrompt:  "SYS_MARKER_ONCE",
		Messages:      []api.StewardMessage{{Role: intRoleUser, Content: "Remember ALPHA"}, {Role: "assistant", Content: text1}, {Role: intRoleUser, Content: "Recall word"}},
		DeltaMessages: []api.StewardMessage{{Role: intRoleUser, Content: "Recall word"}},
	})

	pid2, text2, mode2 := runWarmChatTurn(t, a, string(turn2Body))
	if pid2 != pid1 || mode2 != "warm" || !strings.Contains(text2, "recalled=ALPHA") {
		t.Fatalf("turn 2 did not reuse warm PID or recall state: pid1=%d pid2=%d mode=%q text=%q", pid1, pid2, mode2, text2)
	}

	assertDeltaSkippedSystemPrompt(t, turnsLog)

	// POST /v1/steward/test (both live ping and binary check) must not disturb the warm PID.
	for _, ping := range []bool{false, true} {
		testBody, _ := json.Marshal(api.StewardTestRequest{ProviderID: intFakeProviderID, Ping: ping})
		rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/steward/test", intJSONContentType, string(testBody))

		var resp api.StewardTestResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &resp) != nil || !resp.OK {
			t.Fatalf("POST /v1/steward/test (ping=%v) = %d body=%s", ping, rec.Code, rec.Body.String())
		}
	}

	if err := syscall.Kill(pid1, 0); err != nil {
		t.Fatalf("warm child PID %d died after /v1/steward/test: %v", pid1, err)
	}

	turn3Body, _ := json.Marshal(api.StewardChatRequest{
		SessionID:     intWarmSessionID,
		ProviderID:    intFakeProviderID,
		SystemPrompt:  "SYS_MARKER_ONCE",
		Messages:      []api.StewardMessage{{Role: intRoleUser, Content: "Still warm?"}},
		DeltaMessages: []api.StewardMessage{{Role: intRoleUser, Content: "Still warm?"}},
	})

	pid3, _, _ := runWarmChatTurn(t, a, string(turn3Body))
	if pid3 != pid1 {
		t.Fatalf("PID changed after /v1/steward/test: want %d, got %d", pid1, pid3)
	}

	return pid1
}

func assertWarmStewardCloseAndDeleteGuards(t *testing.T, a *app.App, pid int) {
	t.Helper()

	closePath := "/v1/steward/sessions/" + intWarmSessionID + "/close"

	// text/plain must be rejected by LoopbackGuard with 415 and leave the warm child alive.
	if rec := doLoopbackWebReq(t, a, http.MethodPost, closePath, "text/plain", `{}`); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("POST close with text/plain = %d, want 415", rec.Code)
	}

	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("warm child PID %d died after rejected 415 close: %v", pid, err)
	}

	// application/json closes the warm session and terminates the child PID cleanly.
	rec := doLoopbackWebReq(t, a, http.MethodPost, closePath, intJSONContentType, `{}`)

	var closeResp api.StewardSessionCloseResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &closeResp) != nil || !closeResp.Closed {
		t.Fatalf("POST close with JSON = %d body=%s", rec.Code, rec.Body.String())
	}

	waitForPIDGone(t, pid)

	// DELETE routes require application/json under LoopbackGuard and succeed with it (never 415).
	provPath := "/v1/steward/providers/" + intFakeProviderID
	if rec := doLoopbackWebReq(t, a, http.MethodDelete, provPath, "", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("DELETE provider without Content-Type = %d, want 415", rec.Code)
	}

	if rec := doLoopbackWebReq(t, a, http.MethodDelete, provPath, intJSONContentType, ""); rec.Code != http.StatusOK {
		t.Fatalf("DELETE provider with JSON Content-Type = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	villagePath := "/v1/projects/" + intProjectSlug + "/village"
	if rec := doLoopbackWebReq(t, a, http.MethodDelete, villagePath, "", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("DELETE village without Content-Type = %d, want 415", rec.Code)
	}

	if rec := doLoopbackWebReq(t, a, http.MethodDelete, villagePath, intJSONContentType, ""); rec.Code != http.StatusOK {
		t.Fatalf("DELETE village with JSON Content-Type = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
}

func runDeliveryFailedWebHandlerScenario(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	fx := writeControlledFakeRexFixture(t, dir)

	a, err := app.New(config.Config{
		DataDir:   filepath.Join(dir, "data"),
		RenderOff: true,
		RexBin:    fx.bin,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	srv := httptest.NewServer(a.WebHandler())
	t.Cleanup(srv.Close)

	sseCh := subscribeWebSSE(t, srv)
	qid := createAndFailRexDeliveryOverWeb(t, srv, sseCh)

	assertInboxDeliveryFailedBuckets(t, a, qid)
	assertRetryDeliveryGuards(t, a, dir, fx, qid)
	assertRetryDeliveryInFlightAndRecovery(t, a, fx, qid, sseCh)
}

func createAndFailRexDeliveryOverWeb(t *testing.T, srv *httptest.Server, sseCh <-chan rawSSEEvent) string {
	t.Helper()

	projBody, _ := json.Marshal(api.RegisterProjectRequest{Slug: testProject, Path: "/repos/int-shop"})

	resp := doHTTPJSON(t, srv.Client(), http.MethodPost, srv.URL+"/v1/projects", string(projBody))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("register project = %d", resp.StatusCode)
	}

	askReq := api.AskRequest{
		Project:  testProject,
		Question: json.RawMessage(`{"kind":"decision","title":"Ship integration?","agent":{"orchestrator":"rex","rex":{"block":"block:b-int-99"}},"options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`),
	}
	askBody, _ := json.Marshal(askReq)
	askResp := doHTTPJSON(t, srv.Client(), http.MethodPost, srv.URL+"/v1/questions", string(askBody))

	if askResp.StatusCode != http.StatusCreated && askResp.StatusCode != http.StatusOK {
		t.Fatalf("ask status = %d", askResp.StatusCode)
	}

	var asked api.AskResponse
	if err := json.Unmarshal(askResp.Body, &asked); err != nil {
		t.Fatalf("decode ask: %v", err)
	}

	ansBody := `{"question_rev":1,"fields":{"choice":{"kind":"choice","value":"A","confidence":1,"confirmed":true}},"words":"TOP_SECRET_OWNER_ANSWER_PHRASE_XYZ"}`

	ansResp := doHTTPJSON(t, srv.Client(), http.MethodPost, srv.URL+"/v1/questions/"+asked.QuestionID+"/answer", ansBody)
	if ansResp.StatusCode != http.StatusOK {
		t.Fatalf("confirm answer = %d body=%s", ansResp.StatusCode, string(ansResp.Body))
	}

	ev := waitForRawSSE(t, sseCh, agentruntime.EventDeliveryFailed, "question/"+asked.QuestionID)

	var msg api.EventStreamMessage
	if err := json.Unmarshal([]byte(ev.Data), &msg); err != nil {
		t.Fatalf("decode DeliveryFailed SSE: %v", err)
	}

	if msg.Reason == "" || strings.Contains(msg.Reason, "sk-secret1234567890") {
		t.Fatalf("DeliveryFailed SSE reason = %q, want non-empty redacted reason", msg.Reason)
	}

	return asked.QuestionID
}

func assertInboxDeliveryFailedBuckets(t *testing.T, a *app.App, qid string) {
	t.Helper()

	answeredRec := doLoopbackWebReq(t, a, http.MethodGet, "/v1/inbox?status=answered", "", "")
	if answeredRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/inbox?status=answered = %d body=%s", answeredRec.Code, answeredRec.Body.String())
	}

	var answered []api.InboxRow
	if err := json.Unmarshal(answeredRec.Body.Bytes(), &answered); err != nil {
		t.Fatalf("decode answered inbox: %v", err)
	}

	if len(answered) != 1 || answered[0].QuestionID != qid || answered[0].DeliveryError == "" || !answered[0].CanRetryDelivery {
		t.Fatalf("answered inbox = %+v, want question %s with delivery_error and can_retry_delivery=true", answered, qid)
	}

	if strings.Contains(answered[0].DeliveryError, "sk-secret1234567890") {
		t.Fatalf("answered inbox leaked raw secret token: %q", answered[0].DeliveryError)
	}

	// Open Inbox (status=pending) must not include the failed confirmed question.
	openRec := doLoopbackWebReq(t, a, http.MethodGet, "/v1/inbox?status=pending", "", "")
	if openRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/inbox?status=pending = %d body=%s", openRec.Code, openRec.Body.String())
	}

	var openRows []api.InboxRow
	if err := json.Unmarshal(openRec.Body.Bytes(), &openRows); err != nil {
		t.Fatalf("decode pending inbox: %v", err)
	}

	if len(openRows) != 0 {
		t.Fatalf("pending inbox rows = %+v, want 0 (DeliveryFailed must stay out of Open)", openRows)
	}
}

func assertRetryDeliveryGuards(t *testing.T, a *app.App, dir string, fx controlledRexFixture, qid string) {
	t.Helper()

	retryPath := "/v1/questions/" + qid + "/retry-delivery"

	// LocalLaunchGuard rejects non-loopback peer IP and --http-allow-any with 403.
	if rec := doWebReqWithRemote(t, a, http.MethodPost, retryPath, "192.0.2.50:54321", intJSONContentType, `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback retry-delivery = %d, want 403", rec.Code)
	}

	aAllowAny, err := app.New(config.Config{
		DataDir:      filepath.Join(dir, "data-allow-any"),
		RenderOff:    true,
		HTTPAllowAny: true,
		RexBin:       fx.bin,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New allow-any: %v", err)
	}

	t.Cleanup(func() { _ = aAllowAny.Close() })

	if rec := doLoopbackWebReq(t, aAllowAny, http.MethodPost, retryPath, intJSONContentType, `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("HTTPAllowAny retry-delivery = %d, want 403", rec.Code)
	}

	// LoopbackGuard rejects missing Content-Type with 415.
	if rec := doLoopbackWebReq(t, a, http.MethodPost, retryPath, "", `{}`); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("retry-delivery without Content-Type = %d, want 415", rec.Code)
	}
}

func assertRetryDeliveryInFlightAndRecovery(
	t *testing.T,
	a *app.App,
	fx controlledRexFixture,
	qid string,
	sseCh <-chan rawSSEEvent,
) {
	t.Helper()

	retryPath := "/v1/questions/" + qid + "/retry-delivery"

	// Switch fake rex from fail mode to hold mode so we can deterministically prove 202 + 409 in-flight.
	_ = os.Remove(fx.failFlag)
	if err := os.WriteFile(fx.holdFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	firstRec := doLoopbackWebReq(t, a, http.MethodPost, retryPath, intJSONContentType, `{}`)

	var retryResp api.RetryDeliveryResponse
	if firstRec.Code != http.StatusAccepted || json.Unmarshal(firstRec.Body.Bytes(), &retryResp) != nil || !retryResp.Queued || retryResp.QuestionID != qid {
		t.Fatalf("first retry-delivery = %d body=%s, want 202 queued=true", firstRec.Code, firstRec.Body.String())
	}

	waitForFile(t, fx.startedFlag)

	secondRec := doLoopbackWebReq(t, a, http.MethodPost, retryPath, intJSONContentType, `{}`)
	if secondRec.Code != http.StatusConflict {
		t.Fatalf("concurrent in-flight retry-delivery = %d body=%s, want 409", secondRec.Code, secondRec.Body.String())
	}

	_ = os.Remove(fx.holdFlag)

	_ = waitForRawSSE(t, sseCh, agentruntime.EventDelivered, "question/"+qid)

	assertQuestionDeliveredAndNoAnswerLeak(t, a, fx.argsLog, qid)
}

func assertQuestionDeliveredAndNoAnswerLeak(t *testing.T, a *app.App, argsLog, qid string) {
	t.Helper()

	qRec := doLoopbackWebReq(t, a, http.MethodGet, "/v1/questions/"+qid, "", "")

	var qView api.Question
	if qRec.Code != http.StatusOK || json.Unmarshal(qRec.Body.Bytes(), &qView) != nil {
		t.Fatalf("GET question after AnswerDelivered = %d body=%s", qRec.Code, qRec.Body.String())
	}

	if qView.Status != inboxdomain.StatusDelivered || qView.DeliveryError != "" || qView.CanRetryDelivery {
		t.Fatalf("question after retry delivery = %+v, want delivered with cleared delivery_error", qView)
	}

	rawArgs, err := os.ReadFile(argsLog) //nolint:gosec // test temp log
	if err != nil {
		t.Fatalf("read rex args log: %v", err)
	}

	argsText := string(rawArgs)
	if strings.Contains(argsText, "TOP_SECRET_OWNER_ANSWER_PHRASE_XYZ") {
		t.Fatalf("owner answer words leaked into rex wake command: %s", argsText)
	}

	if !strings.Contains(argsText, "--session block:b-int-99 --block block:b-int-99") || !strings.Contains(argsText, "agentink-cli answer "+qid+" --json") {
		t.Fatalf("rex wake command missing expected block target or agentink-cli answer command: %s", argsText)
	}
}

func runSSECrossSliceScenario(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	fx := writeControlledFakeRexFixture(t, dir)

	a, err := app.New(config.Config{
		DataDir:   filepath.Join(dir, "data"),
		RenderOff: true,
		RexBin:    fx.bin,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	webSrv := httptest.NewServer(a.WebHandler())
	t.Cleanup(webSrv.Close)

	unixSrv := httptest.NewServer(a.Handler())
	t.Cleanup(unixSrv.Close)

	sseCh := subscribeWebSSE(t, webSrv)

	// 1. Trigger DeliveryFailed over WebHandler and verify exact SSE event name + redacted reason.
	_ = createAndFailRexDeliveryOverWeb(t, webSrv, sseCh)

	// 2. Trigger MissionRuntimeUpdated via mission activity and verify exact SSE event name over WebHandler.
	mid := registerMissionForHooksTest(t, unixSrv, "int-sse-sess-1")
	postSubagentActivity(t, unixSrv, mid, api.ActivitySubagentStart)

	rtEv := waitForRawSSE(t, sseCh, "MissionRuntimeUpdated", "mission/"+mid)
	if rtEv.Event != "MissionRuntimeUpdated" {
		t.Fatalf("SSE event name = %q, want MissionRuntimeUpdated", rtEv.Event)
	}

	// 3. Cross-check that frontend SSE registries subscribe to both exact event names.
	for _, rel := range []string{
		filepath.Join("..", "..", "desktop", "ui", "assets", "core", "sse-worker.js"),
		filepath.Join("..", "..", "desktop", "ui", "assets", "core", "realtime.js"),
	} {
		raw, err := os.ReadFile(rel) //nolint:gosec // static repo asset verification
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		src := string(raw)
		for _, want := range []string{"'DeliveryFailed'", "'MissionRuntimeUpdated'"} {
			if !strings.Contains(src, want) {
				t.Fatalf("%s missing SSE subscription %s", rel, want)
			}
		}
	}
}

func writeFakeResidentClaudeFixture(t *testing.T, dir string) (binPath, turnsLog string) {
	t.Helper()

	turnsLog = filepath.Join(dir, "steward-turns.log")
	binPath = filepath.Join(dir, "fake-claude")

	script := "#!/bin/sh\n" +
		"set -u\n" +
		"IS_RESIDENT=0\n" +
		"for arg in \"$@\"; do\n" +
		"  if [ \"$arg\" = \"--input-format\" ]; then\n" +
		"    IS_RESIDENT=1\n" +
		"    break\n" +
		"  fi\n" +
		"done\n" +
		"if [ \"$IS_RESIDENT\" -eq 0 ]; then\n" +
		"  printf '{\"type\":\"stream_event\",\"event\":{\"delta\":{\"type\":\"text_delta\",\"text\":\"oneshot-pid=%s\"}}}\\n{\"type\":\"result\",\"is_error\":false,\"result\":\"ok\"}\\n' \"$$\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"MEM=\"\"\n" +
		"while IFS= read -r line; do\n" +
		"  printf '%s\\n' \"$line\" >> \"" + turnsLog + "\"\n" +
		"  if [ -z \"$MEM\" ]; then\n" +
		"    case \"$line\" in\n" +
		"      *ALPHA*) MEM=\"ALPHA\" ;;\n" +
		"      *) MEM=\"NONE\" ;;\n" +
		"    esac\n" +
		"  fi\n" +
		"  printf '{\"type\":\"stream_event\",\"event\":{\"delta\":{\"type\":\"text_delta\",\"text\":\"pid=%s recalled=%s hook=%s\"}}}\\n{\"type\":\"result\",\"is_error\":false,\"result\":\"ok\"}\\n' \"$$\" \"$MEM\" \"${AGENTINK_HOOK_DISABLE:-0}\"\n" +
		"done\n"

	if err := os.WriteFile(binPath, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake resident claude: %v", err)
	}

	return binPath, turnsLog
}

type controlledRexFixture struct {
	bin         string
	failFlag    string
	holdFlag    string
	startedFlag string
	argsLog     string
}

func writeControlledFakeRexFixture(t *testing.T, dir string) controlledRexFixture {
	t.Helper()

	fx := controlledRexFixture{
		bin:         filepath.Join(dir, "fake-rex-int"),
		failFlag:    filepath.Join(dir, "fail-rex"),
		holdFlag:    filepath.Join(dir, "hold-rex"),
		startedFlag: filepath.Join(dir, "started-rex"),
		argsLog:     filepath.Join(dir, "rex-args.log"),
	}

	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + fx.argsLog + "\"\n" +
		"if [ -f \"" + fx.failFlag + "\" ]; then\n" +
		"  echo 'Authorization: Bearer sk-secret1234567890abcdef1234567890 block target missing' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"if [ -f \"" + fx.holdFlag + "\" ]; then\n" +
		"  : > \"" + fx.startedFlag + "\"\n" +
		"  while [ -f \"" + fx.holdFlag + "\" ]; do sleep 0.02; done\n" +
		"fi\n" +
		"exit 0\n"

	if err := os.WriteFile(fx.bin, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake rex: %v", err)
	}

	if err := os.WriteFile(fx.failFlag, []byte("1"), 0o600); err != nil {
		t.Fatalf("write fail flag: %v", err)
	}

	return fx
}

func doLoopbackWebReq(t *testing.T, a *app.App, method, path, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doWebReqWithRemote(t, a, method, path, testLoopbackRemote, contentType, body)
}

func doWebReqWithRemote(t *testing.T, a *app.App, method, path, remoteAddr, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}

	req := httptest.NewRequestWithContext(t.Context(), method, "http://"+testLoopbackHost+path, reader)
	req.Host = testLoopbackHost
	req.RemoteAddr = remoteAddr

	if contentType != "" {
		req.Header.Set(intContentTypeHeader, contentType)
	}

	rec := httptest.NewRecorder()
	a.WebHandler().ServeHTTP(rec, req)

	return rec
}

func runWarmChatTurn(t *testing.T, a *app.App, body string) (pid int, text, sessionMode string) {
	t.Helper()

	rec := doLoopbackWebReq(t, a, http.MethodPost, "/v1/steward/chat", intJSONContentType, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/steward/chat = %d body=%s", rec.Code, rec.Body.String())
	}

	var textBuf strings.Builder

	for line := range strings.SplitSeq(rec.Body.String(), "\n") {
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}

		var ch api.StewardStreamChunk
		if err := json.Unmarshal([]byte(payload), &ch); err != nil {
			continue
		}

		if ch.Type == "text_delta" {
			textBuf.WriteString(ch.Text)
		}

		if ch.Type == "done" {
			sessionMode = ch.SessionMode
		}
	}

	text = strings.TrimSpace(textBuf.String())

	for tok := range strings.FieldsSeq(text) {
		if rawPID, ok := strings.CutPrefix(tok, "pid="); ok {
			parsed, err := strconv.Atoi(rawPID)
			if err != nil || parsed <= 0 {
				t.Fatalf("invalid pid token %q in %q", tok, text)
			}

			return parsed, text, sessionMode
		}
	}

	t.Fatalf("no pid= token found in warm chat reply: %q (raw SSE: %s)", text, rec.Body.String())

	return 0, "", ""
}

func assertDeltaSkippedSystemPrompt(t *testing.T, turnsLog string) {
	t.Helper()

	raw, err := os.ReadFile(turnsLog) //nolint:gosec // test temp log
	if err != nil {
		t.Fatalf("read steward turns log: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected >= 2 logged turns, got %d: %s", len(lines), string(raw))
	}

	if !strings.Contains(lines[0], "SYS_MARKER_ONCE") {
		t.Fatalf("turn 1 stdin missing system prompt marker: %s", lines[0])
	}

	if strings.Contains(lines[1], "SYS_MARKER_ONCE") {
		t.Fatalf("turn 2 delta stdin unexpectedly repeated system prompt: %s", lines[1])
	}
}

func waitForPIDGone(t *testing.T, pid int) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}

		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("child PID %d still alive after session close", pid)
}

func waitForFile(t *testing.T, path string) {
	t.Helper()

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for marker file %s", path)
}

type httpJSONResult struct {
	StatusCode int
	Body       []byte
}

func doHTTPJSON(t *testing.T, c *http.Client, method, url, body string) httpJSONResult {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set(intContentTypeHeader, intJSONContentType)

	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return httpJSONResult{StatusCode: resp.StatusCode, Body: raw}
}

func subscribeWebSSE(t *testing.T, srv *httptest.Server) <-chan rawSSEEvent {
	t.Helper()

	sseCtx, cancel := context.WithTimeout(t.Context(), time.Minute)

	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/v1/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cancel()

		_ = resp.Body.Close()
	})

	ch := make(chan rawSSEEvent, 32)
	connected := make(chan struct{})

	go func() {
		sc := bufio.NewScanner(resp.Body)

		var (
			curEvent string
			marked   bool
		)

		for sc.Scan() {
			line := sc.Text()
			if !marked && strings.HasPrefix(line, ": connected") {
				marked = true

				close(connected)

				continue
			}

			if ev, ok := strings.CutPrefix(line, "event: "); ok {
				curEvent = ev

				continue
			}

			if data, ok := strings.CutPrefix(line, "data: "); ok {
				ch <- rawSSEEvent{Event: curEvent, Data: data}

				curEvent = ""
			}
		}

		if !marked {
			close(connected)
		}
	}()

	select {
	case <-connected:
	case <-time.After(time.Minute):
		t.Fatal("timed out waiting for SSE : connected handshake")
	}

	return ch
}

func waitForRawSSE(t *testing.T, ch <-chan rawSSEEvent, wantEvent, wantSubject string) rawSSEEvent {
	t.Helper()

	deadline := time.After(time.Minute)

	for {
		select {
		case ev := <-ch:
			if ev.Event != wantEvent {
				continue
			}

			var msg api.EventStreamMessage
			if json.Unmarshal([]byte(ev.Data), &msg) == nil && msg.Type == wantEvent && (wantSubject == "" || msg.Subject == wantSubject) {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE event %q subject %q", wantEvent, wantSubject)
		}
	}
}
