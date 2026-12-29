package session_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const (
	domAsked     = "QuestionAsked"
	domConfirmed = "AnswerConfirmed"
	secretWords  = "the owner's secret words"
	projShop     = "shop"
	projAtlas    = "atlas"
	noise        = "MissionStarted"
)

// feedRig is a hub with a feed over a project store, as the app wires it for the default profile.
type feedRig struct {
	t     *testing.T
	data  string
	store *eventlog.Store
	hub   *session.Hub
	ans   *fakeAnswerer
	mbox  int
}

func newFeedRig(t *testing.T) *feedRig {
	t.Helper()

	r := &feedRig{t: t, data: t.TempDir(), ans: &fakeAnswerer{}}

	store, err := eventlog.OpenStore(filepath.Join(r.data, "store"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	r.store = store

	return r
}

func (r *feedRig) start() {
	r.t.Helper()

	r.hub = session.New(session.Config{
		DataDir: r.data, Answerer: r.ans, Mailbox: r.mbox, RetryAfter: 20 * time.Millisecond,
		Feed: func(s tenancy.Scope) session.FeedSource {
			if s == tenancy.DefaultScope() {
				return r.store
			}

			return nil
		},
	})
	r.t.Cleanup(func() { _ = r.hub.Close(context.Background()) })

	// Open the default profile now, so that what a test publishes after start() is news and not
	// the history the first start of the feed passes over (Q14). Without a cursor the open saves
	// one; it is waited for, a little.
	if _, err := os.Stat(r.cursorPath()); err != nil {
		r.hub.Wake(tenancy.DefaultScope())

		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(r.cursorPath()); err == nil {
				time.Sleep(60 * time.Millisecond) // the wake's own pass runs after the open's

				break
			}
		}
	}
}

// restart closes the hub (the last checkpoint is saved) and starts a new one on the same data.
func (r *feedRig) restart() {
	r.t.Helper()

	if err := r.hub.Close(context.Background()); err != nil {
		r.t.Fatal(err)
	}

	r.start()
}

func (r *feedRig) channelDir() string {
	return filepath.Join(r.data, "users", "owner", "profiles", "default", "session")
}

func (r *feedRig) cursorPath() string  { return filepath.Join(r.channelDir(), "cursor.json") }
func (r *feedRig) channelPath() string { return filepath.Join(r.channelDir(), "events.jsonl") }

func (r *feedRig) publish(project, typ, label string, rev int) eventlog.Envelope {
	r.t.Helper()

	e := eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: typ, At: time.Now(), Project: project, Subject: "question/" + qid(label), Rev: rev,
		Data: json.RawMessage(fmt.Sprintf(`{"words":%q,"question_id":%q,"question_rev":%d}`, secretWords, qid(label), rev)),
	}

	// Ids made in one millisecond must still follow each other in the file.
	time.Sleep(2 * time.Millisecond)

	if err := r.store.Append(e); err != nil {
		r.t.Fatal(err)
	}

	return e
}

// publishBulk writes n events of one type to the project log in one go (no fsync per line), for
// the tests that need a large backlog.
func (r *feedRig) publishBulk(project, typ, prefix string, n int) {
	r.t.Helper()

	var buf []byte

	last := ""
	at := time.Now()

	for i := range n {
		last = eventlog.NewIDAfter(last, at)
		e := eventlog.Envelope{ID: last, Type: typ, At: at, Project: project, Subject: "question/" + qid(fmt.Sprintf("%s-%d", prefix, i)), Rev: 1}

		line, err := e.MarshalJSON()
		if err != nil {
			r.t.Fatal(err)
		}

		buf = append(append(buf, line...), '\n')
	}

	path := r.store.LogPath(project)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // a path under the test's temp dir
	if err != nil {
		r.t.Fatal(err)
	}

	if _, err := f.Write(buf); err != nil {
		r.t.Fatal(err)
	}

	_ = f.Close()
}

// channelEvents is what the channel log holds, as name/question/rev, in file order.
func (r *feedRig) channelEvents() []string {
	r.t.Helper()

	b, err := os.ReadFile(r.channelPath())
	if os.IsNotExist(err) {
		return nil
	}

	if err != nil {
		r.t.Fatal(err)
	}

	var out []string

	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}

		var env struct {
			Type string `json:"type"`
			Data struct {
				Question string `json:"question_id"`
				Rev      int    `json:"question_rev"`
			} `json:"data"`
		}

		if err := json.Unmarshal([]byte(line), &env); err != nil {
			r.t.Fatalf("channel log line %q: %v", line, err)
		}

		out = append(out, fmt.Sprintf("%s/%s/%d", env.Type, env.Data.Question, env.Data.Rev))
	}

	return out
}

