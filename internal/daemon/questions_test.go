package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentactivity "github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// macQuestion is a question that the Mac's own agent asked: no machine sees it.
const macQuestion = "01MA0000000000000000000099"

const (
	agentProgram = "claude"                // the program in an agent's pane
	restarted    = "the machine restarted" // why a mission whose program came back after a reboot failed
	programGone  = "the agent's program is gone"
	typedHello   = "block:m1 hello"
	statusAsked  = "asked"
)

// question is what `agentink-cli ask` sends from a mission's agent.
func questionOf(mission, round string) json.RawMessage {
	q := map[string]any{
		"kind": "decision", "title": "Which port?",
		"options": []map[string]string{{"key": "A", "label": "8090"}, {"key": "B", "label": "8091"}},
	}
	if mission != "" {
		q["mission_id"] = mission
	}

	if round != "" {
		q["round_id"] = round
	}

	raw, _ := json.Marshal(q)

	return raw
}

func ask(t *testing.T, c *client.Client, mission, round string) string {
	t.Helper()

	res, err := c.Ask(t.Context(), api.AskRequest{Project: project, Question: questionOf(mission, round)})
	must(t, err)

	if res.Status != statusAsked || res.Project != project || res.QuestionID == "" {
		t.Fatalf("asked %+v", res)
	}

	return res.QuestionID
}

// answerOf is what the owner confirmed in the Inbox.
func answerOf(id, words string) []byte {
	return fmt.Appendf(nil, `{"question_id":%q,"question_rev":1,"status":"confirmed","source":{"kind":"browser","actor":"owner"},`+
		`"fields":{"choice":{"kind":"choice","value":"A","confidence":1,"confirmed":true}},"words":%q,"confirmed_at":"2026-12-15T12:00:00.000Z"}`, id, words)
}

// answers sends the confirmed answers of one round to a mission's agent.
func (h *hub) answers(mission, round string, ids ...string) string {
	h.t.Helper()

	c := &hostpb.Answers{MissionId: mission, RoundId: round, BatchId: "b-" + round}
	for _, id := range ids {
		c.Answers = append(c.Answers, &hostpb.Answer{QuestionId: id, AnswerJson: answerOf(id, "A — "+id)})
	}

	return h.send(&hostpb.Command{Body: &hostpb.Command_Answers{Answers: c}})
}

// asked counts how many times the hub took each question.
func (h *hub) asked() map[string]int {
	out := map[string]int{}

	for _, p := range h.got() {
		var q struct {
			ID    string `json:"question_id"`
			Title string `json:"title"`
		}

		if json.Unmarshal([]byte(p), &q) == nil && q.ID != "" && q.Title != "" {
			out[q.ID]++
		}
	}

	return out
}

func statusOf(t *testing.T, c *client.Client, id string) string {
	t.Helper()

	q, err := c.Question(t.Context(), id)
	must(t, err)

	return q.Status
}

