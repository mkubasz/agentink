package recordactivity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const mission = "01M9Y214G4DYDY9KYJTMN4E51B"

func serve(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("POST /v1/missions/{id}/activity", h)
	mux.HandleFunc("GET /v1/missions/{id}/activity", h.ServeRead)

	return mux
}

func post(t *testing.T, mux http.Handler, id string, body []byte) int {
	t.Helper()

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/missions/"+id+"/activity", bytes.NewReader(body)))

	return w.Code
}

const testProject = "agentink"

func valid(kind string) []byte {
	b, _ := json.Marshal(api.MissionActivity{At: time.Now().UTC(), Agent: activity.AgentClaude, Project: testProject, Kind: kind}) //nolint:errchkjson // static shape

	return b
}

func TestPostValidatesAndGetPages(t *testing.T) {
	t.Parallel()

	mux := serve(New(activitylog.New(t.TempDir()), Options{}))

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+mission+"/activity", nil))

	if w.Code != http.StatusNotFound {
		t.Fatalf("no file yet: %d", w.Code)
	}

	for i := range 3 {
		body, _ := json.Marshal(api.MissionActivity{At: time.Now().UTC(), Agent: activity.AgentClaude, Project: testProject, Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: fmt.Sprint("prompt ", i)}}) //nolint:errchkjson // static shape
		if code := post(t, mux, mission, body); code != http.StatusAccepted {
			t.Fatalf("post: %d", code)
		}
	}

	bad := map[string]struct {
		id   string
		body []byte
	}{
		"bad id":        {"not-a-ulid", valid(api.ActivityPrompt)},
		"lower id":      {strings.ToLower(mission), valid(api.ActivityPrompt)},
		"hub-only kind": {mission, valid(api.ActivityHubStopped)},
		"unknown kind":  {mission, valid("rm -rf")},
		"other mission": {mission, []byte(`{"mission_id":"01M9Y214G4DYDY9KYJTMN4E51C","agent":"claude","kind":"prompt","at":"2026-12-16T00:00:00Z"}`)},
		"seq set":       {mission, []byte(`{"seq":9,"agent":"claude","kind":"prompt","at":"2026-12-16T00:00:00Z"}`)},
		"not json":      {mission, []byte(`{`)},
		"over 1 MiB":    {mission, append(append([]byte(`{"agent":"claude","kind":"prompt","at":"2026-12-16T00:00:00Z","text":{"text":"`), bytes.Repeat([]byte("a"), 1<<20)...), []byte(`"}}`)...)},
	}

	for name, c := range bad {
		if code := post(t, mux, c.id, c.body); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, code)
		}
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+mission+"/activity?after=1&limit=1", nil))

	var page api.MissionActivityPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
		t.Fatalf("get: %d %v", w.Code, err)
	}

	if len(page.Records) != 1 || page.Records[0].Seq != 2 || page.Records[0].MissionID != mission || page.NextAfter != 2 {
		t.Fatalf("page: %+v", page)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+mission+"/activity?limit=-1", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("negative limit: %d", w.Code)
	}
}

// fakeBus applies each event to the projection, as the bus does.
type fakeBus struct {
	missions *agentmission.Missions
	events   []eventlog.Envelope
}

func (b *fakeBus) Publish(_ context.Context, e eventlog.Envelope) error {
	b.events = append(b.events, e)

	return b.missions.Apply(e)
}

func queued(t *testing.T, m *agentmission.Missions) {
	t.Helper()

	raw, _ := json.Marshal(agentmission.QueuedData{MissionID: mission, Project: testProject, Profile: activity.AgentClaude}) //nolint:errchkjson // static shape
	if err := m.Apply(eventlog.Envelope{ID: eventlog.NewID(time.Now()), Type: agentmission.EventMissionQueued, Project: testProject, Subject: "mission/" + mission, Data: raw}); err != nil {
		t.Fatal(err)
	}
}

