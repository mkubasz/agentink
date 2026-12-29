package app_test

import (
	"encoding/json"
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

const (
	frameWelcome     = "welcome"
	evAnswerRecorded = "answer_recorded"
)

// profileSessionLog is the channel log of one profile.
func profileSessionLog(dir, profile string) string {
	return filepath.Join(dir, "users", "owner", "profiles", profile, "session", "events.jsonl")
}

// waitProfileLog waits until the profile's channel log holds n lines that carry name.
func waitProfileLog(t *testing.T, dir, profile, name string, n int) {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(profileSessionLog(dir, profile)); err == nil && strings.Count(string(b), name) >= n {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("profile %s: %d x %s never reached its channel log", profile, n, name)
}

// feedHub is an app with the bridge on, two profiles and two bound devices in each.
type feedHub struct {
	a      *app.App
	dir    string
	tokens map[string]string // device name -> token
}

func newFeedHub(t *testing.T, dir string) feedHub {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dir, RenderOff: true, SessionBridge: "on"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	fh := feedHub{a: a, dir: dir, tokens: map[string]string{}}

	for _, p := range []string{profAlpha, profBeta} {
		mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: p}), http.StatusCreated)
	}

	return fh
}

// addDevices makes the four bound clients.
func (fh feedHub) addDevices(t *testing.T) {
	t.Helper()

	for _, d := range []struct{ name, profile string }{{"a1", profAlpha}, {"a2", profAlpha}, {"b1", profBeta}, {"b2", profBeta}} {
		rec := asProfile(t, fh.a.Handler(), http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: d.name, Kind: kindClient, Scope: &api.DeviceScope{Profile: d.profile}})
		mustCode(t, rec, http.StatusCreated)

		var res api.AddDeviceResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}

		fh.tokens[d.name] = res.Token
	}
}

func channelHello(profile, device string) string {
	return fmt.Sprintf(`{"type":"hello","version":1,"profile":%q,"client":{"kind":"client","name":"iPad","device_id":%q}}`, profile, device)
}

func (fh feedHub) connect(t *testing.T, srv *httptest.Server, device, profile string) *websocket.Conn {
	t.Helper()

	c, _, err := sessionClient(t, srv, fh.tokens[device])
	if err != nil {
		t.Fatalf("%s: %v", device, err)
	}

	if w := exchange(t, c, channelHello(profile, device)); w["type"] != frameWelcome || w["profile"] != profile {
		t.Fatalf("%s: welcome = %v", device, w)
	}

	return c
}

// expectAnswer reads one event from c and checks that it is the recorded answer of question id.
func expectAnswer(t *testing.T, c *websocket.Conn, id string) {
	t.Helper()

	ev := exchange(t, c, "")
	data, _ := ev["data"].(map[string]any)

	if ev["type"] != "event" || ev["name"] != evAnswerRecorded || data["question_id"] != id {
		t.Fatalf("event = %v, want answer_recorded of %s", ev, id)
	}
}

// G10, feed: two profiles with two devices each. An event of one profile reaches the two devices of
// that profile and never the other two, the channel logs stay apart, and after a restart each profile
// goes on from its own durable cursor (nothing announced twice, nothing lost).
func TestProfileFeed_TwoProfilesTwoDevicesEachNeverCross(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fh := newFeedHub(t, dir)
	fh.addDevices(t)

	writeMarked(t, fh.a.Handler(), profAlpha, alphaMark)
	writeMarked(t, fh.a.Handler(), profBeta, betaMark)

	// Both profiles announced their questions asked; wait so the sockets start quiet.
	waitProfileLog(t, dir, profAlpha, "question_asked", 1)
	waitProfileLog(t, dir, profBeta, "question_asked", 1)

	srv := httptest.NewServer(fh.a.RemoteHandler())
	t.Cleanup(srv.Close)

	a1, a2 := fh.connect(t, srv, "a1", profAlpha), fh.connect(t, srv, "a2", profAlpha)
	b1, b2 := fh.connect(t, srv, "b1", profBeta), fh.connect(t, srv, "b2", profBeta)

	qa := askIn(t, fh.a, profAlpha, alphaMark)
	waitProfileLog(t, dir, profAlpha, "question_asked", 2)

	// The question itself is announced to the devices of alpha too; read it off first.
	for _, c := range []*websocket.Conn{a1, a2} {
		if ev := exchange(t, c, ""); ev["name"] != "question_asked" {
			t.Fatalf("alpha device event = %v", ev)
		}
	}

	answerIn(t, fh.a, profAlpha, qa)

	expectAnswer(t, a1, qa.QuestionID)
	expectAnswer(t, a2, qa.QuestionID)

	// (A read that times out closes the socket, so the quiet checks of the beta devices come last: the
	// first frame each of them reads below must be beta's own question, not alpha's answer.)
	if strings.Contains(readFile(t, profileSessionLog(dir, profBeta)), qa.QuestionID) {
		t.Fatal("alpha's question reached beta's channel log")
	}

	// And the other way round.
	qb := askIn(t, fh.a, profBeta, betaMark)
	waitProfileLog(t, dir, profBeta, "question_asked", 2)

	for _, c := range []*websocket.Conn{b1, b2} {
		if ev := exchange(t, c, ""); ev["name"] != "question_asked" {
			t.Fatalf("beta device event = %v", ev)
		}
	}

	answerIn(t, fh.a, profBeta, qb)

	expectAnswer(t, b1, qb.QuestionID)
	expectAnswer(t, b2, qb.QuestionID)
	nothingMore(t, a1, 400*time.Millisecond)
	nothingMore(t, a2, 400*time.Millisecond)

	restartKeepsEachProfilesCursor(t, dir, fh, srv)
}

