package reviewchanges_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/reviewchanges"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	ownerWords  = "OWNER_WORDS_STAY_IN_THE_HUB"
	testPath    = "internal/a.go"
	testSHA     = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// fakeAgent is what the hub can do to a mission's agent.
type fakeAgent struct {
	mu       sync.Mutex
	typed    []string
	reopened []string
	stopped  []string
	finished []string
	err      error
	holder   string        // the mission that works in the folder of an ended one
	hold     chan struct{} // when set, SendInput waits for it
	pending  bool          // Stop is asked for, and the machine has not answered yet
	unsure   bool          // Rex does not close the pane that Stop is for
}

// FolderHolder is who keeps the agent of an ended mission from starting.
func (f *fakeAgent) FolderHolder(string) (agentmission.Holder, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return agentmission.Holder{MissionID: f.holder}, f.holder != ""
}

func (f *fakeAgent) heldBy(missionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.holder = missionID
}

func (f *fakeAgent) SendInput(_ context.Context, id string, req api.SendMissionInputRequest) (api.SendMissionInputResponse, error) {
	if f.hold != nil {
		<-f.hold
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return api.SendMissionInputResponse{}, f.err
	}

	f.typed = append(f.typed, req.Text)

	return api.SendMissionInputResponse{MissionID: id, Sent: true}, nil
}

func (f *fakeAgent) Reopen(_ context.Context, id string, req api.ReopenMissionRequest) (api.MissionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return api.MissionView{}, f.err
	}

	if f.holder != "" && !req.ShareFolder {
		return api.MissionView{}, &agentmission.FolderHeldError{MissionID: f.holder}
	}

	f.reopened = append(f.reopened, req.Prompt)

	return api.MissionView{MissionID: id}, nil
}

func (f *fakeAgent) Stop(ctx context.Context, id string) (api.MissionView, error) {
	return f.recordEnd(ctx, id, &f.stopped, agentmission.MissionStatusStopped, "stop")
}

func (f *fakeAgent) Finish(ctx context.Context, id string) (api.MissionView, error) {
	return f.recordEnd(ctx, id, &f.finished, agentmission.MissionStatusFinished, "finish")
}

func (f *fakeAgent) recordEnd(ctx context.Context, id string, dst *[]string, terminalStatus, verb string) (api.MissionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return api.MissionView{}, err
	}

	if _, bounded := ctx.Deadline(); !bounded {
		return api.MissionView{}, fmt.Errorf("the %s may take for ever", verb)
	}

	if f.err != nil {
		return api.MissionView{}, f.err
	}

	*dst = append(*dst, id)

	status := terminalStatus
	if f.pending {
		status = agentmission.MissionStatusRunning
	}

	return api.MissionView{MissionID: id, Status: status, EndUnconfirmed: f.unsure}, nil
}

func (f *fakeAgent) finishedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.finished)
}

func (f *fakeAgent) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.err = err
}

func (f *fakeAgent) calls() (typed, reopened, stopped []string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.typed), slices.Clone(f.reopened), slices.Clone(f.stopped)
}

// slowBus calls beforeOutcome, when there is one, before it writes how a delivery went.
type slowBus struct {
	*bus.Bus

	mu            sync.Mutex
	beforeOutcome func()
}

func (b *slowBus) Publish(ctx context.Context, e eventlog.Envelope) error {
	b.mu.Lock()
	before := b.beforeOutcome
	b.mu.Unlock()

	if before != nil && (e.Type == review.EventReviewDelivered || e.Type == review.EventReviewDeliveryFailed) {
		before()
	}

	return b.Bus.Publish(ctx, e)
}

type fixture struct {
	t        *testing.T
	dir      string
	bus      *slowBus
	missions *agentmission.Missions
	reviews  *review.Reviews
	agent    *fakeAgent
	handler  *reviewchanges.Handler
	mux      *http.ServeMux
	mission  string
}