// A session that its own agent closes carries where its folder stood then.
func TestSessionEndRecordsWhereTheFolderStood(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	var head []byte

	for _, args := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "one"}, {"rev-parse", "HEAD"}} {
		out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput() //nolint:gosec // G204: the test's own arguments
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}

		head = bytes.TrimSpace(out)
	}

	raw, _ := json.Marshal(agentmission.QueuedData{MissionID: mission, Project: testProject, Cwd: dir, Profile: activity.AgentClaude, RuntimeKind: runtime.RuntimeKindExternal}) //nolint:errchkjson // static shape

	synctest.Test(t, func(t *testing.T) {
		m := agentmission.NewMissions()
		if err := m.Apply(eventlog.Envelope{ID: eventlog.NewID(time.Now()), Type: agentmission.EventMissionQueued, Project: testProject, Subject: "mission/" + mission, Data: raw}); err != nil {
			t.Fatal(err)
		}

		h := New(activitylog.New(t.TempDir()), Options{Bus: &fakeBus{missions: m}, Missions: m})

		// The hook that brings the record may have gone by then.
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		// Somebody else tries to end the session, and does not in the end.
		release, _ := m.TryEnd(mission)

		var hook sync.WaitGroup

		hook.Go(func() {
			if _, err := h.Handle(ctx, Record{ID: mission, Activity: api.MissionActivity{Agent: activity.AgentClaude, Kind: api.ActivitySessionEnd, At: time.Now()}}); err != nil {
				t.Error(err)
			}
		})

		synctest.Wait() // for the other one

		if got, _ := m.Get(mission); got.Status == agentmission.MissionStatusFinished {
			t.Error("the session was finished while somebody else was ending it")
		}

		if lock := &h.stripes[stripeOf(mission)]; lock.TryLock() {
			lock.Unlock()
		} else {
			t.Error("the next records of these missions wait for the end too")
		}

		release()
		hook.Wait()

		if got, _ := m.Get(mission); got.Status != agentmission.MissionStatusFinished || got.EndCommit != string(head) {
			t.Errorf("session = %s at %q, want it finished at %s", got.Status, got.EndCommit, head)
		}
	})
}

// While the end of a closed session waits, the owner can open it again: the new agent
// is not the one that closed it.
func TestSessionEndLeavesTheNextAgent(t *testing.T) {
	t.Parallel()

	for name, reopened := range map[string]agentmission.ReopenedData{
		"another conversation": {MissionID: mission, AgentSessionID: "two"},
		"another pane":         {MissionID: mission, Handle: map[string]string{"rex_block": "b2"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				m := agentmission.NewMissions()
				bus := &fakeBus{missions: m}
				h := New(activitylog.New(t.TempDir()), Options{Bus: bus, Missions: m})

				h.publishMissionEvent(t.Context(), testProject, mission, agentmission.EventMissionQueued,
					agentmission.QueuedData{MissionID: mission, Project: testProject, Profile: activity.AgentClaude, RuntimeKind: runtime.RuntimeKindExternal})

				release, _ := m.TryEnd(mission)

				var hook sync.WaitGroup

				hook.Go(func() {
					if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: api.MissionActivity{
						Agent: activity.AgentClaude, AgentSessionID: "one", Kind: api.ActivitySessionEnd, At: time.Now(),
					}}); err != nil {
						t.Error(err)
					}
				})

				synctest.Wait()
				h.publishMissionEvent(t.Context(), testProject, mission, agentmission.EventMissionReopened, reopened)
				release()
				hook.Wait()

				if got, _ := m.Get(mission); got.Status != agentmission.MissionStatusRunning {
					t.Errorf("the reopened session is %s", got.Status)
				}
			})
		})
	}
}

// Who ended a session first is who ended it, though its agent closed it meanwhile.
func TestSessionEndLeavesAnEndedSession(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		m, bus, end := closingSession(t)
		release, _ := m.TryEnd(mission)
		done := end("one")

		synctest.Wait()

		if err := bus.Publish(t.Context(), eventlog.Envelope{
			ID: eventlog.NewID(time.Now()), Type: agentmission.EventMissionStopped, Project: testProject, Subject: "mission/" + mission, Data: []byte(`{}`),
		}); err != nil {
			t.Fatal(err)
		}

		release()
		done()

		if got, _ := m.Get(mission); got.Status != agentmission.MissionStatusStopped {
			t.Errorf("the stopped session is %s", got.Status)
		}

		if slices.ContainsFunc(bus.events, func(e eventlog.Envelope) bool { return e.Type == agentmission.EventMissionFinished }) {
			t.Error("the stopped session was finished once more")
		}
	})
}

