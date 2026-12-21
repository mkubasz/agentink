package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/mkubasz/agentink/internal/hostd"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const questionKind = "question"

// askOnHost is what a machine's daemon sends when its mission's agent asks: the
// number is the machine's, and the agent names a pane there.
func (h *hostHub) askOnHost(t *testing.T, host, round string) string {
	t.Helper()

	id := eventlog.NewID(time.Now())

	// The agent names a pane of the Mac: the hub must not take it for one.
	payload := fmt.Sprintf(`{"question_id":%q,"kind":"decision","title":"Which port?","mission_id":%q,`+
		`"options":[{"key":"A","label":"8090"},{"key":"B","label":"8091"}],`+
		`"agent":{"orchestrator":"rex","rex":{"block":"block:on-the-machine"}}`, id, hostMission)
	if round != "" {
		payload += fmt.Sprintf(`,"round_id":%q`, round)
	}

	if out := h.take(t, host, questionKind, payload+"}"); out.State != hostlink.Accepted {
		t.Fatalf("the hub took the question: %+v", out)
	}

	return id
}

// machineLink is the machine's end of the link: it hears the commands, and says
// how each Answers command ended.
type machineLink struct {
	answers chan *hostpb.Answers
	state   atomic.Pointer[string] // how the next command ends
}

// says sets how the next commands end.
func (ml *machineLink) says(state string) { ml.state.Store(&state) }

func (h *hostHub) machineLink(t *testing.T, id hostd.Identity, state string) *machineLink {
	t.Helper()

	s := h.connect(t, id)
	ml := &machineLink{answers: make(chan *hostpb.Answers, 16)}
	ml.says(state)

	conn, err := grpcapi.Dial(h.addr)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	ctx := metadata.AppendToOutgoingContext(context.WithoutCancel(t.Context()), grpcapi.MetaAuthorization, "Bearer "+id.Token,
		grpcapi.MetaInstall, id.InstallID, grpcapi.MetaProtocol, "1")
	link, epoch := hostpb.NewHostLinkClient(conn), eventlog.NewID(time.Now())

	go func() {
		for n := uint64(1); ; n++ {
			c, err := s.Recv()
			if err != nil {
				return
			}

			a := c.GetAnswers()
			if a == nil {
				continue
			}

			ml.answers <- a

			done := &hostpb.Item{
				Seq: &hostpb.Seq{Epoch: epoch, N: n}, Kind: "outcome", At: time.Now().UTC().Format(api.HostTime),
				Payload: fmt.Appendf(nil, `{"command_id":%q,"state":%q,"reason":"the agent's program is gone"}`, c.GetId(), *ml.state.Load()),
			}

			if _, err := link.Push(ctx, &hostpb.PushRequest{Items: []*hostpb.Item{done}}); err != nil {
				return
			}
		}
	}()

	return ml
}

func (ml *machineLink) next(t *testing.T) *hostpb.Answers {
	t.Helper()

	select {
	case a := <-ml.answers:
		return a
	case <-time.After(10 * time.Second):
		t.Fatal("no answers came to the machine")

		return nil
	}
}

func (ml *machineLink) none(t *testing.T) {
	t.Helper()

	select {
	case a := <-ml.answers:
		t.Fatalf("answers came again: %v", a)
	case <-time.After(300 * time.Millisecond):
	}
}

func (h *hostHub) waitStatus(t *testing.T, id, status string) api.Question {
	t.Helper()

	var q api.Question

	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		got, err := h.Question(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}

		if q = got; q.Status == status {
			return q
		}
	}

	t.Fatalf("%s is %+v, want %s", id, q, status)

	return q
}

const choiceField = "choice"

var choiceA = map[string]api.AnswerField{choiceField: {Kind: choiceField, Value: "A", Confidence: 1, Confirmed: true}}

// TestDeliverAnswer_HostQuestionGoesToItsMachine: the answer of a question asked on
// a machine goes back to that machine, as data in one command for its mission;
// the hub wakes no pane of its own, whatever pane the agent named. The machine
// says how it went: delivered, or not, and then the answer stays and can go again.
func TestDeliverAnswer_HostQuestionGoesToItsMachine(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)
	h.missionOn(t, hostName, ownRepo)

	q := h.askOnHost(t, hostName, "")
	if got := h.waitStatus(t, q, "asked"); got.Host != hostName || got.MissionID != hostMission {
		t.Fatalf("asked %+v", got)
	}

	ml := h.machineLink(t, id, "done")

	if _, err := h.ConfirmAnswer(t.Context(), q, api.ConfirmAnswerRequest{QuestionRev: 1, Words: "A, port 8090", Fields: choiceA}); err != nil {
		t.Fatal(err)
	}

	wantAnswer(t, ml.next(t), q, "A, port 8090")

	h.waitStatus(t, q, "delivered")

	// The machine could not wake its agent: the answer stays, and can go again.
	failing := h.askOnHost(t, hostName, "")

	ml.says("refused")

	if _, err := h.ConfirmAnswer(t.Context(), failing, api.ConfirmAnswerRequest{QuestionRev: 1, Words: "B, port 8091", Fields: choiceA}); err != nil {
		t.Fatal(err)
	}

	wantAnswer(t, ml.next(t), failing, "B, port 8091")

	if got := h.waitDeliveryError(t, failing); got.Status != "confirmed" || !strings.Contains(got.DeliveryError, "program is gone") || !got.CanRetryDelivery || len(got.Answer) == 0 {
		t.Fatalf("not delivered: %+v", got)
	}

	if strings.Contains(h.log.String(), "on-the-machine") {
		t.Fatal("the hub took the machine's pane for one of its own")
	}
}