// newFixture wires the slice over a real log in dir and starts one mission.
func newFixture(t *testing.T, dir string, agent *fakeAgent) *fixture {
	t.Helper()

	store, err := eventlog.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	b := &slowBus{Bus: bus.New(store, slog.New(slog.DiscardHandler))}
	f := &fixture{t: t, dir: dir, bus: b, missions: agentmission.NewMissions(), reviews: review.NewReviews(), agent: agent, mux: http.NewServeMux()}

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return f.missions.Apply(e) })
	b.Subscribe("agents.reviews", func(_ context.Context, e eventlog.Envelope) error { return f.reviews.Apply(e) })

	f.handler = reviewchanges.New(reviewchanges.Options{Bus: b, Missions: f.missions, Reviews: f.reviews, Agent: agent})
	b.React("agents.reviewchanges", f.handler.HandleEvent, review.EventReviewFinished)

	t.Cleanup(func() {
		f.handler.Close()
		_ = store.Close()
	})

	f.mux.HandleFunc("GET /v1/missions/{id}/reviews", f.handler.HandleList)
	f.mux.HandleFunc("PUT /v1/missions/{id}/review/comments/{cid}", f.handler.HandlePutComment)
	f.mux.HandleFunc("DELETE /v1/missions/{id}/review/comments/{cid}", f.handler.HandleRemoveComment)
	f.mux.HandleFunc("POST /v1/missions/{id}/review/finish", f.handler.HandleFinish)
	f.mux.HandleFunc("POST /v1/reviews/{rid}/deliver", f.handler.HandleDeliver)
	f.mux.HandleFunc("GET /v1/reviews/{rid}", f.handler.HandleShow)

	if err := store.ReplayAll(func(e eventlog.Envelope) error {
		b.Replay(context.Background(), e)

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	return f
}

func (f *fixture) publish(eventType string, data any) {
	f.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		f.t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := f.bus.Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: eventType, At: now, Project: testProject, Subject: "mission/" + f.mission, Rev: 1, Data: raw,
	}); err != nil {
		f.t.Fatal(err)
	}
}

// running starts a mission; without a handle it is a session with no pane.
func (f *fixture) running(handle map[string]string) {
	f.t.Helper()

	f.mission = eventlog.NewID(time.Now())
	f.publish(agentmission.EventMissionQueued, agentmission.QueuedData{MissionID: f.mission, Project: testProject, Profile: "claude", RuntimeKind: rex.RuntimeKindRex})
	f.publish(agentmission.EventMissionRunning, agentmission.RunningData{MissionID: f.mission, RuntimeKind: rex.RuntimeKindRex, Handle: handle})
}

func newRunning(t *testing.T) *fixture {
	t.Helper()

	f := newFixture(t, t.TempDir(), &fakeAgent{})
	f.running(map[string]string{"rex_session": "s1", "rex_block": "b1"})

	return f
}

func (f *fixture) do(method, path string, in any, want int, out any) {
	f.t.Helper()

	var body string

	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			f.t.Fatal(err)
		}

		body = string(raw)
	}

	req := httptest.NewRequestWithContext(f.t.Context(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)

	if rec.Code != want {
		f.t.Fatalf("%s %s = %d (%s), want %d", method, path, rec.Code, strings.TrimSpace(rec.Body.String()), want)
	}

	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			f.t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body.String())
		}
	}
}

func (f *fixture) list() api.MissionReviewsResponse {
	f.t.Helper()

	var resp api.MissionReviewsResponse

	f.do(http.MethodGet, "/v1/missions/"+f.mission+"/reviews", nil, http.StatusOK, &resp)

	return resp
}

func (f *fixture) commentPath(cid string) string {
	return "/v1/missions/" + f.mission + "/review/comments/" + cid
}

func comment(revision int, text string) api.PutReviewCommentRequest {
	return api.PutReviewCommentRequest{
		Revision: revision, Path: testPath, Side: "new", StartLine: 12, EndLine: 14, SHA256: testSHA, Quote: "func A() {}", Text: text,
	}
}

// put saves a comment against the current revision and returns its id.
func (f *fixture) put(text string) string {
	f.t.Helper()

	cid := eventlog.NewID(time.Now())
	f.do(http.MethodPut, f.commentPath(cid), comment(f.list().Revision, text), http.StatusOK, nil)

	return cid
}