// The record that closes a session can be the first to name its conversation.
func TestSessionEndNamesTheConversation(t *testing.T) {
	t.Parallel()

	m, _, end := closingSession(t)
	end("one")()

	if got, _ := m.Get(mission); got.Status != agentmission.MissionStatusFinished || got.AgentSessionID != "one" {
		t.Errorf("the closed session %q is %s", got.AgentSessionID, got.Status)
	}
}

// closingSession is a session that a person opened; end brings the record that its
// agent closed it, and what end returns waits until that is dealt with.
func closingSession(t *testing.T) (m *agentmission.Missions, b *fakeBus, end func(conversation string) func()) {
	t.Helper()

	m = agentmission.NewMissions()
	b = &fakeBus{missions: m}
	h := New(activitylog.New(t.TempDir()), Options{Bus: b, Missions: m})

	h.publishMissionEvent(t.Context(), testProject, mission, agentmission.EventMissionQueued, agentmission.QueuedData{
		MissionID: mission, Project: testProject, Profile: activity.AgentClaude, RuntimeKind: runtime.RuntimeKindExternal,
	})

	return m, b, func(conversation string) func() {
		var hook sync.WaitGroup

		hook.Go(func() {
			if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: api.MissionActivity{
				Agent: activity.AgentClaude, AgentSessionID: conversation, Kind: api.ActivitySessionEnd, At: time.Now(),
			}}); err != nil {
				t.Error(err)
			}
		})

		return hook.Wait
	}
}

func TestRecordPublishesStateOnlyOnChange(t *testing.T) {
	t.Parallel()

	m := agentmission.NewMissions()
	queued(t, m)

	bus := &fakeBus{missions: m}
	h := New(activitylog.New(t.TempDir()), Options{Bus: bus, Missions: m})
	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	for i, kind := range []string{api.ActivitySessionStart, api.ActivityPrompt, api.ActivityToolStart, api.ActivityTurnEnd, api.ActivityToolEnd} {
		at := base.Add(time.Duration(i) * time.Second)
		if kind == api.ActivityToolEnd {
			at = base // late: older than the turn_end
		}

		if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: api.MissionActivity{Agent: activity.AgentClaude, Kind: kind, At: at}}); err != nil {
			t.Fatal(err)
		}
	}

	if len(bus.events) != 2 {
		t.Fatalf("events: %d, want working and awaiting_prompt", len(bus.events))
	}

	var last activity.MissionStateChangedData

	_ = json.Unmarshal(bus.events[1].Data, &last)

	if bus.events[1].Type != activity.EventMissionStateChanged || bus.events[1].Project != testProject || last.State != activity.ActivityAwaitingPrompt {
		t.Fatalf("last event: %+v %+v", bus.events[1], last)
	}

	if bytes.Contains(bus.events[1].Data, []byte("text")) {
		t.Fatalf("content in the event log: %s", bus.events[1].Data)
	}

	page, err := h.HandleRead(t.Context(), Read{ID: mission})
	if err != nil || page.State != activity.ActivityAwaitingPrompt || page.Since == nil || !page.Since.Equal(base.Add(3*time.Second)) {
		t.Fatalf("page state: %+v %v", page, err)
	}
}

func TestReadFoldsAnExpeditionAndHonoursItsEnd(t *testing.T) {
	t.Parallel()

	end := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	ended := false
	h := New(activitylog.New(t.TempDir()), Options{Missions: agentmission.NewMissions(), Ended: func(string) (time.Time, bool) { return end, ended }})

	if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: api.MissionActivity{Agent: "agy", Kind: api.ActivityPrompt, At: end.Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}

	if page, _ := h.HandleRead(t.Context(), Read{ID: mission}); page.State != activity.ActivityWorking {
		t.Fatalf("running expedition: %+v", page)
	}

	ended = true

	if page, _ := h.HandleRead(t.Context(), Read{ID: mission}); page.State != activity.ActivityEnded || !page.Since.Equal(end) {
		t.Fatalf("ended expedition: %+v", page)
	}
}

