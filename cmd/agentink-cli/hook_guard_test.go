package main

import (
	"bytes"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

func hookOnce(t *testing.T, env map[string]string, stdin io.Reader) (int, string) {
	t.Helper()

	var out bytes.Buffer

	code := runHook([]string{agentClaude}, "", stdin, &out, func(k string) string { return env[k] })

	return code, out.String()
}

// G6: agentink-service down costs the agent nothing.
func TestHookInkdDownExitsZero(t *testing.T) {
	t.Parallel()

	env := map[string]string{envMissionID: eventlog.NewID(time.Now()), envSocketKey: filepath.Join(t.TempDir(), "gone.sock")}

	code, out := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"Stop","last_assistant_message":"x"}`))
	if code != exitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// G7 (D0a): a session the hub did not launch sends nothing.
func TestHookWithoutMissionEnvSendsNothing(t *testing.T) {
	t.Parallel()

	sock, conns := hungSocket(t)

	code, out := hookOnce(t, map[string]string{envSocketKey: sock}, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"hi"}`))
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

	code, out := hookOnce(t, env, strings.NewReader(`{"hook_event_name":"UserPromptSubmit","prompt":"use `+value+` now"}`))
	if code != exitOK || out != hookAnswer {
		t.Fatalf("code=%d out=%q", code, out)
	}

	page := showActivity(t, socket, id)
	if len(page.Records) != 1 || page.Records[0].Text == nil || page.Records[0].Text.Text != "use [redacted] now" {
		t.Fatalf("not masked: %+v", page.Records)
	}
}