func (f *fixture) finish(req api.FinishReviewRequest) api.FinishReviewResponse {
	f.t.Helper()

	var resp api.FinishReviewResponse

	req.Revision = f.list().Revision
	f.do(http.MethodPost, "/v1/missions/"+f.mission+"/review/finish", req, http.StatusOK, &resp)

	return resp
}

// settled waits until the review's delivery is want.
func (f *fixture) settled(rid, want string) api.MissionReview {
	f.t.Helper()

	var got api.MissionReview

	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		got = api.MissionReview{}
		f.do(http.MethodGet, "/v1/reviews/"+rid, nil, http.StatusOK, &got)

		if got.Delivery == want {
			return got
		}

		time.Sleep(5 * time.Millisecond)
	}

	f.t.Fatalf("delivery = %q (%s), want %q", got.Delivery, got.DeliveryReason, want)

	return got
}

func reviewLine(rid, mission string) string {
	return fmt.Sprintf("AgentInk review %s of mission %s: changes requested. Read it with: agentink-cli review show %s", rid, mission, rid)
}

// The whole round: comments are written, changed and taken back, the review is
// sent back, and the agent hears one line that quotes nothing of it.
func TestReview_ChangesReachTheAgentAsOneLine(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	first, second := f.put("one "+ownerWords), f.put("two")
	f.do(http.MethodPut, f.commentPath(first), comment(2, "edited "+ownerWords), http.StatusOK, nil)
	f.do(http.MethodDelete, f.commentPath(second)+"?revision=3", nil, http.StatusOK, nil)

	open := f.list().Open
	if open == nil || len(open.Comments) != 1 || open.Comments[0].ID != first || open.Comments[0].Text != "edited "+ownerWords {
		t.Fatalf("open review = %+v, want the one edited comment", open)
	}

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "note " + ownerWords})
	got := f.settled(done.Review.ID, "sent")

	typed, reopened, stopped := f.agent.calls()
	if !slices.Equal(typed, []string{reviewLine(open.ID, f.mission)}) || len(reopened)+len(stopped) != 0 {
		t.Fatalf("agent heard %q, reopened %q, stopped %q", typed, reopened, stopped)
	}

	if got.ID != open.ID || got.DeliveredBy != "input" || got.DeliveredAt == nil || got.Note != "note "+ownerWords || len(got.Comments) != 1 {
		t.Errorf("finished review = %+v", got)
	}
}

func TestReview_TheNextCommentOpensAnother(t *testing.T) {
	t.Parallel()

	f := newRunning(t)

	if got := f.list(); got.Open != nil || got.Revision != 0 || got.Finished == nil {
		t.Fatalf("before any comment: %+v, want no open review, revision 0 and an empty list", got)
	}

	f.put("one")
	first := f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept}).Review

	if after := f.list(); after.Open != nil || len(after.Finished) != 1 {
		t.Errorf("after the round: %+v, want one finished review and none open", after)
	}

	f.put("two")

	if next := f.list().Open; next == nil || next.ID == first.ID {
		t.Errorf("next review = %+v, want a new one", next)
	}
}

func TestReview_StaleRevisionIsRefused(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	cid := f.put("one")

	f.do(http.MethodPut, f.commentPath(cid), comment(0, "from an old tab"), http.StatusConflict, nil)
	f.do(http.MethodDelete, f.commentPath(cid)+"?revision=0", nil, http.StatusConflict, nil)
	f.do(http.MethodDelete, f.commentPath(cid), nil, http.StatusBadRequest, nil)
	f.do(http.MethodPost, "/v1/missions/"+f.mission+"/review/finish", api.FinishReviewRequest{Verdict: review.ReviewAccept}, http.StatusConflict, nil)

	if open := f.list().Open; open == nil || open.Comments[0].Text != "one" {
		t.Errorf("open review = %+v, want it unchanged", open)
	}
}