type liveSpy struct{ got []api.EventStreamMessage }

func (l *liveSpy) Publish(m api.EventStreamMessage) { l.got = append(l.got, m) }

// R12 (Must not 4): an open timeline hears of each record by its seq alone;
// the content stays behind GET.
func TestLiveNudgeCarriesNoContent(t *testing.T) {
	t.Parallel()

	live := &liveSpy{}
	h := New(activitylog.New(t.TempDir()), Options{Live: live})
	rec := api.MissionActivity{At: time.Now().UTC(), Agent: activity.AgentClaude, Project: testProject, Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: "do the secret thing"}}

	if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: rec}); err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(live.got) //nolint:errchkjson // static shape
	if len(live.got) != 1 || live.got[0].ID != "1" || live.got[0].Subject != "mission/"+mission || strings.Contains(string(raw), "secret") {
		t.Fatalf("nudges = %s", raw)
	}
}

// The end of a turn is heard once, and only the agent's own: a subagent's turn
// ends while the mission goes on.
func TestTurnEndIsHeard(t *testing.T) {
	t.Parallel()

	var heard []string

	h := New(activitylog.New(t.TempDir()), Options{OnTurnEnd: func(id string) { heard = append(heard, id) }})

	for i, rec := range []api.MissionActivity{
		{Kind: api.ActivityPrompt}, {Kind: api.ActivityTurnEnd, SubagentID: "sub"}, {Kind: api.ActivityTurnEnd}, {Kind: api.ActivitySessionEnd},
	} {
		rec.At, rec.Agent = time.Now().UTC().Add(time.Duration(i)*time.Second), activity.AgentClaude
		if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: rec}); err != nil {
			t.Fatal(err)
		}
	}

	if len(heard) != 1 || heard[0] != mission {
		t.Errorf("turn ends heard = %v, want the mission's one", heard)
	}
}

// G6 (AQ4 A, R18): a hub stop and start mark every live run's timeline, so
// the gap shows; a run that ended gets no marker, and markers move no state.
func TestTimelineShowsHubDownGap(t *testing.T) {
	t.Parallel()

	const ended = "01M9Y214G4DYDY9KYJTMN4E51D"

	dir := t.TempDir()
	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	h := New(activitylog.New(dir), Options{})

	for _, r := range []Record{
		{ID: mission, Activity: api.MissionActivity{At: base, Agent: activity.AgentClaude, Kind: api.ActivityPrompt}},
		{ID: ended, Activity: api.MissionActivity{At: base, Agent: activity.AgentClaude, Kind: api.ActivitySessionEnd}},
	} {
		if _, err := h.Handle(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}

	if err := h.MarkHub(api.ActivityHubStopped, base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	restarted := New(activitylog.New(dir), Options{})
	if err := restarted.MarkHub(api.ActivityHubStarted, base.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	page, err := restarted.HandleRead(t.Context(), Read{ID: mission})
	if err != nil {
		t.Fatal(err)
	}

	kinds := make([]string, 0, len(page.Records))
	for _, r := range page.Records {
		kinds = append(kinds, r.Kind)
	}

	if strings.Join(kinds, ",") != "prompt,hub_stopped,hub_started" || page.State != activity.ActivityWorking ||
		!page.Records[2].At.Equal(base.Add(5*time.Minute)) || page.Records[1].Agent != activity.AgentHub {
		t.Fatalf("timeline = %v state %q: %+v", kinds, page.State, page.Records)
	}

	if done, _ := restarted.HandleRead(t.Context(), Read{ID: ended}); len(done.Records) != 1 {
		t.Fatalf("an ended run got markers: %+v", done.Records)
	}
}

// G5c (C6): an id with `../`, an encoded slash or outside the ULID shape is
// 400 on POST and GET, and nothing lands outside <data>/activity.
func TestActivityIDContainment(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	root := filepath.Join(data, "activity")
	mux := serve(New(activitylog.New(data), Options{}))

	// A bare `..` never reaches the handler: ServeMux cleans the path and
	// redirects (307). Everything that does reach it is 400.
	refused := func(id string, code int) bool {
		return code == http.StatusBadRequest || (id == ".." && code == http.StatusTemporaryRedirect)
	}

	for _, id := range []string{"..%2F..%2Fescape", "..", "%2E%2E", mission + "%2F..", "01M9Y214G4DYDY9KYJTMN4E51", "01M9Y214G4DYDY9KYJTMN4E51BX", "01M9Y214G4DYDY9KYJTMN4E5IL"} {
		if code := post(t, mux, id, valid(api.ActivityPrompt)); !refused(id, code) {
			t.Fatalf("POST %q: %d", id, code)
		}

		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+id+"/activity", nil))

		if !refused(id, w.Code) {
			t.Fatalf("GET %q: %d", id, w.Code)
		}
	}

	if code := post(t, mux, mission, valid(api.ActivityPrompt)); code != http.StatusAccepted {
		t.Fatalf("a good id: %d", code)
	}

	var files []string

	_ = filepath.WalkDir(data, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}

		return err //nolint:wrapcheck // walking the test's own dir
	})

	if len(files) != 1 || files[0] != filepath.Join(root, mission, "activity.jsonl") {
		t.Fatalf("files under the data dir: %v", files)
	}
}