func notFound(err error) bool {
	var e *client.APIError

	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// TestHostQuestion_AskedOfflineArrivesOnce: `agentink-cli ask` on the machine takes its
// number from the daemon while the link is down, and the hub takes the question
// once when it is back, though the machine sends it twice.
func TestHostQuestion_AskedOfflineArrivesOnce(t *testing.T) {
	t.Parallel()

	h, m := vpsWith(t, &fakeRex{})
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	hub := h.cable.target()
	h.cable.plug("127.0.0.1:1")
	h.cable.cut()
	eventually(t, "the break", func() bool { return m.Status().Link != api.HostConnected })

	c := client.New(m.socket)
	id := ask(t, c, "m1", "r1")

	if got := statusOf(t, c, id); got != statusAsked {
		t.Fatalf("the machine says %q of its question", got)
	}

	settled()

	if n := h.asked()[id]; n != 0 {
		t.Fatalf("the hub took the question %d times without a link", n)
	}

	h.losing.Store(1) // the reply is lost: the machine sends the question again
	h.cable.plug(hub)
	m.waitLink(api.HostConnected)
	eventually(t, "the question at the hub", func() bool { return h.asked()[id] > 0 })
	eventually(t, "the spool empty", func() bool { return m.Status().WaitingItems == 0 })

	if n := h.asked()[id]; n != 1 {
		t.Fatalf("the hub took the question %d times", n)
	}
}

// TestHostQuestion_AskedByHandIsAnsweredOnTheMachine: a session opened by hand on
// the machine, of no mission, asks while the link is down. Its question is of the
// project its directory is in and reaches the hub once; the answer wakes nobody,
// and `agentink-cli answer` on the machine has it.
func TestHostQuestion_AskedByHandIsAnsweredOnTheMachine(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	hub := h.cable.target()
	h.cable.plug("127.0.0.1:1")
	h.cable.cut()
	eventually(t, "the break", func() bool { return m.Status().Link != api.HostConnected })

	c, ctx := client.New(m.socket), t.Context()

	res, err := c.Ask(ctx, api.AskRequest{Cwd: filepath.Join(rex.requests()[0].Cwd, "internal"), Question: questionOf("", "")})
	if err != nil || res.Project != project || res.Status != statusAsked {
		t.Fatalf("asked by hand: %+v, %v", res, err)
	}

	id := res.QuestionID

	h.losing.Store(1) // the reply is lost: the machine sends the question again
	h.cable.plug(hub)
	m.waitLink(api.HostConnected)
	eventually(t, "the spool empty", func() bool { return m.Status().WaitingItems == 0 })

	if n := h.asked()[id]; n != 1 {
		t.Fatalf("the hub took the question %d times", n)
	}

	h.wantEnd(h.answers("", "", id), ledger.StateDone)

	wait, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	if q, err := c.WaitQuestion(wait, id); err != nil || q.Status != "delivered" || len(q.Answer) == 0 {
		t.Fatalf("agentink-cli answer on the machine: %+v, %v", q, err)
	}

	if got := rex.typedInto("m1"); len(got) > 0 {
		t.Fatalf("an answer of no mission typed %v", got)
	}
}

// TestHost_SeesOnlyItsOwn: the machine's socket shows and takes back only the
// questions asked there, and only its own missions' agents ask; the answers of
// another's question are not taken.
func TestHost_SeesOnlyItsOwn(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	c, ctx := client.New(m.socket), t.Context()
	own := ask(t, c, "m1", "")

	if q, err := c.Question(ctx, own); err != nil || q.QuestionID != own || q.MissionID != "m1" {
		t.Fatalf("own question: %+v, %v", q, err)
	}

	if q, err := c.Question(ctx, macQuestion); !notFound(err) {
		t.Errorf("the Mac's question: %+v, %v", q, err)
	}

	if _, err := c.WithdrawQuestion(ctx, macQuestion, api.WithdrawQuestionRequest{Reason: "stale"}); !notFound(err) {
		t.Errorf("the Mac's question was taken back: %v", err)
	}

	if _, err := c.Ask(ctx, api.AskRequest{Project: project, Question: questionOf("m-of-the-mac", "")}); !notFound(err) {
		t.Errorf("a mission of another asked: %v", err)
	}

	// A question of no mission is of the project its session works in: outside any,
	// it is of none, and the machine says so at once.
	var e *client.APIError
	if _, err := c.Ask(ctx, api.AskRequest{Cwd: t.TempDir(), Question: questionOf("", "")}); !errors.As(err, &e) || e.Status != http.StatusBadRequest {
		t.Errorf("a question of no mission outside any project: %v", err)
	}

	for _, path := range []string{"/v1/inbox", "/v1/events?subject=question/" + macQuestion, "/v1/questions/" + macQuestion + "/answer"} {
		if code := call(t, m.socket, path); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}

	h.wantReason(h.answers("m1", "", macQuestion), "not of this machine")
	h.wantReason(h.answers("m2", "", own), "not of this machine")

	if got := statusOf(t, c, own); got != statusAsked {
		t.Errorf("own question is %q", got)
	}

	if got := rex.typedInto("m1"); len(got) > 0 {
		t.Fatalf("typed %v", got)
	}
}

// call asks the socket for path: GET, or POST for an answer.
func call(t *testing.T, socket, path string) int {
	t.Helper()

	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}

	method := http.MethodGet
	if strings.HasSuffix(path, "/answer") {
		method = http.MethodPost
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, "http://host"+path, strings.NewReader("{}"))
	must(t, err)

	resp, err := hc.Do(req)
	must(t, err)

	_ = resp.Body.Close()

	return resp.StatusCode
}