func TestReview_RefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	cid := eventlog.NewID(time.Now())

	for name, change := range map[string]func(*api.PutReviewCommentRequest){
		"no text":           func(r *api.PutReviewCommentRequest) { r.Text = " \n" },
		"long text":         func(r *api.PutReviewCommentRequest) { r.Text = strings.Repeat("ż", 4001) },
		"long quote":        func(r *api.PutReviewCommentRequest) { r.Quote = strings.Repeat("ż", 401) },
		"no path":           func(r *api.PutReviewCommentRequest) { r.Path = "" },
		"path outside":      func(r *api.PutReviewCommentRequest) { r.Path = "../a.go" },
		"the root":          func(r *api.PutReviewCommentRequest) { r.Path = "." },
		"absolute path":     func(r *api.PutReviewCommentRequest) { r.Path = "/etc/passwd" },
		"unknown side":      func(r *api.PutReviewCommentRequest) { r.Side = "left" },
		"no line":           func(r *api.PutReviewCommentRequest) { r.StartLine = 0 },
		"end before start":  func(r *api.PutReviewCommentRequest) { r.EndLine = 11 },
		"no sha256":         func(r *api.PutReviewCommentRequest) { r.SHA256 = "abc" },
		"sha256 in capital": func(r *api.PutReviewCommentRequest) { r.SHA256 = strings.ToUpper(testSHA) },
	} {
		req := comment(0, "fine")
		change(&req)
		t.Log(name)
		f.do(http.MethodPut, f.commentPath(cid), req, http.StatusBadRequest, nil)
	}

	longest := comment(0, strings.Repeat("ż", 4000))
	longest.Quote = strings.Repeat("ż", 400)
	f.do(http.MethodPut, f.commentPath(cid), longest, http.StatusOK, nil)

	f.do(http.MethodPut, f.commentPath("not-an-id"), comment(1, "fine"), http.StatusBadRequest, nil)
	f.do(http.MethodDelete, f.commentPath(eventlog.NewID(time.Now()))+"?revision=1", nil, http.StatusNotFound, nil)

	finish := "/v1/missions/" + f.mission + "/review/finish"
	f.do(http.MethodPost, finish, api.FinishReviewRequest{Revision: 1, Verdict: "maybe"}, http.StatusBadRequest, nil)
	f.do(http.MethodPost, finish, api.FinishReviewRequest{Revision: 1, Verdict: review.ReviewChanges, Note: strings.Repeat("ż", 8001)}, http.StatusBadRequest, nil)
	f.do(http.MethodPost, finish, api.FinishReviewRequest{Revision: 1, Verdict: review.ReviewChanges, Close: true}, http.StatusBadRequest, nil)

	unknown := "/v1/missions/" + eventlog.NewID(time.Now())
	f.do(http.MethodGet, unknown+"/reviews", nil, http.StatusNotFound, nil)
	f.do(http.MethodPut, unknown+"/review/comments/"+cid, comment(0, "fine"), http.StatusNotFound, nil)
	f.do(http.MethodPost, unknown+"/review/finish", api.FinishReviewRequest{Verdict: review.ReviewAccept}, http.StatusNotFound, nil)
	f.do(http.MethodGet, "/v1/reviews/"+eventlog.NewID(time.Now()), nil, http.StatusNotFound, nil)
}

func TestReview_KeepsTwoHundredComments(t *testing.T) {
	t.Parallel()

	f := newRunning(t)

	var last string

	for i := range 200 {
		last = eventlog.NewID(time.Now())
		f.do(http.MethodPut, f.commentPath(last), comment(i, "x"), http.StatusOK, nil)
	}

	f.do(http.MethodPut, f.commentPath(eventlog.NewID(time.Now())), comment(200, "one too many"), http.StatusBadRequest, nil)
	f.do(http.MethodPut, f.commentPath(last), comment(200, "an edit is no new comment"), http.StatusOK, nil)
}

// Changes with nothing said are refused; an acceptance needs no words.
func TestReview_ChangesNeedWords(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	finish := "/v1/missions/" + f.mission + "/review/finish"

	f.do(http.MethodPost, finish, api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "  "}, http.StatusBadRequest, nil)

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "only a note"})
	f.settled(done.Review.ID, "sent")
}