// G5b (D0b/D4): an expedition's id, which the missions projection does not
// know, reads its timeline over GET, folded to ended once the expedition is.
func TestExpeditionTimelineReadable(t *testing.T) {
	t.Parallel()

	end := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	mux := serve(New(activitylog.New(t.TempDir()), Options{Missions: agentmission.NewMissions(), Ended: func(string) (time.Time, bool) { return end, true }}))

	for _, kind := range []string{api.ActivitySessionStart, api.ActivityPrompt, api.ActivityTurnEnd} {
		if code := post(t, mux, mission, valid(kind)); code != http.StatusAccepted {
			t.Fatalf("post %s: %d", kind, code)
		}
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+mission+"/activity", nil))

	var page api.MissionActivityPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
		t.Fatalf("get: %d %v", w.Code, err)
	}

	if len(page.Records) != 3 || page.State != activity.ActivityEnded || page.Since == nil || !page.Since.Equal(end) {
		t.Fatalf("expedition timeline: %+v", page)
	}
}

// G5: a mission known to the projection but with no activity file (launched
// before INK-8, or no hook yet) reads as an empty timeline with its state,
// not as a missing one; a run unknown to both stays 404.
func TestMissionWithoutActivityReadsEmpty(t *testing.T) {
	t.Parallel()

	m := agentmission.NewMissions()
	queued(t, m)

	mux := serve(New(activitylog.New(t.TempDir()), Options{Missions: m}))

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/"+mission+"/activity?after=7", nil))

	var page api.MissionActivityPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != http.StatusOK || err != nil || len(page.Records) != 0 || page.NextAfter != 7 {
		t.Fatalf("known mission without a file: %d %s", w.Code, w.Body)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/missions/01M9Y214G4DYDY9KYJTMN4E51D/activity", nil))

	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown run: %d %s", w.Code, w.Body)
	}
}

func TestRecordActivity_ConcurrentMultiMissionShardedLocks(t *testing.T) {
	t.Parallel()

	h := New(activitylog.New(t.TempDir()), Options{})
	base := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	const (
		missionCount = 40
		perMission   = 5
	)

	ids := make([]string, missionCount)
	for i := range missionCount {
		ids[i] = fmt.Sprintf("01M9Y214G4DYDY9KYJTMN4%04d", i)
	}

	var wg sync.WaitGroup

	errCh := make(chan error, missionCount*perMission)

	for mIdx, id := range ids {
		wg.Add(1)

		go func(idx int, mid string) {
			defer wg.Done()

			for j := range perMission {
				_, err := h.Handle(t.Context(), Record{
					ID: mid,
					Activity: api.MissionActivity{
						Agent: activity.AgentClaude,
						Kind:  api.ActivityToolStart,
						Tool:  fmt.Sprintf("tool-%d-%d", idx, j),
						At:    base.Add(time.Duration(j) * time.Millisecond),
					},
				})
				if err != nil {
					errCh <- err
				}
			}
		}(mIdx, id)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent Handle failed: %v", err)
	}

	for _, id := range ids {
		page, err := h.HandleRead(t.Context(), Read{ID: id, Limit: 20})
		if err != nil || len(page.Records) != perMission || page.NextAfter != perMission {
			t.Fatalf("mission %s read = (%+v, %v), want %d records", id, page, err, perMission)
		}
	}
}