// TestHostAnswers_RoundWakesOnce: the answers of one round wake the agent once,
// with the question ids and `agentink-cli answer` only, and `agentink-cli ask --wait` there hears it.
func TestHostAnswers_RoundWakesOnce(t *testing.T) {
	t.Parallel()

	rex := &fakeRex{}
	h, m := vpsWith(t, rex)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	c := client.New(m.socket)
	ids := []string{ask(t, c, "m1", "r1"), ask(t, c, "m1", "r1"), ask(t, c, "m1", "r1")}

	waited := make(chan api.Question, 1)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		q, _ := c.WaitQuestion(ctx, ids[0])
		waited <- q
	}()

	h.wantEnd(h.answers("m1", "r1", ids...), ledger.StateDone)

	typed := rex.typedInto("m1")
	if len(typed) != 1 {
		t.Fatalf("typed %v", typed)
	}

	for _, id := range ids {
		if !strings.Contains(typed[0], "agentink-cli answer "+id+" --json") || strings.Contains(typed[0], "A — ") {
			t.Fatalf("typed %q", typed[0])
		}

		if q, err := c.Question(t.Context(), id); err != nil || q.Status != "delivered" || q.Words != "A — "+id {
			t.Fatalf("%s: %+v, %v", id, q, err)
		}
	}

	if q := <-waited; q.Status != "confirmed" && q.Status != "delivered" {
		t.Fatalf("waited for %+v", q)
	}

	// The same command again, as after a lost reply, wakes nobody.
	h.wantEnd(h.answers("m1", "r1", ids...), ledger.StateDone)

	if got := rex.typedInto("m1"); len(got) != 1 {
		t.Fatalf("typed %v", got)
	}
}

// TestHostInput_NeverTypedIntoAnotherProgram: before typing, the daemon compares
// the pane's program with the one launched. Another program, or another boot,
// gets nothing; the mission fails, and the answer stays with its question.
func TestHostInput_NeverTypedIntoAnotherProgram(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	url := origin(t)
	h.wantEnd(h.start1(launchOf("m1", specOne, url)), ledger.StateDone)
	h.wantEnd(h.start1(launchOf("m2", "INK-2", url)), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)
	h.waitState("m2", agentmission.MissionStatusRunning)

	c := client.New(m.socket)
	q1, q2 := ask(t, c, "m1", ""), ask(t, c, "m2", "")

	// m1's agent ended, and another process took its pid: the pane shows the same
	// pid, so only the start time tells.
	box.mu.Lock()
	box.again[rex.child("m1")] = true
	box.mu.Unlock()

	h.wantReason(h.answers("m1", "", q1), programGone)

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != programGone {
		t.Fatalf("m1: %+v", got)
	}

	h.wantReason(h.input("m1", "hello"), "does not run")

	// The machine started again: m2's pane is back, with nothing of its agent.
	box.restart()
	h.wantReason(h.answers("m2", "", q2), "")

	if got := h.waitState("m2", agentmission.MissionStatusFailed); got.Reason != restarted {
		t.Fatalf("m2: %+v", got)
	}

	if got := append(rex.typedInto("m1"), rex.typedInto("m2")...); len(got) > 0 {
		t.Fatalf("typed into another program: %v", got)
	}

	for _, id := range []string{q1, q2} {
		if got := statusOf(t, c, id); got != "confirmed" {
			t.Errorf("%s is %q: the answer is to stay with it", id, got)
		}
	}
}

// TestHostInput_ResumedSessionIsTheNewProgram: the agent's session resumed under
// a new process in its pane. It gets nothing until a hook from under it names it;
// then it is the mission's program.
func TestHostInput_ResumedSessionIsTheNewProgram(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	resumed := 2_000_000 + rex.child("m1")

	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	rex.says(func(string) (agentruntime.InspectResult, error) {
		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: resumed, Name: agentProgram}}, nil
	})
	settled()

	c, ctx := client.New(m.socket), t.Context()
	hook := api.MissionActivity{MissionID: "m1", At: time.Now(), Agent: agentactivity.AgentClaude, AgentSessionID: "s2", Kind: api.ActivitySessionStart}

	h.wantReason(h.input("m1", "before its hook"), "")

	// A hook from a process that is not under it names nobody.
	must(t, c.PostActivity(ctx, hook))
	h.wantReason(h.input("m1", "from a stranger"), "")

	box.under(resumed)
	must(t, c.PostActivity(ctx, hook))
	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	if got := rex.typedInto("m1"); !slices.Equal(got, []string{typedHello}) {
		t.Fatalf("typed %v", got)
	}

	if st := h.waitState("m1", agentmission.MissionStatusRunning); st.Status != agentmission.MissionStatusRunning {
		t.Fatalf("m1: %+v", st)
	}
}