// wakeAndWait rings the doorbell and waits until the channel log holds at least want events. It
// gives up only after the log stopped growing for a long while (a pass is one fsync per event, so
// a loaded machine is slow, not stuck).
func (r *feedRig) wakeAndWait(want int) []string {
	r.t.Helper()

	r.hub.Wake(tenancy.DefaultScope())

	const stall = 60 * time.Second

	last, since := -1, time.Now()

	for time.Since(since) < stall {
		got := r.channelEvents()
		if len(got) >= want {
			time.Sleep(60 * time.Millisecond) // a duplicate would land here

			return r.channelEvents()
		}

		if len(got) != last {
			last, since = len(got), time.Now()
		}

		time.Sleep(10 * time.Millisecond)
	}

	got := r.channelEvents()
	r.t.Fatalf("the channel log holds %d events (first %v), want %d", len(got), got[:min(len(got), 3)], want)

	return nil
}

// settled waits until the saved cursor names the last event of the channel log: the pass that
// announced the events has finished and checkpointed. The cursor is saved at the end of a pass,
// after the append, so seeing the event does not mean seeing the cursor.
func (r *feedRig) settled() {
	r.t.Helper()

	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		b, err := os.ReadFile(r.cursorPath())
		if err != nil {
			continue
		}

		var st struct {
			Head string `json:"channel_head"`
		}

		if json.Unmarshal(b, &st) != nil || st.Head == "" {
			continue
		}

		if last := r.lastChannelID(); last != "" && st.Head == last {
			return
		}
	}

	r.t.Fatal("the cursor never caught up with the channel log")
}

func (r *feedRig) lastChannelID() string {
	b, err := os.ReadFile(r.channelPath())
	if err != nil {
		return ""
	}

	lines := strings.Split(strings.TrimSpace(string(b)), "\n")

	var env struct {
		ID string `json:"id"`
	}

	_ = json.Unmarshal([]byte(lines[len(lines)-1]), &env)

	return env.ID
}

func ev(name, label string, rev int) string { return fmt.Sprintf("%s/%s/%d", name, qid(label), rev) }