func TestReview_AcceptSendsNothing(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.put("nice")

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Note: "thanks"})
	if done.Closed || done.Review.Delivery != "" || done.Review.Verdict != review.ReviewAccept || len(done.Review.Comments) != 1 {
		t.Errorf("accepted = %+v", done)
	}

	f.do(http.MethodPost, "/v1/reviews/"+done.Review.ID+"/deliver", nil, http.StatusConflict, nil)

	done = f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if !done.Closed || done.CloseError != "" {
		t.Errorf("accepted with close = %+v, want the mission stopped", done)
	}

	f.publish(agentmission.EventMissionStopped, agentmission.StoppedData{MissionID: f.mission})

	if done = f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true}); done.Closed || done.CloseError != "" {
		t.Errorf("accepted an ended mission = %+v, want nothing to close", done)
	}

	f.handler.Close()

	typed, reopened, stopped := f.agent.calls()

	finished := f.agent.finishedCalls()
	if len(typed)+len(reopened)+len(stopped) != 0 || !slices.Equal(finished, []string{f.mission}) {
		t.Errorf("agent heard %q, reopened %q, stopped %q, finished %q, want one finish", typed, reopened, stopped, finished)
	}
}

// The page that asked may be gone before the agent has stopped.
func TestReview_AcceptClosesForAPageThatIsGone(t *testing.T) {
	t.Parallel()

	f := newRunning(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	f.bus.Subscribe("test.leave", func(_ context.Context, e eventlog.Envelope) error {
		if e.Type == review.EventReviewFinished {
			cancel()
		}

		return nil
	})

	done, err := f.handler.Finish(ctx, reviewchanges.Finish{
		MissionID: f.mission, FinishReviewRequest: api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true},
	})
	if err != nil || !done.Closed {
		t.Errorf("accepted = %+v, %v, want the mission stopped", done, err)
	}
}

// The review stands though the mission could not be stopped.
func TestReview_AcceptSaysWhyTheMissionIsStillOpen(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.agent.fail(errors.New("rex did not answer"))

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if done.Closed || done.CloseError != "rex did not answer" || done.Review.Status != "finished" {
		t.Errorf("accepted = %+v", done)
	}
}

// A machine that has not answered may still have its agent at work.
func TestReview_AcceptSaysThatTheMachineHasNotAnswered(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.agent.pending = true

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if done.Closed || done.CloseError == "" {
		t.Errorf("accepted = %+v, want it to say that the mission is not closed yet", done)
	}
}

// The mission has ended, but Rex did not close its window.
func TestReview_AcceptSaysThatTheAgentMayStillRun(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.agent.unsure = true

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if done.Closed || !strings.Contains(done.CloseError, "did not confirm") {
		t.Errorf("accepted = %+v, want it to say that the agent may still run", done)
	}
}

func TestReview_EndedMissionIsReopened(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.publish(agentmission.EventMissionFinished, agentmission.FinishedData{MissionID: f.mission})
	f.put("one more thing")

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges})
	got := f.settled(done.Review.ID, "sent")

	typed, reopened, _ := f.agent.calls()
	if got.DeliveredBy != "reopen" || len(typed) != 0 || !slices.Equal(reopened, []string{reviewLine(got.ID, f.mission)}) {
		t.Errorf("delivered by %q: typed %q, reopened %q", got.DeliveredBy, typed, reopened)
	}
}

// The agent of an ended mission does not start where another one works, until the
// owner says that it may.
func TestReview_HeldFolderNamesItsHolder(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.publish(agentmission.EventMissionFinished, agentmission.FinishedData{MissionID: f.mission})
	f.agent.heldBy("HOLDER")

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	deliver := "/v1/reviews/" + done.Review.ID + "/deliver"

	for _, body := range []any{nil, api.DeliverReviewRequest{}} {
		got := f.settled(done.Review.ID, "failed")
		if got.DeliveryHeldBy != "HOLDER" || got.DeliveredBy != "reopen" || got.DeliveryReason == "" {
			t.Fatalf("failed = %+v, want it to name the holder", got)
		}

		f.do(http.MethodPost, deliver, body, http.StatusAccepted, nil)
	}

	f.settled(done.Review.ID, "failed")
	f.do(http.MethodPost, deliver, "not an object", http.StatusBadRequest, nil)
	f.do(http.MethodPost, deliver, api.DeliverReviewRequest{ShareFolder: true}, http.StatusAccepted, nil)

	if got := f.settled(done.Review.ID, "sent"); got.DeliveryHeldBy != "" {
		t.Errorf("sent = %+v, want no holder left", got)
	}

	if _, reopened, _ := f.agent.calls(); len(reopened) != 1 {
		t.Errorf("reopened %q, want once", reopened)
	}
}