// restartKeepsEachProfilesCursor closes the hub and opens another on the same data: the tokens still
// work, and a new answer in alpha makes exactly one more answer_recorded in alpha's log and none in beta's.
func restartKeepsEachProfilesCursor(t *testing.T, dir string, fh feedHub, srv *httptest.Server) {
	t.Helper()

	srv.Close()

	if err := fh.a.Close(); err != nil {
		t.Fatal(err)
	}

	again := newFeedHubOn(t, dir, feedHub{dir: dir, tokens: fh.tokens})

	srv2 := httptest.NewServer(again.a.RemoteHandler())
	t.Cleanup(srv2.Close)

	a1 := again.connect(t, srv2, "a1", profAlpha)
	b1 := again.connect(t, srv2, "b1", profBeta)

	q := askIn(t, again.a, profAlpha, alphaMark)
	waitProfileLog(t, dir, profAlpha, "question_asked", 3)

	if ev := exchange(t, a1, ""); ev["name"] != "question_asked" {
		t.Fatalf("after restart, alpha device event = %v", ev)
	}

	answerIn(t, again.a, profAlpha, q)

	expectAnswer(t, a1, q.QuestionID)
	nothingMore(t, b1, 400*time.Millisecond)

	if n := strings.Count(readFile(t, profileSessionLog(dir, profAlpha)), evAnswerRecorded); n != 2 {
		t.Errorf("alpha's channel log holds %d answer_recorded events, want 2 (one before the restart, one after)", n)
	}

	if n := strings.Count(readFile(t, profileSessionLog(dir, profBeta)), evAnswerRecorded); n != 1 {
		t.Errorf("beta's channel log holds %d answer_recorded events, want 1", n)
	}
}

// newFeedHubOn opens an app on an existing data dir (the profiles and tokens are already there).
func newFeedHubOn(t *testing.T, dir string, fh feedHub) feedHub {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dir, RenderOff: true, SessionBridge: "on"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	fh.a = a

	return fh
}

// A profile that does not exist has no channel: the upgrade is a 404 and no session directory appears.
func TestProfileFeed_AChannelForAnUnknownProfileIsNotFoundAndMakesNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fh := newFeedHub(t, dir)

	rec := asProfile(t, fh.a.Handler(), http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: "local-ipad", Kind: kindClient})
	mustCode(t, rec, http.StatusCreated)

	var res api.AddDeviceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(fh.a.Handler())
	t.Cleanup(srv.Close)

	_, status, _ := sessionClientAs(t, srv, "", profGhost)
	if status != http.StatusNotFound {
		t.Fatalf("a channel for a profile that does not exist = %d, want 404", status)
	}

	if _, err := os.Stat(filepath.Join(dir, "users", "owner", "profiles", profGhost)); err == nil {
		t.Fatal("a directory was made for a profile that does not exist")
	}
}

// answerIn confirms a question of the profile as the browser panel does.
func answerIn(t *testing.T, a *app.App, profile string, q api.AskResponse) {
	t.Helper()

	mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/questions/"+q.QuestionID+"/answer", profile,
		map[string]any{"question_rev": q.Rev, "fields": map[string]string{}, "words": "x"}), http.StatusOK)
}
