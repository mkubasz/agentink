package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject  = "shop"
	testRepoPath = "/repos/shop"
)

func start(t *testing.T, dataDir string) (*client.Client, *app.App) {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dataDir}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	srv := httptest.NewServer(a.Handler())

	t.Cleanup(func() { srv.Close(); _ = a.Close() })

	return client.NewHTTP(srv.URL, srv.Client()), a
}

func TestApp_RegisterAskInboxAndRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	c, a := start(t, dir)
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testRepoPath}); err != nil {
		t.Fatalf("register: %v", err)
	}

	q := json.RawMessage(`{"kind":"decision","title":"Which printer?","options":[{"key":"A","label":"thermal"},{"key":"B","label":"laser"}]}`)

	res, err := c.Ask(ctx, api.AskRequest{Cwd: "/repos/shop/x", Question: q})
	if err != nil || res.Project != testProject {
		t.Fatalf("ask: %+v, %v", res, err)
	}

	rows, err := c.Inbox(ctx, "")
	if err != nil || len(rows) != 1 || rows[0].QuestionID != res.QuestionID {
		t.Fatalf("inbox: %+v, %v", rows, err)
	}

	st, err := c.Status(ctx)
	if err != nil || st.Projects != 1 || st.OpenQuestions != 1 || st.Version != "test" {
		t.Fatalf("status: %+v, %v", st, err)
	}

	// A restart rebuilds both projections from the logs.
	_ = a.Close()

	assertRebuilt(t, dir)
}

func assertRebuilt(t *testing.T, dir string) {
	t.Helper()

	c, _ := start(t, dir)
	ctx := context.Background()

	rows, err := c.Inbox(ctx, testProject)
	if err != nil || len(rows) != 1 || rows[0].Title != "Which printer?" {
		t.Fatalf("inbox after restart: %+v, %v", rows, err)
	}

	projects, err := c.Projects(ctx)
	if err != nil || len(projects) != 1 || projects[0].Slug != testProject {
		t.Fatalf("projects after restart: %+v, %v", projects, err)
	}
}

func TestApp_ErrorsCarryStatusCodes(t *testing.T) {
	t.Parallel()

	c, _ := start(t, t.TempDir())
	ctx := context.Background()

	cases := map[string]struct {
		call func() error
		want int
	}{
		"invalid question": {func() error {
			_, err := c.Ask(ctx, api.AskRequest{Project: testProject, Question: json.RawMessage(`{"kind":"decision"}`)})

			return err
		}, 400},
		"no project": {func() error {
			_, err := c.Ask(ctx, api.AskRequest{Cwd: "/nowhere", Question: json.RawMessage(`{"kind":"brief","title":"x"}`)})

			return err
		}, 404},
		"bad slug": {func() error {
			_, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: "Bad Slug", Path: "/x"})

			return err
		}, 400},
	}

	for name, tc := range cases {
		err := tc.call()

		var apiErr *client.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != tc.want {
			t.Errorf("%s: err = %v, want status %d", name, err, tc.want)
		}
	}

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: "/a"}); err != nil {
		t.Fatal(err)
	}

	_, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: "/b"})

	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 409 {
		t.Fatalf("conflict: %v", err)
	}
}

func TestApp_WebHandlerHidesDevicesAndHonorsRenderOff(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	// Unix socket Handler exposes /v1/devices.
	unixRec := httptest.NewRecorder()
	a.Handler().ServeHTTP(unixRec, httptest.NewRequestWithContext(context.Background(), "GET", "http://unix/v1/devices", nil))

	if unixRec.Code != 200 {
		t.Fatalf("unix /v1/devices = %d, want 200", unixRec.Code)
	}

	// Hardened TCP WebHandler hides /v1/devices (404) and serves /v1/status with render=off.
	webDevRec := httptest.NewRecorder()
	devReq := httptest.NewRequestWithContext(context.Background(), "GET", "http://127.0.0.1:8090/v1/devices", nil)
	devReq.Host = "127.0.0.1:8090"
	a.WebHandler().ServeHTTP(webDevRec, devReq)

	if webDevRec.Code != 404 {
		t.Fatalf("web /v1/devices = %d, want 404", webDevRec.Code)
	}

	statusRec := httptest.NewRecorder()
	stReq := httptest.NewRequestWithContext(context.Background(), "GET", "http://127.0.0.1:8090/v1/status", nil)
	stReq.Host = "127.0.0.1:8090"
	a.WebHandler().ServeHTTP(statusRec, stReq)

	var st api.Status
	if err := json.Unmarshal(statusRec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}

	if st.Render != config.RenderOff {
		t.Fatalf("status.Render = %q, want %q", st.Render, config.RenderOff)
	}
}

