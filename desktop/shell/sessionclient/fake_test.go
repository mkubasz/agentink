package sessionclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/desktop/shell/sessionclient"
	"github.com/mkubasz/agentink/internal/platform/session"
)

// scripted is a hub double for what the real hub does not do on demand: go silent, say bye with
// a chosen code, or hold an ack back. Every frame the client sends is checked against the contract.
type scripted struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	conns  int
	auth   []string
	hello  []map[string]any
	got    chan map[string]any // frames after hello
	noRead bool
	run    func(ctx context.Context, c *websocket.Conn, n int)
}

func newScripted(t *testing.T, run func(ctx context.Context, c *websocket.Conn, n int)) *scripted {
	t.Helper()

	s := &scripted{t: t, run: run, got: make(chan map[string]any, 64)}

	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{session.Subprotocol}})
		if err != nil {
			return
		}
		defer c.CloseNow() //nolint:errcheck // test double

		s.mu.Lock()
		s.conns++
		n := s.conns
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.mu.Unlock()

		ctx := r.Context()

		h := s.read(ctx, c)
		if h == nil || h["type"] != "hello" {
			return
		}

		s.mu.Lock()
		s.hello = append(s.hello, h)
		s.mu.Unlock()

		if !s.noRead {
			go s.drain(ctx, c)
		}

		s.run(ctx, c, n)
	}))
	t.Cleanup(s.srv.Close)

	return s
}

func (s *scripted) drain(ctx context.Context, c *websocket.Conn) {
	for {
		f := s.read(ctx, c)
		if f == nil {
			return
		}

		select {
		case s.got <- f:
		default:
		}
	}
}

func (s *scripted) read(ctx context.Context, c *websocket.Conn) map[string]any {
	_, data, err := c.Read(ctx)
	if err != nil {
		return nil
	}

	if err := contracts.Validate(session.Contract, data); err != nil {
		s.t.Errorf("the client sent a frame that breaks the contract: %v\n%s", err, data)
	}

	var f map[string]any
	if json.Unmarshal(data, &f) != nil {
		return nil
	}

	return f
}

func (s *scripted) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.conns
}

func writeJSON(ctx context.Context, c *websocket.Conn, v any) {
	b, _ := json.Marshal(v)
	_ = c.Write(ctx, websocket.MessageText, b)
}

func welcome(replay string) map[string]any {
	return map[string]any{"type": "welcome", "version": 1, "session_id": qid(7), "profile": "default", "replay": replay}
}

func (s *scripted) client(t *testing.T, mutate func(*sessionclient.Config)) *harness {
	t.Helper()

	r := &rig{addr: strings.TrimPrefix(s.srv.URL, "http://")}

	return r.client(t, "tok-SECRET", "ipad", newClock(true), mutate)
}

func TestHelloIsFirstAndCarriesProfileCursorAndTheTokenOnlyInTheHeader(t *testing.T) {
	t.Parallel()

	cursor := qid(1)

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayFromCursor))
		<-ctx.Done()
	})

	store := sessionclient.FileStore{Path: t.TempDir() + "/cursor"}
	if err := store.Save(cursor); err != nil {
		t.Fatal(err)
	}

	h2 := s.client(t, func(c *sessionclient.Config) { c.Profile = "work"; c.Store = store })
	waitState(t, h2.c, sessionclient.StateReady)

	s.mu.Lock()
	defer s.mu.Unlock()

	last := s.hello[len(s.hello)-1]
	if last["profile"] != "work" || last["cursor"] != cursor || last["version"] != float64(1) {
		t.Fatalf("hello %v", last)
	}

	for _, a := range s.auth {
		if a != "Bearer tok-SECRET" {
			t.Fatalf("Authorization %q", a)
		}
	}
}

func TestByeCodesDecideBetweenRetryAndStop(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		code      string
		reconnect bool
		final     sessionclient.State
	}{
		{session.ByeSlowConsumer, true, 0},
		{session.ByeShutdown, true, 0},
		{session.ByeRevoked, false, sessionclient.StateRevoked},
		{session.ByeUnauthorized, false, sessionclient.StateRevoked},
		{session.ByeProtocolError, false, sessionclient.StateClosed},
	} {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()

			s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
				writeJSON(ctx, c, welcome(sessionclient.ReplayNone))
				writeJSON(ctx, c, map[string]any{"type": "bye", "code": tc.code, "reason": "test"})
				_ = c.Close(websocket.StatusNormalClosure, "")
			})

			h := s.client(t, nil)

			if tc.reconnect {
				deadline := time.Now().Add(wait)
				for s.count() < 3 {
					if time.Now().After(deadline) {
						t.Fatalf("after bye %s the client connected %d times, want it to reconnect", tc.code, s.count())
					}

					time.Sleep(2 * time.Millisecond)
				}

				return
			}

			waitState(t, h.c, tc.final)

			select {
			case <-h.c.Done():
			case <-time.After(wait):
				t.Fatal("the client did not stop")
			}

			time.Sleep(50 * time.Millisecond)

			if s.count() != 1 {
				t.Fatalf("bye %s must not be retried, connections: %d", tc.code, s.count())
			}
		})
	}
}