// Who is in the way is said as it is now, not as it was when the agent did not start.
func TestReview_HolderIsTheOneOfNow(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.publish(agentmission.EventMissionFinished, agentmission.FinishedData{MissionID: f.mission})
	f.agent.heldBy("HOLDER")

	rid := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"}).Review.ID
	f.settled(rid, "failed")

	for _, holder := range []string{"NEXT", ""} {
		f.agent.heldBy(holder)

		for from, got := range map[string]api.MissionReview{"the review": f.settled(rid, "failed"), "the list": f.list().Finished[0]} {
			if got.DeliveryHeldBy != holder || strings.Contains(got.DeliveryReason, "HOLDER") || (holder != "") != strings.HasSuffix(got.DeliveryReason, "folder: NEXT") {
				t.Errorf("%s with holder %q = %q, %q", from, holder, got.DeliveryHeldBy, got.DeliveryReason)
			}
		}
	}

	// Another reason stays, whoever works there.
	f.agent.fail(errors.New("rex did not answer"))
	f.do(http.MethodPost, "/v1/reviews/"+rid+"/deliver", nil, http.StatusAccepted, nil)
	f.settled(rid, "failed")
	f.agent.heldBy("LATER")

	if got := f.settled(rid, "failed"); got.DeliveryHeldBy != "" || got.DeliveryReason != "rex did not answer" {
		t.Errorf("failed for another reason = %+v", got)
	}
}

// Nobody reads how the last attempt went while the outcome of the next one is written.
func TestReview_OutcomeIsNotTheOneBefore(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.agent.fail(errors.New("first"))

	rid := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"}).Review.ID
	f.settled(rid, "failed")
	f.agent.fail(errors.New("second"))

	writing, goOn := make(chan struct{}), make(chan struct{})

	f.bus.mu.Lock()
	f.bus.beforeOutcome = func() {
		close(writing)
		<-goOn
	}
	f.bus.mu.Unlock()

	f.do(http.MethodPost, "/v1/reviews/"+rid+"/deliver", nil, http.StatusAccepted, nil)
	<-writing

	read := make(chan api.MissionReview, 2)

	go func() {
		rev, _ := f.handler.Show(rid)
		read <- rev
	}()

	go func() {
		list, _ := f.handler.List(f.mission)
		read <- list.Finished[0]
	}()

	time.Sleep(50 * time.Millisecond) // time enough to read the wrong one
	close(goOn)

	for range 2 {
		if got := <-read; got.Delivery != "failed" || got.DeliveryReason != "second" {
			t.Errorf("read while the outcome is written = %q, %q, want the second failure", got.Delivery, got.DeliveryReason)
		}
	}
}

// A failed delivery is tried again only when the owner says so.
func TestReview_FailedDeliveryWaitsForTheOwner(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.agent.fail(errors.New("rex said token=abcdefgh12345678"))

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	got := f.settled(done.Review.ID, "failed")

	if got.DeliveredBy != "input" || !strings.HasPrefix(got.DeliveryReason, "rex said ") || strings.Contains(got.DeliveryReason, "abcdefgh") {
		t.Errorf("failed = %+v, want the reason without the secret", got)
	}

	f.agent.fail(nil)
	f.do(http.MethodPost, "/v1/reviews/"+got.ID+"/deliver", nil, http.StatusAccepted, nil)

	if got = f.settled(got.ID, "sent"); got.DeliveryReason != "" {
		t.Errorf("sent = %+v, want no reason left", got)
	}

	f.do(http.MethodPost, "/v1/reviews/"+got.ID+"/deliver", nil, http.StatusConflict, nil)

	if typed, _, _ := f.agent.calls(); len(typed) != 1 {
		t.Errorf("agent heard %q, want one line", typed)
	}
}