const (
	testLoopbackHost   = "127.0.0.1:8090"
	testLoopbackRemote = "127.0.0.1:54321"
)

func TestSessionResumeRexBlock_MatchesHandleRexBlock(t *testing.T) {
	t.Parallel()

	c, a := start(t, t.TempDir())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testRepoPath}); err != nil {
		t.Fatalf("register: %v", err)
	}

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	mid := eventlog.NewID(at)
	queuedRaw, _ := json.Marshal(mission.QueuedData{
		MissionID: mid, Project: testProject, Profile: activity.AgentClaude, RuntimeKind: rex.RuntimeKindRex,
	})
	runningRaw, _ := json.Marshal(mission.RunningData{
		MissionID: mid, RuntimeKind: rex.RuntimeKindRex, Handle: map[string]string{"rex_session": "session:s1", "rex_block": "block:b-rex-42"},
	})

	if err := a.Bus().Publish(ctx, eventlog.Envelope{
		ID: eventlog.NewID(at), Type: mission.EventMissionQueued, At: at, Project: testProject, Subject: "mission/" + mid, Rev: 1, Data: queuedRaw,
	}); err != nil {
		t.Fatal(err)
	}

	if err := a.Bus().Publish(ctx, eventlog.Envelope{
		ID: eventlog.NewID(at.Add(time.Second)), Type: mission.EventMissionRunning, At: at.Add(time.Second), Project: testProject, Subject: "mission/" + mid, Rev: 1, Data: runningRaw,
	}); err != nil {
		t.Fatal(err)
	}

	// Ask a question linked ONLY by rex block (no mission_id or spec_id).
	q := json.RawMessage(`{"kind":"decision","title":"Ship via rex?","agent":{"orchestrator":"rex","rex":{"block":"block:b-rex-42"}},"options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)

	askRes, err := c.Ask(ctx, api.AskRequest{Project: testProject, Question: q})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "http://unix/v1/missions/"+mid+"/resume", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("resume status = %d body=%s", rec.Code, rec.Body.String())
	}

	var resume api.MissionResume
	if err := json.Unmarshal(rec.Body.Bytes(), &resume); err != nil {
		t.Fatalf("decode resume: %v", err)
	}

	if len(resume.PendingQuestions) != 1 || resume.PendingQuestions[0].QuestionID != askRes.QuestionID || resume.PendingQuestions[0].MatchReason != "rex_block" {
		t.Fatalf("resume pending_questions = %+v, want 1 question matched by rex_block", resume.PendingQuestions)
	}
}

func TestRetryDelivery_HTTPMatrixAndGuards(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix-only fake rex binary test")
	}

	dir := t.TempDir()
	failFlag, argsLog, fakeRex := writeFakeRexFixture(t, dir)

	a, err := app.New(config.Config{DataDir: filepath.Join(dir, "data"), RenderOff: true, RexBin: fakeRex}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = a.Close() }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testRepoPath}); err != nil {
		t.Fatal(err)
	}

	assertRetryValidationStatuses(t, a)

	sseCh, cancelSSE := subscribeAllSSE(t, srv)
	defer cancelSSE()

	time.Sleep(40 * time.Millisecond)

	qJSON := json.RawMessage(`{"kind":"decision","title":"Retry wake?","agent":{"orchestrator":"rex","rex":{"block":"block:b-retry-1"}},"options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)

	askRes, err := c.Ask(ctx, api.AskRequest{Project: testProject, Question: qJSON})
	if err != nil {
		t.Fatal(err)
	}

	if code := postRetryUnix(a, askRes.QuestionID); code != http.StatusConflict {
		t.Fatalf("pending question retry = %d, want 409", code)
	}

	confirmRetryTestQuestion(t, a, askRes.QuestionID)

	failedSSE := waitForDeliverySSE(t, sseCh, agentruntime.EventDeliveryFailed, "question/"+askRes.QuestionID)
	if failedSSE.Reason == "" || strings.Contains(failedSSE.Reason, "sk-1234567890") {
		t.Fatalf("DeliveryFailed SSE reason = %q, want non-empty redacted reason", failedSSE.Reason)
	}

	assertRetryableInInboxAndQuestion(t, a, askRes.QuestionID)
	assertRetryWebGuardsAndSuccess(t, a, dir, failFlag, argsLog, askRes.QuestionID, sseCh)
}

func writeFakeRexFixture(t *testing.T, dir string) (failFlag, argsLog, fakeRex string) {
	t.Helper()

	failFlag = filepath.Join(dir, "fail-rex")
	argsLog = filepath.Join(dir, "rex-args.log")
	fakeRex = filepath.Join(dir, "fake-rex")

	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + argsLog + "\n" +
		"if [ -f " + failFlag + " ]; then\n" +
		"  echo 'Authorization: Bearer sk-1234567890abcdefghijklmnop block target missing' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeRex, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatal(err)
	}

	if err := os.WriteFile(failFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	return failFlag, argsLog, fakeRex
}

func postRetryUnix(a *app.App, id string) int {
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://unix/v1/questions/"+id+"/retry-delivery", strings.NewReader(`{}`)))

	return rec.Code
}

func assertRetryValidationStatuses(t *testing.T, a *app.App) {
	t.Helper()

	if code := postRetryUnix(a, "not-a-ulid"); code != http.StatusBadRequest {
		t.Fatalf("bad ULID status = %d, want 400", code)
	}

	if code := postRetryUnix(a, "01JBQ4P9V7G3ZK8XW2M5N6C7D9"); code != http.StatusNotFound {
		t.Fatalf("unknown ULID status = %d, want 404", code)
	}
}

func subscribeAllSSE(t *testing.T, srv *httptest.Server) (<-chan api.EventStreamMessage, context.CancelFunc) {
	t.Helper()

	sseCtx, cancel := context.WithTimeout(context.Background(), time.Minute)

	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/v1/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = sseResp.Body.Close() })

	ch := make(chan api.EventStreamMessage, 16)

	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var m api.EventStreamMessage
				if json.Unmarshal([]byte(line), &m) == nil {
					ch <- m
				}
			}
		}
	}()

	return ch, cancel
}

