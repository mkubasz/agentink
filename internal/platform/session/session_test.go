package session_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSession_HelloGetsAWelcomeWithoutReplay(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	_, w := r.open(tokIpad, "ipad", "")

	if w.str("replay") != "none" || w.str("profile") != "default" || w.str("session_id") == "" {
		t.Fatalf("welcome = %v", w)
	}
}

func TestSession_FirstFrameMustBeAValidHello(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)

	for name, first := range map[string]map[string]any{
		"a command first":   answer("c1", "x", nil),
		"wrong profile":     hello("ipad", "other", ""),
		"not in the schema": {typeKey: "hello", "version": 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, _, err := r.dial(dialOpts{token: tokIpad})
			if err != nil {
				t.Fatal(err)
			}

			send(t, c, first)

			if bye := readFrame(t, c); bye.str("type") != typeBye || bye.str("code") != "protocol_error" {
				t.Fatalf("got %v, want bye protocol_error", bye)
			}
		})
	}
}

// G5: two devices on one profile see ordered commands, a stale version conflicts, and a
// device that reconnects replays what it missed.
func TestSession_TwoDevicesOnOneProfile(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	ipad, _ := r.open(tokIpad, "ipad", "")
	pc, _ := r.open(tokPC, "pc", "")

	lastID := commandsAreOrdered(t, ipad, pc)

	// The pc still thinks the profile is at version 0: its command conflicts.
	pc.send(answer("p1", "stale", ver(0)))

	if ack := pc.next(typeAck); ack.str("status") != "conflict" || ack.errCode() != "version_conflict" || ack.num("version") != 3 {
		t.Fatalf("stale ack = %v", ack)
	}

	// With the right version it is accepted, and the ipad sees the event.
	pc.send(answer("p2", "fresh", ver(3)))

	if ack := pc.next(typeAck); ack.str("status") != accepted || ack.num("version") != 4 {
		t.Fatalf("fresh ack = %v", ack)
	}

	if ev := ipad.next("event"); ev.dataText(keyQuestion) != qid("fresh") {
		t.Fatalf("ipad event = %v", ev)
	}

	// The ipad goes away, the pc adds two more, the ipad comes back with its cursor.
	_ = ipad.c.Close(websocket.StatusNormalClosure, "")

	for _, id := range []string{"p3", "p4"} {
		pc.send(answer(id, "while away "+id, nil))
		_ = pc.next(typeAck)
	}

	// lastID is the third event: the fresh one and the two after it were missed.
	back, w := r.open(tokIpad, "ipad", lastID)
	if w.str("replay") != "from_cursor" {
		t.Fatalf("welcome = %v", w)
	}

	for _, want := range []string{qid("fresh"), qid("while away p3"), qid("while away p4")} {
		if ev := back.next("event"); ev.dataText(keyQuestion) != want {
			t.Fatalf("replayed %v, want %q", ev, want)
		}
	}
}

// commandsAreOrdered sends three commands back to back from a and checks that both devices
// see acks 1..3 and events 1..3 in order. It returns the id of the last event.
func commandsAreOrdered(t *testing.T, a, b *peer) string {
	t.Helper()

	for i, id := range []string{"c1", "c2", "c3"} {
		a.send(answer(id, "note "+id, nil))

		if ack := a.next(typeAck); ack.str("status") != accepted || ack.num("version") != uint64(i+1) {
			t.Fatalf("ack %d = %v", i, ack)
		}
	}

	var last string

	for _, p := range []*peer{a, b} {
		for want := 1; want <= 3; want++ {
			ev := p.next("event")
			if ev.str("name") != "answer_recorded" || ev.dataSeq() != uint64(want) {
				t.Fatalf("event %d = %v", want, ev)
			}

			last = ev.str("id")
		}
	}

	return last
}