// TestHostWithdraw_StaysAskedWhenTheSpoolFails: a withdrawal that the spool did not
// take is not one: the question stays asked, the hub hears nothing, and the agent
// can take it back again.
func TestHostWithdraw_StaysAskedWhenTheSpoolFails(t *testing.T) {
	t.Parallel()

	h := startHub(t)
	dir := h.machine()
	m := run(t, dir, daemon.Config{Launcher: launcher(&fakeRex{})})
	m.waitLink(api.HostConnected)
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	c, ctx := client.New(m.socket), t.Context()
	id := ask(t, c, "m1", "")

	spool := filepath.Join(dir, "host", "spool")
	must(t, os.Chmod(spool, 0o500)) //nolint:gosec // a directory: it is listed, and nothing is written to it

	if _, err := c.WithdrawQuestion(ctx, id, api.WithdrawQuestionRequest{Reason: "stale"}); err == nil {
		t.Fatal("a withdrawal that the spool did not take went through")
	}

	if got := statusOf(t, c, id); got != statusAsked {
		t.Fatalf("after a failed withdrawal the question is %q", got)
	}

	must(t, os.Chmod(spool, 0o700)) //nolint:gosec // a directory needs x to be entered

	if _, err := c.WithdrawQuestion(ctx, id, api.WithdrawQuestionRequest{Reason: "stale"}); err != nil {
		t.Fatal(err)
	}

	if got := statusOf(t, c, id); got != "withdrawn" {
		t.Fatalf("after the withdrawal the question is %q", got)
	}
}

// TestHostQuestion_RefusedIsSaidAndGoesAgain: the hub refused the question. The
// agent that waits hears it with the hub's reason; the owner sends it again, and the
// question is asked once more.
func TestHostQuestion_RefusedIsSaidAndGoesAgain(t *testing.T) {
	t.Parallel()

	h, m := vpsWith(t, &fakeRex{})
	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)
	h.refuses.Store(true)

	c, ctx := client.New(m.socket), t.Context()
	id := ask(t, c, "m1", "")

	wait, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	q, err := c.WaitQuestion(wait, id)
	if err != nil || q.Status != "refused" || q.Refusal != "the mission is not of this machine" {
		t.Fatalf("the agent heard %+v, %v", q, err)
	}

	var refused string

	for _, r := range m.Status().Refused {
		if r.Kind == "question" {
			refused = r.ID
		}
	}

	h.refuses.Store(false)

	if _, err := c.RetryRefused(ctx, api.HostRetryRequest{ID: refused}); err != nil {
		t.Fatal(err)
	}

	if got := statusOf(t, c, id); got != statusAsked {
		t.Fatalf("sent again, the question is %q", got)
	}

	eventually(t, "the question at the hub", func() bool { return h.asked()[id] == 1 })
}

// paneShows is a pane whose program is the process pid, of the profile's program.
func paneShows(rex *fakeRex, pid int) {
	rex.says(func(string) (agentruntime.InspectResult, error) {
		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: pid, Name: agentProgram}}, nil
	})
}

// TestHostInput_HookThatMeetsABusyMissionIsKept: the resumed session's one hook
// comes while a look holds the mission. It is not lost: the next wake types into
// the new program.
func TestHostInput_HookThatMeetsABusyMissionIsKept(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	resumed := 2_000_000 + rex.child("m1")

	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	box.under(resumed)

	var armed atomic.Bool

	looking, release := make(chan struct{}), make(chan struct{})

	armed.Store(true)
	rex.says(func(string) (agentruntime.InspectResult, error) {
		if armed.CompareAndSwap(true, false) {
			close(looking)
			<-release // a look holds the mission while Rex is slow
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: resumed, Name: agentProgram}}, nil
	})
	<-looking

	c, ctx := client.New(m.socket), t.Context()
	hook := api.MissionActivity{MissionID: "m1", At: time.Now(), Agent: agentactivity.AgentClaude, AgentSessionID: "s2", Kind: api.ActivitySessionStart}
	must(t, c.PostActivity(ctx, hook))
	box.hookEnds()
	close(release)

	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	if got := rex.typedInto("m1"); !slices.Equal(got, []string{typedHello}) {
		t.Fatalf("typed %v", got)
	}
}

