package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func TestValidateLoopbackURL(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"http://127.0.0.1:11975", "http://localhost:11975", "http://[::1]:11975"} {
		if got, err := validateLoopbackURL(ok); err != nil || got != ok {
			t.Fatalf("validateLoopbackURL(%q) = (%q, %v), want (%q, nil)", ok, got, err, ok)
		}
	}

	for _, bad := range []string{"", "not-a-url", "ftp://127.0.0.1:11975", "http://example.com:11975", "http://192.168.1.10:11975"} {
		if _, err := validateLoopbackURL(bad); err == nil {
			t.Errorf("validateLoopbackURL(%q) succeeded, want error", bad)
		}
	}
}

func TestRun_ServesUIAndProxiesToHub(t *testing.T) {
	t.Parallel()

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"ok"}`))

			return
		}

		http.NotFound(w, r)
	}))
	t.Cleanup(hub.Close)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var out syncBuffer

	done := make(chan error, 1)

	go func() {
		done <- run(ctx, []string{"--listen", "127.0.0.1:0", "--hub", hub.URL}, &out)
	}()

	var panelURL string

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		line := out.String()
		if _, after, ok := strings.Cut(line, "browser panel at "); ok {
			if addr, _, ok2 := strings.Cut(after, " (hub "); ok2 {
				panelURL = addr

				break
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	if panelURL == "" {
		cancel()
		t.Fatalf("did not print panel URL; out=%q", out.String())
	}

	reqUI, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, panelURL+"/", nil)

	respUI, err := http.DefaultClient.Do(reqUI)
	if err != nil {
		t.Fatal(err)
	}

	_ = respUI.Body.Close()

	if respUI.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", respUI.StatusCode)
	}

	reqAPI, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, panelURL+"/v1/status", nil)

	respAPI, err := http.DefaultClient.Do(reqAPI)
	if err != nil {
		t.Fatal(err)
	}

	_ = respAPI.Body.Close()

	if respAPI.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/status = %d, want 200", respAPI.StatusCode)
	}

	cancel()

	if err := <-done; err != nil {
		t.Fatalf("run returned %v", err)
	}
}
