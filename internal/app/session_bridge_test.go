package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// answerOverREST confirms a question as the browser panel does.
func answerOverREST(t *testing.T, a *app.App, q api.AskResponse, words string) {
	t.Helper()

	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/questions/"+q.QuestionID+"/answer",
		fmt.Sprintf(`{"question_rev":%d,"fields":{},"words":%q}`, q.Rev, words), http.StatusOK, nil)
}

// nothingMore reports a frame that arrives within d, if any.
func nothingMore(t *testing.T, c *websocket.Conn, d time.Duration) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()

	if _, data, err := c.Read(ctx); err == nil {
		t.Fatalf("an unexpected frame arrived: %s", data)
	}
}

// waitAnnounced waits until the feed has put the event name on the channel log: the question asked
// is announced too (QuestionAsked is on the allow-list), asynchronously, so a test that wants a quiet
// channel waits for it before a device connects.
func waitAnnounced(t *testing.T, a *app.App, name string) {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(sessionLog(a)); err == nil && strings.Contains(string(b), name) {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("%s was not announced on the channel log", name)
}

func sessionLog(a *app.App) string {
	return filepath.Join(a.DataDir(), "users", "owner", "profiles", "default", "session", "events.jsonl")
}

func TestApp_ConfirmationFromAnotherSourceReachesAConnectedDevice(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{SessionBridge: "on"})
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	q := askQuestion(t, a)
	waitAnnounced(t, a, "question_asked")

	c, _, err := sessionClient(t, srv, token)
	if err != nil {
		t.Fatal(err)
	}

	_ = exchange(t, c, helloMsg)

	answerOverREST(t, a, q, "secret words of the owner")

	ev := exchange(t, c, "")
	data, _ := ev["data"].(map[string]any)

	if ev["type"] != "event" || ev["name"] != "answer_recorded" || data["question_id"] != q.QuestionID || strings.Contains(fmt.Sprint(ev), "secret") {
		t.Fatalf("event = %v", ev)
	}

	nothingMore(t, c, 500*time.Millisecond)
}

func TestApp_AnAnswerThroughTheChannelMakesExactlyOneEvent(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{SessionBridge: "on"})
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	q := askQuestion(t, a)
	waitAnnounced(t, a, "question_asked")

	c, _, err := sessionClient(t, srv, token)
	if err != nil {
		t.Fatal(err)
	}

	_ = exchange(t, c, helloMsg)

	cmd := fmt.Sprintf(`{"type":"command","id":"c1","name":"inbox.answer","payload":{"question_id":%q,"question_rev":%d,"words":"yes"}}`, q.QuestionID, q.Rev)
	if ack, ev := acceptedPair(t, c, cmd); ack["status"] != statusAccepted || ev["name"] != "answer_recorded" {
		t.Fatalf("ack = %v, event = %v", ack, ev)
	}

	nothingMore(t, c, 700*time.Millisecond)

	if n := strings.Count(readFile(t, sessionLog(a)), "answer_recorded"); n != 1 {
		t.Fatalf("the channel log holds %d answer_recorded events, want 1", n)
	}
}

func TestApp_TheBridgeIsOffByDefaultAndDoesNotReplayOnRestart(t *testing.T) {
	t.Parallel()

	// Zero-value config: nothing is bridged, the channel log is never even created.
	off, _ := remoteHub(t, config.Config{})
	answerOverREST(t, off, askQuestion(t, off), "x")
	time.Sleep(300 * time.Millisecond)

	if _, err := os.Stat(sessionLog(off)); err == nil {
		t.Fatal("the bridge ran with a zero-value config")
	}

	// With the bridge on, one answer is one event, and a restart on the same data does not emit it again.
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, RenderOff: true, SessionBridge: "on"}

	first, err := app.New(cfg, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	answerOverREST(t, first, askQuestion(t, first), "once")

	if err := first.Close(); err != nil { // drains the bridge worker
		t.Fatal(err)
	}

	second, err := app.New(cfg, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = second.Close() })

	time.Sleep(300 * time.Millisecond)

	if n := strings.Count(readFile(t, sessionLog(second)), "answer_recorded"); n != 1 {
		t.Fatalf("after a restart the channel log holds %d events, want 1", n)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path) //nolint:gosec // a path under the test's temp dir
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestApp_AnAnswerGivenWhileTheBridgeWasOffIsHistoryAndOnlyNewFactsAreAnnounced(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	// The hub ran without the bridge: the question and its answer are in the project log only.
	before, err := app.New(config.Config{DataDir: dir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	answerOverREST(t, before, askQuestion(t, before), "words")

	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	// The first start of the feed (no cursor, an empty channel log, INK-69 Q14 = A) passes over that
	// history: a device gets it through refetch. A fact made after the start is announced.
	after, err := app.New(config.Config{DataDir: dir, RenderOff: true, SessionBridge: "on"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = after.Close() })

	var asked api.AskResponse

	doJSONRequest(t, after.Handler(), http.MethodPost, "/v1/questions",
		`{"project":"demo","question":{"kind":"decision","title":"Ship it too?","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}}`,
		http.StatusCreated, &asked)

	answerOverREST(t, after, asked, "words")

	deadline := time.Now().Add(time.Minute)

	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(sessionLog(after)); err == nil && strings.Count(string(b), "answer_recorded") >= 1 && strings.Count(string(b), "question_asked") >= 1 {
			time.Sleep(300 * time.Millisecond) // the history would land here

			b, _ = os.ReadFile(sessionLog(after))
			if strings.Count(string(b), "answer_recorded") != 1 || strings.Count(string(b), "question_asked") != 1 {
				t.Fatalf("the history was announced or an event doubled:\n%s", b)
			}

			if strings.Contains(string(b), "words") {
				t.Fatal("the channel log carries the owner's words")
			}

			return
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Fatal("the answer given after the start was not announced")
}
