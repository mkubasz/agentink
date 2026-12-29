package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/session"
)

// sessionClient dials the hub's session channel and says hello.
func sessionClient(t *testing.T, srv *httptest.Server, token string) (*websocket.Conn, int, error) {
	t.Helper()

	return sessionClientAs(t, srv, token, "")
}

// sessionClientAs is sessionClient with an X-AgentInk-Profile header (empty: none).
func sessionClientAs(t *testing.T, srv *httptest.Server, token, profile string) (*websocket.Conn, int, error) {
	t.Helper()

	hdr := http.Header{}
	if token != "" {
		hdr.Set("Authorization", "Bearer "+token)
	}

	if profile != "" {
		hdr.Set("X-AgentInk-Profile", profile)
	}

	// The first dial for a profile composes it before the upgrade, which is slow on a loaded host.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v1/session", &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: []string{session.Subprotocol}})

	status := 0

	if resp != nil {
		status = resp.StatusCode
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}

	if c != nil {
		t.Cleanup(func() { _ = c.CloseNow() })
	}

	return c, status, err
}

func exchange(t *testing.T, c *websocket.Conn, msg string) map[string]any {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if msg != "" {
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}

	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	if err := contracts.Validate(session.Contract, data); err != nil {
		t.Fatalf("frame breaks the contract: %v\n%s", err, data)
	}

	var f map[string]any
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}

	return f
}

const (
	statusRejected = "rejected"
	statusAccepted = "accepted"
)

const helloMsg = `{"type":"hello","version":1,"profile":"default","client":{"kind":"client","name":"iPad","device_id":"ipad-1"}}`

func TestApp_SessionChannelOnTheRemoteListener(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	refusedWithoutAClientToken(t, a, srv)

	c, _, err := sessionClient(t, srv, token)
	if err != nil {
		t.Fatalf("dial with a client token: %v", err)
	}

	if w := exchange(t, c, helloMsg); w["type"] != frameWelcome || w["replay"] != "none" {
		t.Fatalf("welcome = %v", w)
	}

	// The first real command answers an inbox question through the inbox's own slice.
	q := askQuestion(t, a)
	cmd := fmt.Sprintf(`{"type":"command","id":"c1","name":"inbox.answer","expected_version":0,"payload":{"question_id":%q,"question_rev":%d,"words":"yes, go ahead"}}`, q.QuestionID, q.Rev)

	var ack, ev map[string]any

	if first := exchange(t, c, cmd); first["type"] == "ack" {
		ack, ev = first, exchange(t, c, "")
	} else {
		ev, ack = first, exchange(t, c, "")
	}

	data, _ := ev["data"].(map[string]any)
	if ack["status"] != statusAccepted || ev["name"] != evAnswerRecorded || data["question_id"] != q.QuestionID || strings.Contains(fmt.Sprint(ev), "go ahead") {
		t.Fatalf("ack = %v, event = %v", ack, ev)
	}

	questionIsConfirmed(t, a, q.QuestionID)

	slicesRefuse(t, c, cmd)

	// Revoking the device from the CLI socket closes the open channel with bye revoked.
	del := httptest.NewRecorder()
	a.Handler().ServeHTTP(del, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "http://unix/v1/devices/ipad", http.NoBody))

	if del.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", del.Code)
	}

	if bye := exchange(t, c, ""); bye["type"] != "bye" || bye["code"] != "revoked" {
		t.Fatalf("got %v, want bye revoked", bye)
	}
}

func TestApp_SessionChannelOnTheShellSocketNeedsNoToken(t *testing.T) {
	t.Parallel()

	a, _ := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.ShellHandler())
	t.Cleanup(srv.Close)

	c, _, err := sessionClient(t, srv, "")
	if err != nil {
		t.Fatalf("dial the shell socket: %v", err)
	}

	if w := exchange(t, c, helloMsg); w["type"] != frameWelcome {
		t.Fatalf("welcome = %v", w)
	}
}

func TestApp_SessionChannelIsNotOnTheLoopbackWebListener(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.WebHandler())
	t.Cleanup(srv.Close)

	if _, status, err := sessionClient(t, srv, token); err == nil || status == http.StatusSwitchingProtocols {
		t.Fatalf("the loopback web listener upgraded a session: status %d, err %v", status, err)
	}
}

// refusedWithoutAClientToken checks that no token, a reader's token and an unknown one get 401.
func refusedWithoutAClientToken(t *testing.T, a *app.App, srv *httptest.Server) {
	t.Helper()

	readerBody, _ := json.Marshal(api.AddDeviceRequest{Name: "kindle", Kind: "reader", Projects: []string{"demo"}})
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/devices", bytes.NewReader(readerBody)))

	var reader api.AddDeviceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &reader); err != nil || reader.Token == "" {
		t.Fatalf("add reader: %d %s", rec.Code, rec.Body.String())
	}

	for name, tok := range map[string]string{"no token": "", "reader token": reader.Token, "unknown token": "nope"} {
		if _, status, err := sessionClient(t, srv, tok); err == nil || status != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, err %v, want 401", name, status, err)
		}
	}
}