func TestSilentHubIsDroppedAndTheClientReconnects(t *testing.T) {
	t.Parallel()

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayNone))

		<-ctx.Done() // never answers a ping
	})

	h := s.client(t, func(c *sessionclient.Config) { c.PingInterval = 20 * time.Millisecond })

	deadline := time.Now().Add(wait)
	for s.count() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("a hub that answers nothing was never dropped")
		}

		time.Sleep(5 * time.Millisecond)
	}

	if h.c.State() == sessionclient.StateClosed {
		t.Fatal("a dead peer is a reason to reconnect, not to stop")
	}
}

func TestPingIsAnsweredAndHeartbeatsAreSent(t *testing.T) {
	t.Parallel()

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayNone))
		writeJSON(ctx, c, map[string]any{"type": "ping", "seq": 7})
		<-ctx.Done()
	})

	s.client(t, func(c *sessionclient.Config) { c.PingInterval = 30 * time.Millisecond })

	var pong, ping bool

	deadline := time.After(wait)

	for !pong || !ping {
		select {
		case f := <-s.got:
			switch f["type"] {
			case "pong":
				pong = f["seq"] == float64(7)
			case "ping":
				ping = true
			}
		case <-deadline:
			t.Fatalf("pong %v, heartbeat ping %v", pong, ping)
		}
	}
}

func TestCommandTimesOutWhenNoAckComes(t *testing.T) {
	t.Parallel()

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayNone))
		<-ctx.Done()
	})

	h := s.client(t, func(c *sessionclient.Config) { c.CommandTimeout = 50 * time.Millisecond })
	waitState(t, h.c, sessionclient.StateReady)

	_, err := h.c.Send(t.Context(), answerCmd(1))
	if !errors.Is(err, sessionclient.ErrTimeout) {
		t.Fatalf("err %v", err)
	}
}

func TestPendingCommandFailsWhenTheConnectionEnds(t *testing.T) {
	t.Parallel()

	var s *scripted

	s = newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayNone))

		select {
		case <-s.got: // the command arrived: end the connection before any ack
			_ = c.CloseNow()
		case <-ctx.Done():
		}
	})

	h := s.client(t, nil)
	waitState(t, h.c, sessionclient.StateReady)

	_, err := h.c.Send(t.Context(), answerCmd(1))
	if !errors.Is(err, sessionclient.ErrDisconnected) {
		t.Fatalf("err %v", err)
	}
}

func TestOutboundQueueIsBounded(t *testing.T) {
	t.Parallel()

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayNone))
		<-ctx.Done()
	})
	s.noRead = true // the hub stops reading: the socket buffers fill and the writer blocks

	h := s.client(t, func(c *sessionclient.Config) {
		c.OutboundQueue = 2
		c.CommandTimeout = 200 * time.Millisecond
		c.WriteTimeout = 5 * time.Second
	})
	waitState(t, h.c, sessionclient.StateReady)

	big := strings.Repeat("x", 200<<10)

	var (
		wg sync.WaitGroup
		mu sync.Mutex
		n  int
	)

	for i := range 60 {
		wg.Go(func() {
			cmd := answerCmd(i + 1)
			cmd.Payload = map[string]any{"question_id": qid(i + 1), "question_rev": 1, "words": big}

			if _, err := h.c.Send(t.Context(), cmd); errors.Is(err, sessionclient.ErrQueueFull) {
				mu.Lock()
				n++
				mu.Unlock()
			}
		})
	}

	wg.Wait()

	if n == 0 {
		t.Fatal("a writer that cannot drain must make Send fail with ErrQueueFull, not block")
	}
}

func TestRefetchOnRefetchWelcomeClearsTheCursor(t *testing.T) {
	t.Parallel()

	s := newScripted(t, func(ctx context.Context, c *websocket.Conn, _ int) {
		writeJSON(ctx, c, welcome(sessionclient.ReplayRefetch))
		<-ctx.Done()
	})

	h := s.client(t, nil)
	if err := h.store.Save(qid(5)); err != nil {
		t.Fatal(err)
	}

	_ = h.c.Close()

	h2 := s.client(t, func(c *sessionclient.Config) { c.Store = h.store })

	select {
	case <-h2.refetches:
	case <-time.After(wait):
		t.Fatal("no refetch")
	}

	waitState(t, h2.c, sessionclient.StateReady)

	if got, _ := h.store.Load(); got != "" {
		t.Fatalf("cursor %q must be cleared after a refetch", got)
	}
}

func TestFileStoreIsAtomicAndPrivate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	st := sessionclient.FileStore{Path: dir + "/sub/cursor"}

	if got, err := st.Load(); got != "" || err != nil {
		t.Fatalf("missing file: %q %v", got, err)
	}

	for _, c := range []string{qid(1), qid(2)} {
		if err := st.Save(c); err != nil {
			t.Fatal(err)
		}

		if got, _ := st.Load(); got != c {
			t.Fatalf("got %q", got)
		}
	}

	entries, _ := os.ReadDir(dir + "/sub")
	if len(entries) != 1 {
		t.Fatalf("a temporary file was left behind: %v", entries)
	}

	if fi, _ := os.Stat(dir + "/sub/cursor"); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}