func TestSession_ACursorBeyondTheWindowOrUnknownIsRefetch(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(c *sessionConfig) { c.ReplayWindow = 2 }, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	var first string

	for i, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
		c.send(answer(id, id, nil))
		_ = c.next("ack")

		ev := c.next("event")
		if i == 0 {
			first = ev.str("id")
		}
	}

	for name, cursor := range map[string]string{"older than the window": first, "unknown": "01ARZ3NDEKTSV4RRFFQ69G5FAV"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, w := r.open(tokPC, "pc", cursor)
			if w.str("replay") != "refetch" {
				t.Fatalf("welcome = %v, want refetch", w)
			}
		})
	}
}

func TestSession_OnlyInboxAnswerIsAllowedAndNothingElseReachesASlice(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	for _, name := range []string{"mission.launch", "mission.stop", "host.read_file", "file.read", "orders.create", "note.add", "foo.bar"} {
		c.send(map[string]any{typeKey: "command", "id": "x-" + name, keyName: name, "payload": map[string]any{keyQuestion: qid("a")}})

		if ack := c.next(typeAck); ack.str("status") != rejected || ack.errCode() != "command_not_allowed" {
			t.Fatalf("%s: ack = %v, want rejected command_not_allowed", name, ack)
		}
	}

	if n := r.ans.callCount(); n != 0 {
		t.Fatalf("a disallowed command reached the inbox slice %d times", n)
	}

	for label, payload := range map[string]map[string]any{
		"no question id":  {keyRev: 1, keyWords: "w"},
		"bad question id": {keyQuestion: "nope", keyRev: 1, keyWords: "w"},
		"no revision":     {keyQuestion: qid("a"), keyWords: "w"},
		"empty words":     {keyQuestion: qid("a"), keyRev: 1, keyWords: "   "},
		"too many words":  {keyQuestion: qid("a"), keyRev: 1, keyWords: strings.Repeat("x", 4001)},
		"stamp a string":  {keyQuestion: qid("a"), keyRev: 1, keyWords: "w", "stamp": "yes"},
		"stamp a number":  {keyQuestion: qid("a"), keyRev: 1, keyWords: "w", "stamp": 1},
		"an extra field":  {keyQuestion: qid("a"), keyRev: 1, keyWords: "w", "mission": "m1"},
	} {
		c.send(map[string]any{typeKey: "command", "id": "b", "name": "inbox.answer", "payload": payload})

		if ack := c.next(typeAck); ack.str("status") != rejected || ack.errCode() != "bad_payload" {
			t.Fatalf("%s: ack = %v", label, ack)
		}
	}

	if n := r.ans.callCount(); n != 0 {
		t.Fatalf("a bad payload reached the inbox slice %d times", n)
	}

	c.send(map[string]any{typeKey: "ping", "seq": 7})

	if p := c.next("pong"); p.num("seq") != 7 {
		t.Fatalf("pong = %v", p)
	}
}

// The slice's refusal is the command's rejection: nothing is appended, the version stays.
func TestSession_TheSlicesRefusalRejectsTheCommandAndAppendsNothing(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	c.send(answer("a1", "ghost", nil))

	if ack := c.next(typeAck); ack.str("status") != rejected || ack.errCode() != "unknown_question" || ack.num("version") != 0 {
		t.Fatalf("unknown question: ack = %v", ack)
	}

	c.send(answer("a2", "q1", nil))

	if ack := c.next(typeAck); ack.str("status") != accepted || ack.num("version") != 1 {
		t.Fatalf("first answer: ack = %v", ack)
	}

	c.send(answer("a3", "q1", ver(1)))

	if ack := c.next(typeAck); ack.str("status") != rejected || ack.errCode() != "already_answered" || ack.num("version") != 1 {
		t.Fatalf("second answer: ack = %v", ack)
	}

	// The slice saw the device, the question and the words as data, nothing else.
	r.ans.mu.Lock()
	defer r.ans.mu.Unlock()

	if got := r.ans.calls[1]; got.Actor != "ipad" || got.QuestionID != qid("q1") || got.QuestionRev != 1 || got.Words != "words for q1" {
		t.Fatalf("slice call = %+v", got)
	}
}