func seedActivityFile(t *testing.T, store *activitylog.Store, missionID string, recs []api.MissionActivity, tornSuffix string) {
	t.Helper()

	p := filepath.Join(store.Root(), missionID, "activity.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer

	for _, r := range recs {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}

		buf.Write(raw)
		buf.WriteByte('\n')
	}

	buf.WriteString(tornSuffix)

	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeActivityRecords(missionID string, count int, custom map[int64]func(*api.MissionActivity)) []api.MissionActivity {
	base := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	recs := make([]api.MissionActivity, count)

	for i := range count {
		seq := int64(i + 1)
		r := api.MissionActivity{
			Seq:       seq,
			At:        base.Add(time.Duration(i) * time.Second),
			MissionID: missionID,
			Project:   testProject,
			Agent:     activity.AgentClaude,
			Kind:      api.ActivityPrompt,
			Text:      &api.ClippedText{Text: fmt.Sprintf("prompt-%d", seq)},
		}

		if fn, ok := custom[seq]; ok {
			fn(&r)
		}

		recs[i] = r
	}

	return recs
}

func getActivityPage(t *testing.T, mux http.Handler, path string) (api.MissionActivityPage, string) {
	t.Helper()

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: status=%d body=%s", path, w.Code, w.Body.String())
	}

	var page api.MissionActivityPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("GET %s: unmarshal: %v", path, err)
	}

	return page, w.Body.String()
}

func activityPath(id, query string) string {
	return "/v1/missions/" + id + "/activity" + query
}

func assertPageWindow(t *testing.T, label string, page api.MissionActivityPage, wantLen int, firstSeq, lastSeq, wantNext int64) {
	t.Helper()

	if len(page.Records) != wantLen {
		t.Fatalf("%s: len=%d, want %d", label, len(page.Records), wantLen)
	}

	if wantLen > 0 && (page.Records[0].Seq != firstSeq || page.Records[wantLen-1].Seq != lastSeq) {
		t.Fatalf("%s: seq range %d..%d, want %d..%d", label, page.Records[0].Seq, page.Records[wantLen-1].Seq, firstSeq, lastSeq)
	}

	if page.NextAfter != wantNext {
		t.Fatalf("%s: next_after=%d, want %d", label, page.NextAfter, wantNext)
	}
}

func assertHasMoreBefore(t *testing.T, label string, page api.MissionActivityPage, raw string, want bool) {
	t.Helper()

	if page.HasMoreBefore == nil || *page.HasMoreBefore != want {
		t.Fatalf("%s: has_more_before=%v, want %v", label, page.HasMoreBefore, want)
	}

	if !want && !strings.Contains(raw, `"has_more_before":false`) {
		t.Fatalf("%s: expected explicit has_more_before=false in JSON, got %s", label, raw)
	}
}

func TestGetTailAndBeforePages(t *testing.T) {
	t.Parallel()

	t.Run("tail on large file with large record and torn line", func(t *testing.T) {
		t.Parallel()
		testTailLargeFile(t)
	})

	t.Run("tail when file fits in window serializes explicit false", func(t *testing.T) {
		t.Parallel()
		testTailFitsWindow(t)
	})

	t.Run("before paging to start and seq 1", func(t *testing.T) {
		t.Parallel()
		testBeforePaging(t)
	})

	t.Run("legacy forward and filtered responses omit has_more_before", func(t *testing.T) {
		t.Parallel()
		testLegacyOmitsHasMoreBefore(t)
	})

	t.Run("invalid and conflicting query parameters return 400", func(t *testing.T) {
		t.Parallel()
		testInvalidParams(t)
	})

	t.Run("known mission without activity file returns empty tail page", func(t *testing.T) {
		t.Parallel()
		testEmptyMissionTail(t)
	})

	t.Run("expedition tail folds state and falls back when tail is state-neutral", func(t *testing.T) {
		t.Parallel()
		testExpeditionTailState(t)
	})
}

