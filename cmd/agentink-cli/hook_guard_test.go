package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// hungSocket accepts connections and never answers; it counts them.
func hungSocket(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	p := filepath.Join(t.TempDir(), "hung.sock")

	var lc net.ListenConfig

	ln, err := lc.Listen(t.Context(), "unix", p)
	if err != nil {
		t.Fatal(err)
	}

	var conns atomic.Int32

	held := make(chan net.Conn, 64)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}

			conns.Add(1)

			held <- c
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()

		close(held)

		for c := range held {
			_ = c.Close()
		}
	})

	return p, &conns
}

// neverEOF is a stdin the agent never closes.
type neverEOF struct{}

func (neverEOF) Read([]byte) (int, error) { select {} }

func hookOnce(t *testing.T, env map[string]string, stdin io.Reader) (int, string, time.Duration) {
	t.Helper()

	var out bytes.Buffer

	start := time.Now()
	code := runHook([]string{agentClaude}, "", stdin, &out, func(k string) string { return env[k] })

	return code, out.String(), time.Since(start)
}

func bigToolEnd(n int) string {
	b, _ := json.Marshal(map[string]any{ //nolint:errchkjson // static shape
		"hook_event_name": "PostToolUse", "tool_name": "Bash", "tool_use_id": "toolu_1",
		"tool_input":    map[string]string{"command": "cat big.log"},
		"tool_response": map[string]string{"stdout": "HEAD" + strings.Repeat("ż", n/2) + "TAIL"},
	})

	return string(b)
}

// G10 (Must not 2): whatever happens to agentink-service or the payload, the hook prints
// `{}` and exits 0 within a second.
func TestHookAlwaysExitsZeroWithinOneSecond(t *testing.T) { //nolint:paralleltest // wall-clock budget: runs before the parallel tests, on an idle CPU
	hung, _ := hungSocket(t)
	id := eventlog.NewID(time.Now())
	prompt := `{"hook_event_name":"UserPromptSubmit","prompt":"hi"}`

	cases := map[string]struct {
		socket string
		stdin  io.Reader
	}{
		"agentink-service down": {filepath.Join(t.TempDir(), "none.sock"), strings.NewReader(prompt)},
		"agentink-service hung": {hung, strings.NewReader(prompt)},
		"bad json":              {hung, strings.NewReader(`{"hook_event_name":`)},
		"5 MB payload":          {hung, strings.NewReader(bigToolEnd(5 << 20))},
		"stdin never EOF":       {hung, neverEOF{}},
	}

	limit := time.Second
	if raceOn {
		limit = 5 * time.Second
	}

	for name, c := range cases {
		code, out, took := hookOnce(t, map[string]string{envMissionID: id, envSocketKey: c.socket}, c.stdin)
		if code != exitOK || out != hookAnswer || took > limit {
			t.Fatalf("%s: code=%d out=%q took=%v", name, code, out, took)
		}
	}

	assertBigResultLandsClipped(t)
}

// assertBigResultLandsClipped (R9): a tool result past the body cap still
// lands, clipped head and tail.
func assertBigResultLandsClipped(t *testing.T) {
	t.Helper()

	if raceOn {
		return // landing 3 MB inside the 800 ms budget is a timing property; without -race it takes ~50 ms
	}

	page := landedWithinBudget(t, bigToolEnd(3<<20))
	if len(page.Records) != 1 {
		t.Fatalf("big tool result lost: %+v", page.Records)
	}

	got := page.Records[0].Output
	if got == nil || !got.Clipped || got.OriginalBytes < 3<<20 || len(got.Text) > 256<<10 ||
		!strings.Contains(got.Text, "HEAD") || !strings.Contains(got.Text, "TAIL") {
		t.Fatalf("clip: clipped=%v original=%d len=%d", got != nil && got.Clipped, origOf(got), lenOf(got))
	}
}