func confirmRetryTestQuestion(t *testing.T, a *app.App, qid string) {
	t.Helper()

	ansBody := `{"question_rev":1,"fields":{"choice":{"kind":"choice","value":"A","confidence":1,"confirmed":true}},"words":"SECRET_OWNER_WORDS_NEVER_IN_PROMPT"}`
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://unix/v1/questions/"+qid+"/answer", strings.NewReader(ansBody)))

	if rec.Code != http.StatusOK {
		t.Fatalf("answer status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func waitForDeliverySSE(t *testing.T, ch <-chan api.EventStreamMessage, typ, subject string) api.EventStreamMessage {
	t.Helper()

	deadline := time.After(time.Minute)

	for {
		select {
		case m := <-ch:
			if m.Type == typ && m.Subject == subject {
				return m
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE %s %s", typ, subject)
		}
	}
}

func assertRetryableInInboxAndQuestion(t *testing.T, a *app.App, qid string) {
	t.Helper()

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://unix/v1/inbox?status=answered", nil))

	var rows []api.InboxRow
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].DeliveryError == "" || !rows[0].CanRetryDelivery {
		t.Fatalf("answered inbox rows = (%+v, %v), want delivery_error + can_retry_delivery=true", rows, err)
	}

	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://unix/v1/questions/"+qid, nil))

	var qView api.Question
	if err := json.Unmarshal(rec.Body.Bytes(), &qView); err != nil || qView.DeliveryError == "" || !qView.CanRetryDelivery {
		t.Fatalf("question view = (%+v, %v), want delivery_error + can_retry_delivery=true", qView, err)
	}
}

func postRetryWeb(a *app.App, qid string, withJSON bool) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+testLoopbackHost+"/v1/questions/"+qid+"/retry-delivery", strings.NewReader(`{}`))
	req.Host = testLoopbackHost
	req.RemoteAddr = testLoopbackRemote

	if withJSON {
		req.Header.Set("Content-Type", "application/json")
	}

	rec := httptest.NewRecorder()
	a.WebHandler().ServeHTTP(rec, req)

	return rec
}