func TestReview_OneDeliveryAtATime(t *testing.T) {
	t.Parallel()

	agent := &fakeAgent{hold: make(chan struct{})}
	f := newFixture(t, t.TempDir(), agent)
	f.running(map[string]string{"rex_session": "s1", "rex_block": "b1"})

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	if done.Review.Delivery != "sending" {
		t.Errorf("delivery = %q, want sending", done.Review.Delivery)
	}

	f.do(http.MethodPost, "/v1/reviews/"+done.Review.ID+"/deliver", nil, http.StatusConflict, nil)
	close(agent.hold)
	f.settled(done.Review.ID, "sent")
}

func TestReview_SessionWithoutPane(t *testing.T) {
	t.Parallel()

	f := newFixture(t, t.TempDir(), &fakeAgent{})
	f.running(nil)

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	got := f.settled(done.Review.ID, "failed")

	if typed, _, _ := f.agent.calls(); len(typed) != 0 || !strings.Contains(got.DeliveryReason, "agentink-cli review show "+got.ID) {
		t.Errorf("typed %q, reason %q, want the command to copy", typed, got.DeliveryReason)
	}
}

// What is typed into a pane with a question on it answers the question.
func TestReview_AgentThatWaitsForAPermission(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.publish(activity.EventMissionStateChanged, activity.MissionStateChangedData{MissionID: f.mission, State: activity.ActivityAwaitingPermission, Tool: "Bash", Since: time.Now()})

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	got := f.settled(done.Review.ID, "failed")

	if typed, _, _ := f.agent.calls(); len(typed) != 0 || !strings.Contains(got.DeliveryReason, "permission") || !strings.Contains(got.DeliveryReason, "agentink-cli review show "+got.ID) {
		t.Errorf("typed %q, reason %q, want nothing typed over the question and the command to copy", typed, got.DeliveryReason)
	}

	f.publish(activity.EventMissionStateChanged, activity.MissionStateChangedData{MissionID: f.mission, State: activity.ActivityWorking, Since: time.Now()})
	f.do(http.MethodPost, "/v1/reviews/"+got.ID+"/deliver", nil, http.StatusAccepted, nil)
	f.settled(got.ID, "sent")
}

// An agent on another machine cannot ask this hub for the review.
func TestReview_MissionOnAnotherMachine(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]bool{"running": false, "ended": true} {
		f := newFixture(t, t.TempDir(), &fakeAgent{})
		f.mission = eventlog.NewID(time.Now())
		f.publish(agentmission.EventMissionQueued, agentmission.QueuedData{MissionID: f.mission, Project: testProject, Profile: "claude", RuntimeKind: rex.RuntimeKindRex, Host: "mini"})
		f.publish(agentmission.EventMissionRunning, agentmission.RunningData{MissionID: f.mission, RuntimeKind: rex.RuntimeKindRex})

		if end {
			f.publish(agentmission.EventMissionFinished, agentmission.FinishedData{MissionID: f.mission})
		}

		done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
		got := f.settled(done.Review.ID, "failed")

		if typed, reopened, _ := f.agent.calls(); len(typed)+len(reopened) != 0 || !strings.Contains(got.DeliveryReason, "another machine") {
			t.Errorf("%s: typed %q, reopened %q, reason %q", name, typed, reopened, got.DeliveryReason)
		}
	}
}

// A hub that stopped before the delivery sends nothing when it starts: the
// review shows as not sent until the owner sends it.
func TestReview_NothingIsSentAtStartUp(t *testing.T) {
	t.Parallel()

	f := newRunning(t)
	f.put("one")
	f.handler.Close()

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges})
	if done.Review.Delivery != "not_sent" {
		t.Fatalf("delivery with the worker closed = %q, want not_sent", done.Review.Delivery)
	}

	again := newFixture(t, f.dir, &fakeAgent{})
	again.mission = f.mission

	before, after := f.list(), again.list()
	if before.Revision != after.Revision || len(after.Finished) != 1 || after.Finished[0].Delivery != "not_sent" || len(after.Finished[0].Comments) != 1 {
		t.Fatalf("after a restart: %+v, want %+v", after, before)
	}

	again.do(http.MethodPost, "/v1/reviews/"+done.Review.ID+"/deliver", nil, http.StatusAccepted, nil)
	again.settled(done.Review.ID, "sent")

	if typed, _, _ := again.agent.calls(); len(typed) != 1 {
		t.Errorf("agent heard %q, want one line", typed)
	}
}