// landedWithinBudget feeds one hook payload to a fresh daemon, up to five
// times, and returns the activity of the first run whose record landed inside
// the hook's wall-clock budget. Masking and clipping are what these tests
// check, not speed: on a loaded machine the hook drops a record by design,
// and a later attempt on a quieter moment lands it.
func landedWithinBudget(t *testing.T, payload string) api.MissionActivityPage {
	t.Helper()

	for range 5 {
		socket, _ := daemon(t)
		id := eventlog.NewID(time.Now())

		code, out, took := hookOnce(t, hookEnv(socket, id), strings.NewReader(payload))
		if code != exitOK || out != hookAnswer {
			t.Fatalf("code=%d out=%q", code, out)
		}

		r := ink(socket, nil, "/", "", "--json", "mission", "show", id)
		if r.code != exitOK || took > time.Second {
			continue
		}

		var page api.MissionActivityPage
		if err := json.Unmarshal([]byte(r.stdout), &page); err != nil {
			t.Fatalf("mission show json: %v\n%s", err, r.stdout)
		}

		return page
	}

	t.Fatal("the record never landed inside the hook's budget in 5 attempts")

	return api.MissionActivityPage{}
}

func origOf(c *api.ClippedText) int {
	if c == nil {
		return 0
	}

	return c.OriginalBytes
}

func lenOf(c *api.ClippedText) int {
	if c == nil {
		return 0
	}

	return len(c.Text)
}

// G6: agentink-service down costs the agent nothing.
func TestHookInkdDownExitsZero(t *testing.T) {
	t.Parallel()

	env := map[string]string{envMissionID: eventlog.NewID(time.Now()), envSocketKey: filepath.Join(t.TempDir(), "gone.sock")}

	code, out, took := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"Stop","last_assistant_message":"x"}`))
	if code != exitOK || out != hookAnswer || took > time.Second {
		t.Fatalf("code=%d out=%q took=%v", code, out, took)
	}
}

// G7 (D0a): a session the hub did not launch sends nothing.
func TestHookWithoutMissionEnvSendsNothing(t *testing.T) {
	t.Parallel()

	sock, conns := hungSocket(t)

	code, out, _ := hookOnce(t, map[string]string{envSocketKey: sock}, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"hi"}`))
	if code != exitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}

	time.Sleep(50 * time.Millisecond)

	if n := conns.Load(); n != 0 {
		t.Fatalf("connected %d times without a mission", n)
	}
}

// R8: the exact values the hub handed the agent are masked by the adapter,
// even when they have no recognisable shape.
func TestHookMasksHubEnvValues(t *testing.T) {
	t.Parallel()

	const value = "plain-equipment-value-42"

	socket, _ := daemon(t)
	id := eventlog.NewID(time.Now())
	env := hookEnv(socket, id)
	env[envRedactEnv] = "SEARCH_API,UNSET"
	env["SEARCH_API"] = value

	code, out, _ := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"use `+value+` now"}`))
	if code != exitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}

	page := showActivity(t, socket, id)
	if len(page.Records) != 1 || page.Records[0].Text == nil || page.Records[0].Text.Text != "use [redacted] now" {
		t.Fatalf("not masked: %+v", page.Records)
	}
}

// R8 with R9: secrets spread through a text far past the budget are masked
// wherever the clip falls, never left half shown at its edges.
func TestHookMasksSecretsAcrossTheClip(t *testing.T) { //nolint:paralleltest // wall-clock budget: runs before the parallel tests, on an idle CPU
	if raceOn {
		t.Skip("masking 3 MB under the race detector outruns the hook's 800 ms budget and the record is dropped by design")
	}

	const token = "ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	var b strings.Builder
	for b.Len() < 3<<20 {
		b.WriteString(strings.Repeat("x", 977))
		b.WriteString(token)
	}

	payload, _ := json.Marshal(map[string]any{ //nolint:errchkjson // static shape
		"hook_event_name": "PostToolUse", "tool_name": "Bash", "tool_use_id": "toolu_2",
		"tool_input": map[string]string{"command": "cat tokens"}, "tool_response": map[string]string{"stdout": b.String()},
	})

	page := landedWithinBudget(t, string(payload))
	if len(page.Records) != 1 || page.Records[0].Output == nil {
		t.Fatalf("lost: %+v", page.Records)
	}

	got := page.Records[0].Output.Text
	if strings.Contains(got, "ghp_") || !strings.Contains(got, "[redacted]") || !page.Records[0].Output.Clipped {
		t.Fatalf("secret survived the clip (len %d) at %d", len(got), strings.Index(got, "ghp_"))
	}
}