// askQuestion registers a project and asks one decision question, as an agent would.
func askQuestion(t *testing.T, a *app.App) api.AskResponse {
	t.Helper()

	reg, _ := json.Marshal(api.RegisterProjectRequest{Slug: "demo", Name: "Demo", Path: t.TempDir()})
	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/projects", string(reg), http.StatusCreated, nil)

	var asked api.AskResponse

	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/questions",
		`{"project":"demo","question":{"kind":"decision","title":"Ship it?","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}}`,
		http.StatusCreated, &asked)

	return asked
}

// codeOf is error.code of an ack.
func codeOf(f map[string]any) string {
	e, _ := f["error"].(map[string]any)
	c, _ := e["code"].(string)

	return c
}

// slicesRefuse checks the slice's own rules over the channel, and that a mission command never
// gets as far as a slice.
func slicesRefuse(t *testing.T, c *websocket.Conn, cmd string) {
	t.Helper()

	// Answering it again, and an unknown question, are rejected by the slice's own rules.
	again := exchange(t, c, strings.Replace(strings.Replace(cmd, `"id":"c1"`, `"id":"c2"`, 1), `"expected_version":0,`, "", 1))
	if again["status"] != statusRejected || codeOf(again) != "already_answered" {
		t.Fatalf("second answer = %v", again)
	}

	ghost := exchange(t, c, `{"type":"command","id":"c3","name":"inbox.answer","payload":{"question_id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","question_rev":1,"words":"x"}}`)
	if ghost["status"] != statusRejected || codeOf(ghost) != "unknown_question" {
		t.Fatalf("unknown question = %v", ghost)
	}

	// A mission command never gets as far as a slice.
	mission := exchange(t, c, `{"type":"command","id":"c4","name":"mission.launch","payload":{}}`)
	if mission["status"] != statusRejected || codeOf(mission) != "command_not_allowed" {
		t.Fatalf("mission.launch = %v", mission)
	}
}

// questionIsConfirmed checks that the inbox slice recorded the answer the channel carried.
func questionIsConfirmed(t *testing.T, a *app.App, id string) {
	t.Helper()

	// The slice recorded it: the question is confirmed, with the channel device as actor.
	rec2 := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec2, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://unix/v1/questions/"+id, http.NoBody))

	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "yes, go ahead") || !strings.Contains(rec2.Body.String(), "confirmed") {
		t.Fatalf("question after the channel answer = %d %s", rec2.Code, rec2.Body.String())
	}
}

// critical questions: the slice's own rule, with the stamp carried by the command and by nothing else.
func TestApp_SessionChannelAnswersACriticalQuestionOnlyWithAStamp(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	reg, _ := json.Marshal(api.RegisterProjectRequest{Slug: "demo", Name: "Demo", Path: t.TempDir()})
	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/projects", string(reg), http.StatusCreated, nil)

	c, _, err := sessionClient(t, srv, token)
	if err != nil {
		t.Fatal(err)
	}

	_ = exchange(t, c, helloMsg)

	ask := func(critical bool) api.AskResponse {
		var asked api.AskResponse

		doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/questions",
			fmt.Sprintf(`{"project":"demo","question":{"kind":"stamp","title":"Deploy?","critical":%t}}`, critical), http.StatusCreated, &asked)

		return asked
	}

	cmd := func(id string, q api.AskResponse, extra string) string {
		return fmt.Sprintf(`{"type":"command","id":%q,"name":"inbox.answer","payload":{"question_id":%q,"question_rev":%d,"words":"approved"%s}}`, id, q.QuestionID, q.Rev, extra)
	}

	crit := ask(true)

	for name, extra := range map[string]string{"no stamp": "", "stamp false": `,"stamp":false`} {
		if got := exchange(t, c, cmd("n-"+strings.ReplaceAll(name, " ", "-"), crit, extra)); got["status"] != statusRejected || codeOf(got) != "stamp_required" {
			t.Fatalf("%s: %v, want rejected stamp_required", name, got)
		}
	}

	if ack, _ := acceptedPair(t, c, cmd("ok", crit, `,"stamp":true`)); ack["status"] != statusAccepted {
		t.Fatalf("critical with stamp true: %v", ack)
	}

	// A stamp on a question that needs none is harmless.
	plain := ask(false)
	if ack, _ := acceptedPair(t, c, cmd("plain", plain, `,"stamp":true`)); ack["status"] != statusAccepted {
		t.Fatalf("non-critical with stamp true: %v", ack)
	}
}

// acceptedPair sends cmd and returns the ack and the event, which arrive in either order.
func acceptedPair(t *testing.T, c *websocket.Conn, cmd string) (ack, ev map[string]any) {
	t.Helper()

	first := exchange(t, c, cmd)
	if first["type"] == "ack" {
		return first, exchange(t, c, "")
	}

	return exchange(t, c, ""), first
}