// wantAnswer wants one answer of the mission's question, with the owner's words as data.
func wantAnswer(t *testing.T, a *hostpb.Answers, q, words string) {
	t.Helper()

	if a.GetMissionId() != hostMission || len(a.GetAnswers()) != 1 || a.GetAnswers()[0].GetQuestionId() != q ||
		!strings.Contains(string(a.GetAnswers()[0].GetAnswerJson()), words) {
		t.Fatalf("the machine got %v", a)
	}
}

// waitDeliveryError waits until the question says why its answer did not go.
func (h *hostHub) waitDeliveryError(t *testing.T, id string) api.Question {
	t.Helper()

	var got api.Question

	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && got.DeliveryError == ""; time.Sleep(10 * time.Millisecond) {
		got, _ = h.Question(t.Context(), id)
	}

	return got
}

// TestDeliverAnswer_HostRoundWakesOnce: a round of four questions confirmed at once
// goes to the machine as one command, which wakes the agent once.
func TestDeliverAnswer_HostRoundWakesOnce(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)
	h.missionOn(t, hostName, ownRepo)

	ids := []string{h.askOnHost(t, hostName, "r1"), h.askOnHost(t, hostName, "r1"), h.askOnHost(t, hostName, "r1"), h.askOnHost(t, hostName, "r1")}
	ml := h.machineLink(t, id, "done")

	req := api.ConfirmBatchRequest{RoundID: "r1"}
	for i, q := range ids {
		req.Answers = append(req.Answers, api.ConfirmBatchItem{QuestionID: q, QuestionRev: 1, Words: fmt.Sprintf("answer %d", i), Fields: choiceA})
	}

	if res, err := h.ConfirmBatch(t.Context(), req); err != nil || len(res.Confirmed) != len(ids) {
		t.Fatalf("confirmed %+v, %v", res, err)
	}

	a := ml.next(t)

	var got []string
	for _, x := range a.GetAnswers() {
		got = append(got, x.GetQuestionId())
	}

	if a.GetRoundId() != "r1" || a.GetMissionId() != hostMission || !slices.Equal(got, ids) {
		t.Fatalf("the machine got %v", a)
	}

	for _, q := range ids {
		h.waitStatus(t, q, "delivered")
	}

	ml.none(t)
}

// TestHostQuestion_HubTakesOnlyItsOwn: a machine asks only for its own missions,
// takes back only its own questions, and cannot take another's question number.
func TestHostQuestion_HubTakesOnlyItsOwn(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	h.join(t, hostName)
	h.join(t, "vps-2")
	h.allow(t)

	if _, err := h.AllowHost(t.Context(), "vps-2", ownRepo); err != nil {
		t.Fatal(err)
	}

	h.missionOn(t, hostName, ownRepo)
	own := h.askOnHost(t, hostName, "")

	again := fmt.Sprintf(`{"question_id":%q,"kind":"decision","title":"Mine now","mission_id":%q}`, own, hostMission)
	if out := h.take(t, "vps-2", questionKind, again); out.State != hostlink.Refused {
		t.Errorf("another machine took the number: %+v", out)
	}

	if out := h.take(t, hostName, questionKind, again); out.State != hostlink.Duplicate {
		t.Errorf("the same question again: %+v", out)
	}

	other := fmt.Sprintf(`{"question_id":%q,"kind":"decision","title":"For another's mission","mission_id":%q}`, eventlog.NewID(time.Now()), hostMission)
	if out := h.take(t, "vps-2", questionKind, other); out.State != hostlink.Refused || !strings.Contains(out.Reason, "not of this machine") {
		t.Errorf("a question for another's mission: %+v", out)
	}

	// The machine's mission is of ownRepo: a question of it under another project has
	// no agent to go back to. A question of no mission, from a session opened by
	// hand, is taken for a project the machine may see, and only for one.
	h.addProject(t, "elsewhere")
	h.addProject(t, "hidden")

	if _, err := h.AllowHost(t.Context(), hostName, "elsewhere"); err != nil {
		t.Fatal(err)
	}

	const options = `"options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]`

	byHand := func(project string) hostlink.Item {
		return hostlink.Item{Project: project, Payload: fmt.Appendf(nil, `{"question_id":%q,"kind":"decision","title":"Whose?",%s}`, eventlog.NewID(time.Now()), options)}
	}

	for name, c := range map[string]struct {
		it   hostlink.Item
		want string
		why  string
	}{
		"another project": {hostlink.Item{Project: "elsewhere", MissionID: hostMission, Payload: fmt.Appendf(nil,
			`{"question_id":%q,"kind":"decision","title":"Here?","mission_id":%q,%s}`, eventlog.NewID(time.Now()), hostMission, options)}, hostlink.Refused, "not of this machine"},
		"no mission":                   {byHand(ownRepo), hostlink.Accepted, ""},
		"no mission, a hidden project": {byHand("hidden"), hostlink.Refused, "may not see this project"},
	} {
		c.it.Epoch, c.it.N, c.it.Kind, c.it.At = "e1", 1, questionKind, time.Now()

		out, err := h.app.TakeHostItem(t.Context(), hostName, c.it)
		if err != nil || out.State != c.want || !strings.Contains(out.Reason, c.why) {
			t.Errorf("a question of %s: %+v, %v", name, out, err)
		}
	}

	withdraw, _ := json.Marshal(map[string]string{"question_id": own, "reason": "stale"})
	if out := h.take(t, "vps-2", "withdraw", string(withdraw)); out.State != hostlink.Refused {
		t.Errorf("another machine took the question back: %+v", out)
	}

	if out := h.take(t, hostName, "withdraw", string(withdraw)); out.State != hostlink.Accepted {
		t.Errorf("the machine took its question back: %+v", out)
	}

	h.waitStatus(t, own, "withdrawn")
}