// What other devices receive names the question, never the owner's words.
func TestSession_TheEventCarriesTheQuestionNotTheWords(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	c.send(answer("a1", "q1", nil))

	ev := c.next("event")
	if ev.str("name") != "answer_recorded" || ev.dataText(keyQuestion) != qid("q1") || strings.Contains(fmt.Sprint(ev), "words for") {
		t.Fatalf("event = %v", ev)
	}
}

func TestSession_AFrameOutsideTheSchemaEndsTheSession(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	sendRaw(t, c.c, []byte(`{"type":"command","id":"x"}`))

	if bye := c.next("bye"); bye.str("code") != "protocol_error" {
		t.Fatalf("got %v", bye)
	}
}

func TestSession_OversizeFrameIsClosedWithTooLarge(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	// Over the application limit (64 KiB) but under the library's hard limit.
	sendRaw(t, c.c, []byte(`{"type":"command","id":"big","name":"inbox.answer","payload":{keyQuestion:"`+qid("a")+`",keyRev:1,keyWords:"`+strings.Repeat("x", 100<<10)+`"}}`))

	if bye := c.next("bye"); bye.str("type") != typeBye || bye.str("code") != "too_large" {
		t.Fatalf("got %v, want bye too_large", bye)
	}

	// Far over: the library cannot read it and closes with 1009.
	c2, _ := r.open(tokPC, "pc", "")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	_ = c2.c.Write(ctx, websocket.MessageText, []byte(strings.Repeat("y", 1<<20)))

	_, _, err := c2.c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Fatalf("close status = %v (%v), want 1009", websocket.CloseStatus(err), err)
	}
}

func TestSession_SlowDeviceGetsByeSlowConsumer(t *testing.T) {
	t.Parallel()

	stall := newWriteStaller()
	t.Cleanup(stall.unlock)

	r := newRig(t, func(c *sessionConfig) { c.SubscriberBuffer = 2; c.WriteTimeout = time.Minute }, stall.wrap)

	slow, _ := r.open(tokIpad, "ipad", "")
	fast, _ := r.open(tokPC, "pc", "")

	// Pause writes to slow's socket so its writer blocks on the first event,
	// letting subsequent events overflow SubscriberBuffer=2 deterministically.
	stall.arm()

	for i := range 10 {
		fast.send(answer("f"+itoa(i), "f"+itoa(i), nil))
		_ = fast.next("ack")
		_ = fast.next("event") // keep up, so only the slow device falls behind

		if i == 0 {
			<-stall.blocked
		}
	}

	stall.unlock()

	// The slow device now reads what is buffered, and ends with the bye.
	for {
		f, err := tryRead(t, slow.c, 5*time.Second)
		if err != nil {
			t.Fatalf("slow device closed without bye: %v", err)
		}

		if f.str("type") == "bye" {
			if f.str("code") != "slow_consumer" {
				t.Fatalf("bye = %v", f)
			}

			return
		}
	}
}

func TestSession_ShutdownSaysByeAndCloseIsIdempotent(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	done := make(chan struct{})

	go func() {
		r.hub.Wait()
		close(done)
	}()

	closed := make(chan error, 2)

	for range 2 {
		go func() { closed <- r.hub.Close(t.Context()) }()
	}

	if bye := c.next("bye"); bye.str("code") != "shutdown" {
		t.Fatalf("got %v, want bye shutdown", bye)
	}

	if _, err := tryRead(t, c.c, 5*time.Second); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("close status = %v (%v), want going away", websocket.CloseStatus(err), err)
	}

	for range 2 {
		if err := <-closed; err != nil {
			t.Fatalf("Close: %v", err)
		}
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Wait did not return after Close")
	}

	if _, status, err := r.dial(dialOpts{token: tokPC}); err == nil || status != http.StatusServiceUnavailable {
		t.Fatalf("a closed hub accepted an upgrade: %v (status %d)", err, status)
	}
}

