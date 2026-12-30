package tunnel_test

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/tunnel"
)

// watched is an output that tells when it first holds a text.
type watched struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	text string
	seen chan struct{}
	once sync.Once
}

func (w *watched) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	n, err := w.buf.Write(p)
	if strings.Contains(w.buf.String(), w.text) {
		w.once.Do(func() { close(w.seen) })
	}

	return n, err
}

func TestRun_StopsTheProgramWithTheContext(t *testing.T) {
	t.Parallel()

	e, err := load(t, filled(t, "tailscale"))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	out := &watched{text: "serving serve --https=443 " + target, seen: make(chan struct{})}
	done := make(chan error, 1)

	go func() { done <- tunnel.Run(ctx, e, out) }()

	select {
	case <-out.seen:
	case err := <-done:
		t.Fatalf("ended before it served: %v", err)
	}

	cancel()

	if err := <-done; err != nil {
		t.Errorf("Run = %v, want nil after the context ended", err)
	}

	if got := out.buf.String(); !strings.Contains(got, "stopped") {
		t.Errorf("the program was not interrupted politely: %q", got)
	}
}

func TestRun_ReportsAProgramThatEndsByItself(t *testing.T) {
	t.Parallel()

	d := filled(t, "cloudflare")
	d[keyProgram] = standIn(t, "failing", "cloudflared")
	d[keyNotice] = "ask the vendor"

	e, err := load(t, d)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer

	err = tunnel.Run(t.Context(), e, &out)
	wantError(t, err, tunnel.ErrEnded, []string{"note in the file: ask the vendor"})

	if !strings.Contains(out.String(), "tunnel not found") {
		t.Errorf("output %q", out.String())
	}
}