// TestHostQuestion_LostBeforeTheHubIsNothingToTakeBack: the machine takes back a
// question it lost before the hub got it. There is nothing to take back, and
// nothing for the owner to retry.
func TestHostQuestion_LostBeforeTheHubIsNothingToTakeBack(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	h.join(t, hostName)
	h.allow(t)

	never, _ := json.Marshal(map[string]string{"question_id": eventlog.NewID(time.Now()), "reason": "lost"})
	if out := h.take(t, hostName, "withdraw", string(never)); out.State != hostlink.Duplicate {
		t.Errorf("a question the hub never got: %+v; want nothing to take back", out)
	}
}

// TestDeliverAnswer_HostAnswerSurvivesACrash: the hub stopped after the owner's
// answer was written down and before it went on the machine's link. Started again,
// it sends the answer, which nothing else would: no failure is shown to retry.
func TestDeliverAnswer_HostAnswerSurvivesACrash(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)
	h.missionOn(t, hostName, ownRepo)

	q := h.askOnHost(t, hostName, "")
	h.waitStatus(t, q, "asked")
	h.stop()

	confirmedOffline(t, h.dataDir, q, "A, port 8090")

	h = startHostHubOn(t, h.dataDir)
	ml := h.machineLink(t, id, "done")

	wantAnswer(t, ml.next(t), q, "A, port 8090")
	h.waitStatus(t, q, "delivered")
}

// TestDeliverAnswer_HostAnswerGoesOnceOverRestarts: the hub starts several times
// while the machine is away. The answer that waits on the link is not put on it
// again at each start: the machine gets one command.
func TestDeliverAnswer_HostAnswerGoesOnceOverRestarts(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	id := h.join(t, hostName)
	h.allow(t)
	h.missionOn(t, hostName, ownRepo)

	q := h.askOnHost(t, hostName, "")
	h.waitStatus(t, q, "asked")
	h.stop()

	confirmedOffline(t, h.dataDir, q, "A, port 8090")

	for range 3 {
		h = startHostHubOn(t, h.dataDir)
		h.stop()
	}

	h = startHostHubOn(t, h.dataDir)
	ml := h.machineLink(t, id, "done")

	wantAnswer(t, ml.next(t), q, "A, port 8090")
	h.waitStatus(t, q, "delivered")
	ml.none(t)
}

// confirmedOffline writes the owner's answer into the hub's log, as the Inbox does,
// while the hub is down.
func confirmedOffline(t *testing.T, dataDir, q, words string) {
	t.Helper()

	store, err := eventlog.OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	data := fmt.Appendf(nil, `{"question_id":%q,"question_rev":1,"status":"confirmed","source":{"kind":"browser","actor":"owner"},`+
		`"fields":{"choice":{"kind":"choice","value":"A","confidence":1,"confirmed":true}},"words":%q,"confirmed_at":%q}`,
		q, words, now.Format("2006-01-02T15:04:05.000Z"))

	err = store.Append(eventlog.Envelope{
		ID: eventlog.NewID(now), Type: inboxdomain.EventConfirmed, At: now, Project: ownRepo,
		Subject: "question/" + q, Rev: 1, CorrelationID: q, Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}