func TestReview_EventsKeepToTheContract(t *testing.T) {
	t.Parallel()

	f := newRunning(t)

	var (
		mu   sync.Mutex
		seen = map[string]bool{}
	)

	f.bus.React("test.contract", func(_ context.Context, e eventlog.Envelope) error {
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}

		if err := contracts.Validate(contracts.Event, raw); err != nil {
			t.Errorf("%s: %v", e.Type, err)
		}

		mu.Lock()
		defer mu.Unlock()

		seen[e.Type] = true

		return nil
	})

	cid := f.put("one")
	f.do(http.MethodDelete, f.commentPath(cid)+"?revision=1", nil, http.StatusOK, nil)
	f.agent.fail(errors.New("rex did not answer"))

	done := f.finish(api.FinishReviewRequest{Verdict: review.ReviewChanges, Note: "x"})
	f.settled(done.Review.ID, "failed")
	f.agent.fail(nil)
	f.do(http.MethodPost, "/v1/reviews/"+done.Review.ID+"/deliver", nil, http.StatusAccepted, nil)
	f.settled(done.Review.ID, "sent")
	f.handler.Close() // the last outcome has reached every reactor

	mu.Lock()
	defer mu.Unlock()

	for _, want := range []string{
		review.EventReviewCommentPut, review.EventReviewCommentRemoved, review.EventReviewFinished,
		review.EventReviewDelivered, review.EventReviewDeliveryFailed,
	} {
		if !seen[want] {
			t.Errorf("no %s among %v", want, seen)
		}
	}
}

func TestFinish_AcceptCallsMissionFinish(t *testing.T) {
	t.Parallel()

	// Local running mission: Review Accept with Close=true calls agent.Finish, not Stop.
	local := newRunning(t)

	done := local.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if !done.Closed || done.CloseError != "" {
		t.Fatalf("local accept+close = %+v, want Closed=true", done)
	}

	if _, _, stopped := local.agent.calls(); len(stopped) != 0 {
		t.Fatalf("local accept+close called Stop: %v", stopped)
	}

	if !slices.Equal(local.agent.finishedCalls(), []string{local.mission}) {
		t.Fatalf("local accept+close finished = %v, want [%s]", local.agent.finishedCalls(), local.mission)
	}

	// Remote host mission: Review Accept with Close=true keeps agent.Stop.
	remote := newFixture(t, t.TempDir(), &fakeAgent{})
	remote.mission = eventlog.NewID(time.Now())
	remote.publish(agentmission.EventMissionQueued, agentmission.QueuedData{
		MissionID: remote.mission, Project: testProject, Profile: "claude", RuntimeKind: rex.RuntimeKindRex, Host: "mini",
	})
	remote.publish(agentmission.EventMissionRunning, agentmission.RunningData{
		MissionID: remote.mission, RuntimeKind: rex.RuntimeKindRex,
	})

	doneRemote := remote.finish(api.FinishReviewRequest{Verdict: review.ReviewAccept, Close: true})
	if !doneRemote.Closed || doneRemote.CloseError != "" {
		t.Fatalf("remote accept+close = %+v, want Closed=true", doneRemote)
	}

	if _, _, stopped := remote.agent.calls(); !slices.Equal(stopped, []string{remote.mission}) {
		t.Fatalf("remote accept+close stopped = %v, want [%s]", stopped, remote.mission)
	}

	if len(remote.agent.finishedCalls()) != 0 {
		t.Fatalf("remote accept+close unexpectedly called Finish: %v", remote.agent.finishedCalls())
	}
}