func TestFeed_OnlyTheAllowListReachesTheChannelWithIdsAndNoWords(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	r.publish(projShop, domAsked, "q1", 1)
	r.publish(projShop, noise, "q1", 1)
	r.publish(projShop, "AnswerBatchConfirmed", "q1", 1)
	r.publish(projAtlas, domConfirmed, "q1", 1)

	got := r.wakeAndWait(2)

	want := []string{ev("question_asked", "q1", 1), ev("answer_recorded", "q1", 1)}

	// The order across projects is not part of the contract: the cursors are per project, and a
	// doorbell rung between two publishes makes two passes. Only the set of events is asserted.
	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Fatalf("channel = %v, want %v", got, want)
	}

	b, _ := os.ReadFile(r.channelPath())
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"subject":"session/client"`) {
		t.Fatalf("the channel log carries words or lacks the audience:\n%s", b)
	}
}

func TestFeed_DuplicateDeliveryIsHarmless(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	// The same fact twice (a republished event), three rings.
	r.publish(projShop, domConfirmed, "q1", 1)
	r.publish(projShop, domConfirmed, "q1", 1)
	r.hub.Wake(tenancy.DefaultScope())
	r.hub.Wake(tenancy.DefaultScope())

	if got := r.wakeAndWait(1); !slices.Equal(got, []string{ev("answer_recorded", "q1", 1)}) {
		t.Fatalf("channel = %v", got)
	}

	// A new revision of the same question is a new fact.
	r.publish(projShop, domConfirmed, "q1", 2)

	if got := r.wakeAndWait(2); len(got) != 2 {
		t.Fatalf("channel = %v", got)
	}
}

func TestFeed_ACommandAndTheBridgeForTheSameAnswerMakeOneEvent(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	rg := newRigOn(t, r.hub)
	p, _ := rg.open(tokIpad, "ipad", "")
	p.send(answer("c1", "q1", nil))

	if ack := p.next(typeAck); ack.str("status") != accepted {
		t.Fatalf("ack = %v", ack)
	}

	// The answer the command recorded is confirmed in the inbox, and the feed sees it.
	r.publish(projShop, domConfirmed, "q1", 1)

	if got := r.wakeAndWait(1); !slices.Equal(got, []string{ev("answer_recorded", "q1", 1)}) {
		t.Fatalf("channel = %v, want exactly one answer_recorded", got)
	}
}

func TestFeed_CrashBetweenAppendAndCursorSaveLosesNothingAndDuplicatesNothing(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	r.publish(projShop, domAsked, "q1", 1)
	r.wakeAndWait(1)
	r.settled()

	before, err := os.ReadFile(r.cursorPath())
	if err != nil {
		t.Fatalf("no cursor after the first pass: %v", err)
	}

	r.publish(projShop, domConfirmed, "q1", 1)
	r.publish(projShop, domAsked, "q2", 1)
	r.wakeAndWait(3)

	// The crash: both events reached the channel log, but the cursor on disk is the old one.
	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(r.cursorPath(), before, 0o600); err != nil { //nolint:gosec // a path under the test's temp dir
		t.Fatal(err)
	}

	r.start()

	got := r.wakeAndWait(3)
	if len(got) != 3 {
		t.Fatalf("after the restart the channel holds %v", got)
	}

	// And a third restart with the right cursor changes nothing.
	r.restart()

	if got := r.wakeAndWait(3); len(got) != 3 {
		t.Fatalf("after another restart the channel holds %v", got)
	}
}

func TestFeed_CursorMissingCorruptOrPointingNowhereRescansWithoutDuplicates(t *testing.T) {
	t.Parallel()

	for name, mutate := range map[string]func(t *testing.T, r *feedRig){
		"missing":      func(t *testing.T, r *feedRig) { t.Helper(); _ = os.Remove(r.cursorPath()) },
		"corrupt":      func(t *testing.T, r *feedRig) { t.Helper(); writeFile(t, r.cursorPath(), "{not json") },
		"wrong schema": func(t *testing.T, r *feedRig) { t.Helper(); writeFile(t, r.cursorPath(), `{"version":99}`) },
		"anchor gone": func(t *testing.T, r *feedRig) {
			t.Helper()
			writeFile(t, r.cursorPath(), `{"version":1,"projects":{"shop":{"id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","offset":77}}}`)
		},
		"channel head not in the channel log": func(t *testing.T, r *feedRig) {
			t.Helper()
			writeFile(t, r.cursorPath(), `{"version":1,"channel_head":"01ARZ3NDEKTSV4RRFFQ69G5FAV","projects":{}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newFeedRig(t)
			r.start()

			r.publish(projShop, domAsked, "q1", 1)
			r.publish(projShop, domConfirmed, "q1", 1)
			r.wakeAndWait(2)

			if err := r.hub.Close(context.Background()); err != nil {
				t.Fatal(err)
			}

			mutate(t, r)
			r.start()

			r.publish(projShop, domAsked, "q2", 1)

			got := r.wakeAndWait(3)
			if len(got) != 3 || !slices.Contains(got, ev("question_asked", "q2", 1)) {
				t.Fatalf("channel = %v", got)
			}
		})
	}
}

func TestFeed_FirstStartWithNoCursorAndAnEmptyChannelLogAnnouncesNoHistory(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)

	// History that exists before the bridge is ever switched on.
	r.publish(projShop, domAsked, "q1", 1)
	r.publish(projShop, domConfirmed, "q1", 1)
	r.publish(projAtlas, domAsked, "q2", 1)

	r.start()
	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(150 * time.Millisecond)

	if got := r.channelEvents(); len(got) != 0 {
		t.Fatalf("the first start announced history: %v", got)
	}

	if _, err := os.Stat(r.cursorPath()); err != nil {
		t.Fatalf("the baseline cursor was not saved: %v", err)
	}

	// A new fact after the baseline is announced; the history still is not.
	r.publish(projShop, domAsked, "q3", 1)

	if got := r.wakeAndWait(1); !slices.Equal(got, []string{ev("question_asked", "q3", 1)}) {
		t.Fatalf("channel = %v, want only q3", got)
	}

	// A restart keeps the baseline: still no history.
	r.restart()
	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(150 * time.Millisecond)

	if got := r.channelEvents(); len(got) != 1 {
		t.Fatalf("after a restart the channel holds %v", got)
	}
}