func assertRetryWebGuardsAndSuccess(t *testing.T, a *app.App, dir, failFlag, argsLog, qid string, sseCh <-chan api.EventStreamMessage) {
	t.Helper()

	if rec := postRetryWeb(a, qid, false); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("WebHandler missing Content-Type = %d, want 415", rec.Code)
	}

	_ = os.Remove(failFlag)

	if rec := postRetryWeb(a, qid, true); rec.Code != http.StatusAccepted {
		t.Fatalf("WebHandler retry-delivery = %d body=%s, want 202", rec.Code, rec.Body.String())
	}

	_ = waitForDeliverySSE(t, sseCh, agentruntime.EventDelivered, "question/"+qid)

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://unix/v1/questions/"+qid, nil))

	var qView api.Question

	_ = json.Unmarshal(rec.Body.Bytes(), &qView)
	if qView.Status != "delivered" || qView.DeliveryError != "" || qView.CanRetryDelivery {
		t.Fatalf("after retry AnswerDelivered, question = %+v", qView)
	}

	rawArgs, _ := os.ReadFile(argsLog) //nolint:gosec // test temp log
	if strings.Contains(string(rawArgs), "SECRET_OWNER_WORDS_NEVER_IN_PROMPT") {
		t.Fatalf("SECURITY VIOLATION: owner words leaked into retry rex prompt: %s", string(rawArgs))
	}

	if !strings.Contains(string(rawArgs), "--session block:b-retry-1 --block block:b-retry-1") {
		t.Fatalf("retry rex call missing --session + --block: %s", string(rawArgs))
	}

	aOpen, err := app.New(config.Config{DataDir: filepath.Join(dir, "data-open"), RenderOff: true, HTTPAllowAny: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = aOpen.Close() }()

	if rec := postRetryWeb(aOpen, qid, true); rec.Code != http.StatusForbidden {
		t.Fatalf("HTTPAllowAny WebHandler retry-delivery = %d, want 403", rec.Code)
	}
}

func TestApp_ShellHandlerServesTheRestrictedAPIOnlyAndNoPanel(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	do := func(h http.Handler, method, path, remote string) int {
		req := httptest.NewRequestWithContext(context.Background(), method, "http://unix"+path, nil)
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		return rec.Code
	}

	shell := a.ShellHandler()

	for _, tc := range []struct {
		name, method, path string
		want               int
	}{
		{"status is served", http.MethodGet, "/v1/status", 200},
		{"liveness is served", http.MethodGet, "/healthz/live", 200},
		{"devices stay socket-only", http.MethodGet, "/v1/devices", 404},
		{"no panel at /", http.MethodGet, "/", 404},
		{"no assets", http.MethodGet, "/assets/app.js", 404},
	} {
		if got := do(shell, tc.method, tc.path, "@"); got != tc.want {
			t.Errorf("shell %s: %s %s = %d, want %d", tc.name, tc.method, tc.path, got, tc.want)
		}
	}

	// The TCP handler no longer serves a panel either.
	web := a.WebHandler()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+testLoopbackHost+"/", nil)
	req.Host = testLoopbackHost
	rec := httptest.NewRecorder()
	web.ServeHTTP(rec, req)

	if rec.Code != 404 {
		t.Errorf("web GET / = %d, want 404", rec.Code)
	}

	// A guarded launch route: refused for an unmarked Unix peer on TCP, open for the marked shell socket.
	const guarded = "/v1/questions/none/retry-delivery"
	if got := do(shell, "POST", guarded, "@"); got == 403 {
		t.Errorf("shell guarded route = 403, want it to pass the local guard")
	}

	treq := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+testLoopbackHost+guarded, nil)
	treq.Host, treq.RemoteAddr = testLoopbackHost, "@"
	treq.Header.Set("Content-Type", "application/json")

	trec := httptest.NewRecorder()
	web.ServeHTTP(trec, treq)

	if trec.Code != 403 {
		t.Errorf("web guarded route from a unix-style peer = %d, want 403", trec.Code)
	}
}