// G6: the upgrade is refused without a valid token and from a foreign origin.
func TestSession_UpgradeRefusals(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(c *sessionConfig) { c.OriginPatterns = []string{"tablet.example"} }, nil)
	r.auth.add("tok-gone", "gone")
	r.auth.revoke("gone")

	for name, tc := range map[string]struct {
		opts dialOpts
		want int
	}{
		"no token":                     {dialOpts{}, http.StatusUnauthorized},
		"wrong token":                  {dialOpts{token: "nope"}, http.StatusUnauthorized},
		"revoked token":                {dialOpts{token: "tok-gone"}, http.StatusUnauthorized},
		"token in the URL only":        {dialOpts{query: "?token=tok-ipad&access_token=tok-ipad"}, http.StatusUnauthorized},
		"unlisted browser origin":      {dialOpts{token: tokIpad, origin: "https://evil.example"}, http.StatusForbidden},
		"another scheme, same unknown": {dialOpts{token: tokIpad, origin: "http://evil.example"}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, status, err := r.dial(tc.opts)
			if err == nil || status != tc.want {
				t.Fatalf("err = %v, status = %d, want %d", err, status, tc.want)
			}
		})
	}

	t.Run("listed browser origin is let in", func(t *testing.T) {
		t.Parallel()

		if _, _, err := r.dial(dialOpts{token: tokIpad, origin: "https://tablet.example"}); err != nil {
			t.Fatalf("listed origin refused: %v", err)
		}
	})

	t.Run("native client without origin is let in", func(t *testing.T) {
		t.Parallel()

		if _, _, err := r.dial(dialOpts{token: tokIpad}); err != nil {
			t.Fatalf("native client refused: %v", err)
		}
	})

	t.Run("subprotocol is required", func(t *testing.T) {
		t.Parallel()

		c, _, err := r.dial(dialOpts{token: tokIpad, subprotocol: "other.v1"})
		if err != nil {
			return // refused at the upgrade
		}

		if bye := readFrame(t, c); bye.str("code") != "protocol_error" {
			t.Fatalf("a client without the agentink.v1 subprotocol got %v", bye)
		}
	})
}

func TestSession_RevokingTheDeviceClosesItsOpenSocket(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	ipad, _ := r.open(tokIpad, "ipad", "")
	pc, _ := r.open(tokPC, "pc", "")

	r.auth.revoke("ipad")

	if bye := ipad.next("bye"); bye.str("type") != typeBye || bye.str("code") != "revoked" {
		t.Fatalf("got %v, want bye revoked", bye)
	}

	// The other device is untouched.
	pc.send(answer("c1", "still here", nil))

	if ack := pc.next("ack"); ack.str("status") != accepted {
		t.Fatalf("pc ack = %v", ack)
	}

	// And the revoked token cannot come back.
	if _, status, err := r.dial(dialOpts{token: tokIpad}); err == nil || status != http.StatusUnauthorized {
		t.Fatalf("revoked token reconnected: %v", err)
	}
}

func TestSession_TheTokenIsNeverLogged(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")
	c.send(answer("c1", "hello", nil))
	_ = c.next("ack")

	_, _, _ = r.dial(dialOpts{query: "?token=tok-ipad"})
	_, _, _ = r.dial(dialOpts{token: "tok-wrong-secret"})

	r.auth.revoke("ipad")

	_ = c.next("bye")

	logs := r.logs.String()
	if logs == "" {
		t.Fatal("nothing was logged")
	}

	for _, secret := range []string{tokIpad, "tok-wrong-secret", tokPC, "Bearer", "token="} {
		if strings.Contains(logs, secret) {
			t.Fatalf("the log contains %q:\n%s", secret, logs)
		}
	}
}

func TestSession_ASilentPeerIsClosedAndALivePeerGetsPings(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(c *sessionConfig) { c.PingInterval = 50 * time.Millisecond }, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	if p := c.next("ping"); p.str("type") != "ping" {
		t.Fatalf("got %v, want ping", p)
	}

	// Never answering: the hub closes after three silent intervals.
	deadline := time.After(3 * time.Second)

	for {
		select {
		case <-deadline:
			t.Fatal("a silent peer was never closed")
		default:
		}

		if _, err := tryRead(t, c.c, time.Second); err != nil {
			return
		}
	}
}

func TestSession_TheProfileLogSurvivesARestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	keepDir := func(c *sessionConfig) { c.DataDir = dir }

	first := newRig(t, keepDir, nil)
	c, _ := first.open(tokIpad, "ipad", "")

	var cursor string

	for _, id := range []string{"c1", "c2"} {
		c.send(answer(id, "kept "+id, nil))
		_ = c.next("ack")
		cursor = c.next("event").str("id")
	}

	_ = c.c.Close(websocket.StatusNormalClosure, "")

	if err := first.hub.Close(t.Context()); err != nil {
		t.Fatal(err)
	}

	second := newRig(t, keepDir, nil)
	back, w := second.open(tokIpad, "ipad", cursor)

	if w.str("replay") != "from_cursor" {
		t.Fatalf("welcome = %v", w)
	}

	back.send(answer("c3", "after restart", ver(2)))

	if ack := back.next("ack"); ack.str("status") != accepted || ack.num("version") != 3 {
		t.Fatalf("ack = %v", ack)
	}
}

// The stamp is the owner's act: it reaches the slice only when the command says true, and is
// never taken from the token or defaulted.
func TestSession_StampReachesTheSliceOnlyWhenTrue(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	for _, tc := range []struct {
		label string
		stamp any // nil: the field is absent
		want  bool
	}{{"none", nil, false}, {"false", false, false}, {"true", true, true}} {
		cmd := answer("s-"+tc.label, tc.label, nil)
		if tc.stamp != nil {
			if payload, ok := cmd["payload"].(map[string]any); ok {
				payload["stamp"] = tc.stamp
			}
		}

		c.send(cmd)

		if ack := c.next(typeAck); ack.str("status") != accepted {
			t.Fatalf("%s: ack = %v", tc.label, ack)
		}
	}

	r.ans.mu.Lock()
	defer r.ans.mu.Unlock()

	if len(r.ans.calls) != 3 || r.ans.calls[0].Stamp || r.ans.calls[1].Stamp || !r.ans.calls[2].Stamp {
		t.Fatalf("slice calls = %+v, want the stamp set on the third only", r.ans.calls)
	}
}

// INK-68 client Q9: the welcome names the head of the log, so a device that starts from nothing
// (or refetches) can adopt it and does not refetch again at every reconnect.
func TestSession_WelcomeCarriesTheHeadOfTheLog(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, w := r.open(tokIpad, "ipad", "")

	if _, has := w["head"]; has {
		t.Fatalf("an empty log has no head: %v", w)
	}

	c.send(answer("c1", "q1", nil))
	_ = c.next(typeAck)
	last := c.next("event").str("id")

	_, w = r.open(tokPC, "pc", "")
	if w.str("replay") != "none" || w.str("head") != last {
		t.Fatalf("welcome = %v, want replay none and head %s", w, last)
	}

	_, w = r.open(tokPC, "pc", "01ARZ3NDEKTSV4RRFFQ69G5FAV")
	if w.str("replay") != "refetch" || w.str("head") != last {
		t.Fatalf("welcome = %v, want replay refetch and head %s", w, last)
	}
}

// INK-68 client Q8/Q9: a command resent with the same id (after a lost ack, on a new connection of
// the same device) returns the first ack and has no second effect.
func TestSession_AResentCommandIdReturnsTheFirstAckAndRunsOnce(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil, nil)
	c, _ := r.open(tokIpad, "ipad", "")

	c.send(answer("c1", "q1", nil))
	first := c.next(typeAck)

	c2, _ := r.open(tokIpad, "ipad", "")
	c2.send(answer("c1", "q1", nil))

	again := c2.next(typeAck)
	if again.str("status") != accepted || again.str("id") != "c1" || again["version"] != first["version"] {
		t.Fatalf("first %v, again %v", first, again)
	}

	if n := r.ans.callCount(); n != 1 {
		t.Fatalf("the inbox slice ran %d times, want 1", n)
	}
}