func testTailLargeFile(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	largeText := strings.Repeat("L", 96<<10)
	recs := makeActivityRecords(mission, 1200, map[int64]func(*api.MissionActivity){
		1150: func(r *api.MissionActivity) { r.Text = &api.ClippedText{Text: largeText} },
	})
	seedActivityFile(t, store, mission, recs, `{"seq":1201,"kind":"prompt`)

	mux := serve(New(store, Options{}))
	page, raw := getActivityPage(t, mux, activityPath(mission, "?tail=200"))

	assertPageWindow(t, "tail=200", page, 200, 1001, 1200, 1200)
	assertHasMoreBefore(t, "tail=200", page, raw, true)

	if page.Records[149].Text == nil || page.Records[149].Text.Text != largeText {
		t.Fatalf("large record at seq 1150 corrupted")
	}

	clamped, clampedRaw := getActivityPage(t, mux, activityPath(mission, "?tail=9999&kind=all"))
	assertPageWindow(t, "clamped tail", clamped, MaxLimit, 701, 1200, 1200)
	assertHasMoreBefore(t, "clamped tail", clamped, clampedRaw, true)
}

func testTailFitsWindow(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	seedActivityFile(t, store, mission, makeActivityRecords(mission, 50, nil), "")
	mux := serve(New(store, Options{}))

	page, raw := getActivityPage(t, mux, activityPath(mission, "?tail=200"))
	assertPageWindow(t, "small tail", page, 50, 1, 50, 50)
	assertHasMoreBefore(t, "small tail", page, raw, false)
}

func testBeforePaging(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	seedActivityFile(t, store, mission, makeActivityRecords(mission, 500, nil), "")
	mux := serve(New(store, Options{}))

	mid, midRaw := getActivityPage(t, mux, activityPath(mission, "?before=401&limit=200"))
	assertPageWindow(t, "before middle", mid, 200, 201, 400, 400)
	assertHasMoreBefore(t, "before middle", mid, midRaw, true)

	start, rawStart := getActivityPage(t, mux, activityPath(mission, "?before=201&limit=200"))
	assertPageWindow(t, "before start", start, 200, 1, 200, 200)
	assertHasMoreBefore(t, "before start", start, rawStart, false)

	empty, rawEmpty := getActivityPage(t, mux, activityPath(mission, "?before=1&limit=200"))
	assertPageWindow(t, "before=1", empty, 0, 0, 0, 0)
	assertHasMoreBefore(t, "before=1", empty, rawEmpty, false)

	if !strings.Contains(rawEmpty, `"records":[]`) {
		t.Fatalf("before=1 JSON = %s", rawEmpty)
	}
}

func testLegacyOmitsHasMoreBefore(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	seedActivityFile(t, store, mission, makeActivityRecords(mission, 500, nil), "")
	mux := serve(New(store, Options{}))

	page, raw := getActivityPage(t, mux, activityPath(mission, "?after=0&limit=200"))
	assertPageWindow(t, "legacy page", page, 200, 1, 200, 200)

	if page.HasMoreBefore != nil || strings.Contains(raw, "has_more_before") {
		t.Fatalf("legacy response must omit has_more_before, got %s", raw)
	}

	filtered, rawFiltered := getActivityPage(t, mux, activityPath(mission, "?q=prompt-1"))
	if !filtered.Filtered || filtered.HasMoreBefore != nil || strings.Contains(rawFiltered, "has_more_before") {
		t.Fatalf("filtered response must omit has_more_before, got %s", rawFiltered)
	}
}