func TestFeed_ABaselineWithNoProjectsStillSavesACursorSoTheFirstEventAfterItIsNotSkipped(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()
	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(100 * time.Millisecond)

	if _, err := os.Stat(r.cursorPath()); err != nil {
		t.Fatalf("no cursor after a baseline on an empty store: %v", err)
	}

	// An event written, then the hub dies before any pass: the next start must announce it.
	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	r.publish(projShop, domAsked, "q1", 1)
	r.start()

	if got := r.wakeAndWait(1); !slices.Equal(got, []string{ev("question_asked", "q1", 1)}) {
		t.Fatalf("channel = %v", got)
	}
}

func TestFeed_ACorruptCursorOnANonEmptyChannelLogRescansEvenAfterABaseline(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.publish(projShop, domAsked, "old", 1)
	r.start()
	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(100 * time.Millisecond)

	r.publish(projShop, domAsked, "q1", 1)
	r.wakeAndWait(1)

	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	writeFile(t, r.cursorPath(), "{not json")
	r.start()

	// The channel log is not empty, so this is a rescan, not a baseline: the history is announced.
	got := r.wakeAndWait(2)
	if !slices.Contains(got, ev("question_asked", "old", 1)) {
		t.Fatalf("channel = %v, want the rescan to announce the old question too", got)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFeed_ATruncatedOrRotatedProjectLogIsRescannedNotDuplicated(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	r.publish(projShop, domAsked, "q1", 1)
	r.publish(projShop, domAsked, "q2", 1)
	r.wakeAndWait(2)

	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	// The project log is replaced by a shorter one that holds q2 and a new q3: the old anchor is gone.
	_ = r.store.Close()

	if err := os.Remove(r.store.LogPath(projShop)); err != nil {
		t.Fatal(err)
	}

	store, err := eventlog.OpenStore(filepath.Join(r.data, "store"))
	if err != nil {
		t.Fatal(err)
	}

	r.store = store

	t.Cleanup(func() { _ = store.Close() })

	r.publish(projShop, domAsked, "q2", 1)
	r.publish(projShop, domAsked, "q3", 1)
	r.start()

	got := r.wakeAndWait(3)
	if len(got) != 3 || !slices.Contains(got, ev("question_asked", "q3", 1)) {
		t.Fatalf("channel = %v: q1 and q2 once each, q3 new", got)
	}
}

func TestFeed_ATornTailIsDeliveredOnceWhenItIsComplete(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	r.publish(projShop, domAsked, "q1", 1)
	r.wakeAndWait(1)

	// A line half written by a crashed writer, then completed.
	e := eventlog.Envelope{ID: eventlog.NewID(time.Now().Add(time.Second)), Type: domAsked, At: time.Now(), Project: projShop, Subject: "question/" + qid("q2"), Rev: 1}
	line, _ := e.MarshalJSON()

	f, err := os.OpenFile(r.store.LogPath(projShop), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.Write(line[:len(line)/2]); err != nil {
		t.Fatal(err)
	}

	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(150 * time.Millisecond)

	if got := r.channelEvents(); len(got) != 1 {
		t.Fatalf("a torn line was delivered: %v", got)
	}

	if _, err := f.Write(append(line[len(line)/2:], '\n')); err != nil {
		t.Fatal(err)
	}

	_ = f.Close()

	if got := r.wakeAndWait(2); len(got) != 2 {
		t.Fatalf("channel = %v", got)
	}
}

func TestFeed_AFullMailboxNeverDropsAnEvent(t *testing.T) {
	t.Parallel()

	const events = 300

	r := newFeedRig(t)
	r.mbox = 1

	gate := make(chan struct{})
	r.ans.gate = gate
	r.ans.entered = make(chan struct{}, 1)
	r.start()

	rg := newRigOn(t, r.hub)
	p, _ := rg.open(tokIpad, "ipad", "")

	// A command stalls inside the mailbox goroutine (the answerer waits), and a second one fills the one slot.
	p.send(answer("c1", "stall1", nil))

	select {
	case <-r.ans.entered: // the mailbox goroutine is now inside the stalled answerer
	case <-time.After(time.Minute):
		t.Fatal("the first command never reached the answerer")
	}

	p.send(answer("c2", "stall2", nil))

	time.Sleep(100 * time.Millisecond) // c2 takes the one slot; if it did not, the pump would, and the stall holds anyway

	r.publishBulk(projShop, domAsked, "many", events)

	r.hub.Wake(tenancy.DefaultScope())
	time.Sleep(200 * time.Millisecond) // the pump meets ErrMailboxFull and backs off

	if n := len(r.channelEvents()); n != 0 {
		t.Fatalf("%d events reached the channel while the mailbox was stalled", n)
	}

	close(gate)

	got := r.wakeAndWait(events + 2)

	asked := 0

	for _, g := range got {
		if strings.HasPrefix(g, "question_asked/") {
			asked++
		}
	}

	if asked != events {
		t.Fatalf("%d of %d question_asked events arrived", asked, events)
	}
}

func TestFeed_CatchUpOnOpenRunsBeforeTheFirstDeviceAndAWakeOfAnotherProfileIsIgnored(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)

	// A first run saves the baseline cursor, then the hub stops.
	r.start()

	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Events written while no hub ran.
	r.publish(projShop, domAsked, "q1", 1)
	r.publish(projShop, domConfirmed, "q1", 1)

	r.start()

	// No Wake: the first device opens the runtime, and the catch-up is done before it subscribes.
	rg := newRigOn(t, r.hub)
	p, _ := rg.open(tokIpad, "ipad", "")
	_ = p

	if got := r.channelEvents(); len(got) != 2 {
		t.Fatalf("channel = %v after the first device opened the profile", got)
	}

	// A profile that has no feed is never opened by a wake.
	other := tenancy.Scope{User: "owner", Profile: "other"}
	r.hub.Wake(other)
	time.Sleep(100 * time.Millisecond)

	if _, err := os.Stat(filepath.Join(r.data, "users", "owner", "profiles", "other")); err == nil {
		t.Fatal("a wake opened a profile that has no feed")
	}
}

func TestFeed_CloseSavesACheckpointLosesNothingAndIsIdempotent(t *testing.T) {
	t.Parallel()

	r := newFeedRig(t)
	r.start()

	r.publish(projShop, domAsked, "q1", 1)
	r.wakeAndWait(1)

	// Events written, never woken for, then the hub closes.
	r.publish(projShop, domAsked, "q2", 1)

	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := r.hub.Close(context.Background()); err != nil {
		t.Fatalf("a second close: %v", err)
	}

	r.hub.Wake(tenancy.DefaultScope()) // a ring after Close is ignored, never a panic

	if _, err := os.Stat(r.cursorPath()); err != nil {
		t.Fatalf("no checkpoint: %v", err)
	}

	r.start()

	// The next open catches up what the closed hub never saw.
	rg := newRigOn(t, r.hub)
	_, _ = rg.open(tokIpad, "ipad", "")

	if got := r.channelEvents(); len(got) != 2 {
		t.Fatalf("channel = %v", got)
	}
}

func TestFeed_ConcurrentRingsAndPublishesDeliverEachFactOnce(t *testing.T) {
	t.Parallel()

	const n = 60

	r := newFeedRig(t)
	r.start()

	var wg sync.WaitGroup

	for i := range n {
		wg.Add(1)

		go func() {
			defer wg.Done()

			r.publish(projShop, domAsked, fmt.Sprintf("c-%d", i), 1)
			r.hub.Wake(tenancy.DefaultScope())
		}()
	}

	wg.Wait()

	got := r.wakeAndWait(n)
	if len(got) != n {
		t.Fatalf("%d events, want %d", len(got), n)
	}

	seen := map[string]bool{}

	for _, g := range got {
		if seen[g] {
			t.Fatalf("%s twice", g)
		}

		seen[g] = true
	}
}

// newRigOn serves an existing hub the way the remote listener does, with two client devices.
func newRigOn(t *testing.T, hub *session.Hub) *rig {
	t.Helper()

	r := &rig{t: t, auth: newFakeAuth(), logs: &syncBuffer{}, hub: hub}
	r.auth.add(tokIpad, "ipad")
	r.auth.add(tokPC, "pc")

	bearer := httpapi.NewBearer(r.auth)
	t.Cleanup(bearer.Close)

	mux := http.NewServeMux()
	mux.Handle("GET /v1/session", hub.Handler())

	r.srv = httptest.NewServer(bearer.Wrap(mux))
	t.Cleanup(r.srv.Close)

	r.url = "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/v1/session"

	return r
}
