package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestWaitQuestion_UnblocksOnEventAndMapsDeadlineToWaitTimeout(t *testing.T) {
	t.Parallel()

	const qID = "01JBQ4P9V7G3ZK8XW2M5N6C7D8"

	var confirmed atomic.Bool

	broker := httpapi.NewSSEBroker()
	defer broker.Close()

	mux := http.NewServeMux()
	mux.Handle("GET /v1/events", broker)
	mux.HandleFunc("GET /v1/questions/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := api.Question{QuestionID: r.PathValue("id"), Project: "agentink", Kind: "stamp", Title: "Ship?", Status: "asked"}
		if confirmed.Load() {
			q.Status = "confirmed"
			q.Words = "Approved"
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(q)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())

	// 1. Timeout returns ErrWaitTimeout, never ErrUnreachable.
	tCtx, tCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer tCancel()

	_, err := c.WaitQuestion(tCtx, qID)
	if !errors.Is(err, client.ErrWaitTimeout) || errors.Is(err, client.ErrUnreachable) {
		t.Fatalf("timeout err = %v, want ErrWaitTimeout (not ErrUnreachable)", err)
	}

	// 2. Live AnswerConfirmed event unblocks WaitQuestion and returns confirmed question.
	go func() {
		time.Sleep(40 * time.Millisecond)
		confirmed.Store(true)
		broker.Publish(api.EventStreamMessage{
			ID: "1", Type: "AnswerConfirmed", Project: "agentink", Subject: "question/" + qID, At: time.Now().UTC(),
		})
	}()

	wCtx, wCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer wCancel()

	got, err := c.WaitQuestion(wCtx, qID)
	if err != nil {
		t.Fatalf("WaitQuestion: %v", err)
	}

	if got.Status != "confirmed" || got.Words != "Approved" {
		t.Fatalf("got = %+v, want confirmed/Approved", got)
	}
}

// A request cut by the client's own per-request limit is ErrRequestTimeout;
// one cut by the caller's deadline is not (the CLI's advice differs).
func TestRequestTimeoutTellsWhichLimitHit(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))

	defer srv.Close()
	defer close(release)

	c := client.NewHTTP(srv.URL, &http.Client{Timeout: 50 * time.Millisecond})
	if _, err := c.Status(t.Context()); !errors.Is(err, client.ErrRequestTimeout) {
		t.Fatalf("request limit: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	slow := client.NewHTTP(srv.URL, &http.Client{Timeout: time.Minute})
	if _, err := slow.Status(ctx); errors.Is(err, client.ErrRequestTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("caller's deadline: %v", err)
	}
}

// A response whose body stalls past the client's limit is a request timeout
// too, not a read error.
func TestStalledBodyIsARequestTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"version":`))

		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}

		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))

	defer srv.Close()
	defer close(release)

	c := client.NewHTTP(srv.URL, &http.Client{Timeout: 100 * time.Millisecond})
	if _, err := c.Status(t.Context()); !errors.Is(err, client.ErrRequestTimeout) {
		t.Fatalf("stalled body: %v", err)
	}
}

// An agentink-service older than this agentink-cli answers a route it does not have with the
// mux's plain-text 404 or 405; that is ErrUnknownRoute, while the API's own
// JSON 404 (an unknown spec or question) stays a plain APIError.
func TestUnknownRouteIsAnOlderInkd(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		h    http.HandlerFunc
		want bool
	}{
		"mux 404": {http.NotFound, true},
		"mux 405": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}, true},
		"api 404": {func(w http.ResponseWriter, _ *http.Request) {
			httpapi.WriteError(w, http.StatusNotFound, errors.New("unknown spec"))
		}, false},
		"text 500": {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }, false},
	}
	for name, c := range cases {
		srv := httptest.NewServer(c.h)
		t.Cleanup(srv.Close)

		_, err := client.NewHTTP(srv.URL, srv.Client()).SetSpecLevel(context.Background(), "p", "INK-1", api.SetSpecLevelRequest{Level: "high"})

		var apiErr *client.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: err = %v, want an APIError", name, err)
		}

		if got := errors.Is(err, client.ErrUnknownRoute); got != c.want {
			t.Errorf("%s: errors.Is(ErrUnknownRoute) = %v, want %v (%v)", name, got, c.want, err)
		}
	}
}