func testInvalidParams(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	seedActivityFile(t, store, mission, makeActivityRecords(mission, 10, nil), "")
	mux := serve(New(store, Options{}))

	badQueries := []string{
		"?tail=0",
		"?tail=-5",
		"?tail=abc",
		"?before=0",
		"?before=-3",
		"?before=abc",
		"?tail=10&after=0",
		"?tail=10&before=5",
		"?after=0&before=5",
		"?after=1&before=5",
		"?tail=10&q=foo",
		"?before=10&q=foo",
		"?tail=10&kind=tools",
		"?before=10&kind=chat",
	}

	for _, q := range badQueries {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, activityPath(mission, q), nil))

		if w.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: status=%d, want 400 (body=%s)", q, w.Code, w.Body.String())
		}
	}
}

func testEmptyMissionTail(t *testing.T) {
	t.Helper()

	m := agentmission.NewMissions()
	queued(t, m)
	mux := serve(New(activitylog.New(t.TempDir()), Options{Missions: m}))

	page, raw := getActivityPage(t, mux, activityPath(mission, "?tail=200"))
	assertPageWindow(t, "empty mission tail", page, 0, 0, 0, 0)
	assertHasMoreBefore(t, "empty mission tail", page, raw, false)

	if !strings.Contains(raw, `"records":[]`) {
		t.Fatalf("empty mission tail JSON = %s", raw)
	}
}

func testExpeditionTailState(t *testing.T) {
	t.Helper()

	store := activitylog.New(t.TempDir())
	base := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	recs := makeActivityRecords(mission, 300, map[int64]func(*api.MissionActivity){
		300: func(r *api.MissionActivity) { r.Kind = api.ActivityTurnEnd },
	})
	seedActivityFile(t, store, mission, recs, "")

	ended := false
	endAt := base.Add(time.Hour)
	mux := serve(New(store, Options{
		Missions: agentmission.NewMissions(),
		Ended:    func(string) (time.Time, bool) { return endAt, ended },
	}))

	tailPage, tailRaw := getActivityPage(t, mux, activityPath(mission, "?tail=50"))
	assertPageWindow(t, "expedition tail", tailPage, 50, 251, 300, 300)
	assertHasMoreBefore(t, "expedition tail", tailPage, tailRaw, true)

	if tailPage.State != activity.ActivityAwaitingPrompt || tailPage.Since == nil || !tailPage.Since.Equal(recs[299].At) {
		t.Fatalf("expedition tail state = (%q, %v), want awaiting_prompt at %v", tailPage.State, tailPage.Since, recs[299].At)
	}

	beforePage, beforeRaw := getActivityPage(t, mux, activityPath(mission, "?before=100&limit=50"))
	assertPageWindow(t, "expedition before", beforePage, 50, 50, 99, 99)
	assertHasMoreBefore(t, "expedition before", beforePage, beforeRaw, true)

	if beforePage.State != activity.ActivityAwaitingPrompt {
		t.Fatalf("expedition before state = %q, want awaiting_prompt from latest tail", beforePage.State)
	}

	ended = true

	endedPage, _ := getActivityPage(t, mux, activityPath(mission, "?tail=50"))
	if endedPage.State != activity.ActivityEnded || endedPage.Since == nil || !endedPage.Since.Equal(endAt) {
		t.Fatalf("ended expedition tail state = (%q, %v), want ended at %v", endedPage.State, endedPage.Since, endAt)
	}

	testExpeditionNeutralTailFallback(t, store)
}

func testExpeditionNeutralTailFallback(t *testing.T, store *activitylog.Store) {
	t.Helper()

	const neutralID = "01M9Y214G4DYDY9KYJTMN4E51E"

	neutralRecs := makeActivityRecords(neutralID, 260, nil)
	for i := 1; i < len(neutralRecs); i++ {
		neutralRecs[i].Kind = api.ActivityNotification
	}

	seedActivityFile(t, store, neutralID, neutralRecs, "")

	neutralMux := serve(New(store, Options{Missions: agentmission.NewMissions()}))
	neutralPage, neutralRaw := getActivityPage(t, neutralMux, activityPath(neutralID, "?tail=50"))
	assertHasMoreBefore(t, "state-neutral tail fallback", neutralPage, neutralRaw, true)

	if neutralPage.State != activity.ActivityWorking {
		t.Fatalf("state-neutral tail fallback state = %q, want working", neutralPage.State)
	}
}