// TestHostInput_HookIsKeptOverABriefFailure: Rex does not answer while the resumed
// session's one hook comes, and the hook's process ends with its call. The hook is
// not lost: the next wake types into the new program, and the mission does not end
// later for want of a hook.
func TestHostInput_HookIsKeptOverABriefFailure(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	resumed := 2_000_000 + rex.child("m1")

	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	box.under(resumed)

	var down atomic.Bool

	down.Store(true)
	rex.says(func(string) (agentruntime.InspectResult, error) {
		if down.Load() {
			return agentruntime.InspectResult{}, errors.New("rex is busy")
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: resumed, Name: agentProgram}}, nil
	})

	c, ctx := client.New(m.socket), t.Context()
	hook := api.MissionActivity{MissionID: "m1", At: time.Now(), Agent: agentactivity.AgentClaude, AgentSessionID: "s2", Kind: api.ActivitySessionStart}
	must(t, c.PostActivity(ctx, hook))
	box.hookEnds()
	down.Store(false)

	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	if got := rex.typedInto("m1"); !slices.Equal(got, []string{typedHello}) {
		t.Fatalf("typed %v", got)
	}
}

// TestHostInput_PidTakenAfterTheHookIsNotTheSession: the hook came while a look
// held the mission, and before the mission takes it another process got the
// resumed session's pid. The pid alone is not the session: nothing is typed.
func TestHostInput_PidTakenAfterTheHookIsNotTheSession(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	resumed := 2_000_000 + rex.child("m1")

	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	box.under(resumed)

	var armed atomic.Bool

	looking, release := make(chan struct{}), make(chan struct{})

	armed.Store(true)
	rex.says(func(string) (agentruntime.InspectResult, error) {
		if armed.CompareAndSwap(true, false) {
			close(looking)
			<-release // a look holds the mission while the hook comes
		}

		return agentruntime.InspectResult{State: agentruntime.InspectRunning, Child: &agentruntime.InspectChild{PID: resumed, Name: agentProgram}}, nil
	})
	<-looking

	c, ctx := client.New(m.socket), t.Context()
	hook := api.MissionActivity{MissionID: "m1", At: time.Now(), Agent: agentactivity.AgentClaude, AgentSessionID: "s2", Kind: api.ActivitySessionStart}
	must(t, c.PostActivity(ctx, hook))
	box.hookEnds()

	box.mu.Lock()
	box.again[resumed] = true // another process has the pid now
	box.mu.Unlock()
	close(release)

	h.wantReason(h.input("m1", "hello"), "no hook has named yet")

	if got := rex.typedInto("m1"); len(got) > 0 {
		t.Fatalf("typed into a process the hook did not come from under: %v", got)
	}
}

// TestHostInput_SameNameIsNotAResume: a process of the same program in the pane is
// a resumed session only when the program launched is gone: else the mission ends,
// as with any other program.
func TestHostInput_SameNameIsNotAResume(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	// m1's program still runs; another of its name is in front of it.
	paneShows(rex, 3_000_000+rex.child("m1"))

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != programGone {
		t.Fatalf("m1: %+v", got)
	}
}

// TestHostInput_UnnamedSessionEnds: the program launched is gone and a session of
// its name is in the pane, but no hook ever names it: after a while the mission
// ends, as with any other program.
func TestHostInput_UnnamedSessionEnds(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	l := launcherOn(rex, box)
	l.Adopt = 300 * time.Millisecond
	m := run(t, h.machine(), daemon.Config{Launcher: l})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	box.mu.Lock()
	box.gone[rex.child("m1")] = true
	box.mu.Unlock()
	paneShows(rex, 3_000_000+rex.child("m1"))

	if got := h.waitState("m1", agentmission.MissionStatusFailed); got.Reason != programGone {
		t.Fatalf("m1: %+v", got)
	}
}

// TestHostInput_RexSilentKeepsTheInput: Rex does not say what runs in the pane.
// Nothing is typed, the mission runs on, and the input may come again.
func TestHostInput_RexSilentKeepsTheInput(t *testing.T) {
	t.Parallel()

	rex, box := &fakeRex{}, newMachine()
	h := startHub(t)
	m := run(t, h.machine(), daemon.Config{Launcher: launcherOn(rex, box)})
	m.waitLink(api.HostConnected)

	h.wantEnd(h.start1(launchOf("m1", specOne, origin(t))), ledger.StateDone)
	h.waitState("m1", agentmission.MissionStatusRunning)

	pid := rex.child("m1")
	rex.says(func(string) (agentruntime.InspectResult, error) {
		return agentruntime.InspectResult{}, errors.New("rex is busy")
	})
	h.wantReason(h.input("m1", "while Rex is silent"), "rex is busy")

	paneShows(rex, pid)
	h.wantEnd(h.input("m1", "hello"), ledger.StateDone)

	if got := rex.typedInto("m1"); !slices.Equal(got, []string{typedHello}) {
		t.Fatalf("typed %v", got)
	}
}
