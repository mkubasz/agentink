package httpapi_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestSSEBroker_StreamsFilteredEventsAndShutsDownPromptly(t *testing.T) {
	t.Parallel()

	broker := httpapi.NewSSEBroker()
	mux := http.NewServeMux()
	mux.Handle("GET /v1/events", broker)

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srvCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		done <- httpapi.Serve(srvCtx, ln, mux)
	}()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+ln.Addr().String()+"/v1/events?subject=question/Q1", nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 0}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/events: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	assertInitialComment(t, reader)

	broker.Publish(api.EventStreamMessage{ID: "1", Type: "AnswerConfirmed", Project: "p", Subject: "question/OTHER", At: time.Now().UTC()})
	broker.Publish(api.EventStreamMessage{ID: "2", Type: "AnswerConfirmed", Project: "p", Subject: "question/Q1", At: time.Now().UTC()})

	gotData := readNextDataLine(t, reader)
	if !strings.Contains(gotData, `"subject":"question/Q1"`) {
		t.Fatalf("unexpected SSE data: %s", gotData)
	}

	assertPromptShutdown(t, cancel, broker, done)
}

func assertInitialComment(t *testing.T, reader *bufio.Reader) {
	t.Helper()

	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ":") {
		t.Fatalf("initial SSE line = %q, err = %v", line, err)
	}
}

func readNextDataLine(t *testing.T, reader *bufio.Reader) string {
	t.Helper()

	for {
		l, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}

		if strings.HasPrefix(l, "data: ") {
			return strings.TrimSpace(strings.TrimPrefix(l, "data: "))
		}
	}
}

func assertPromptShutdown(t *testing.T, cancel context.CancelFunc, broker *httpapi.SSEBroker, done <-chan error) {
	t.Helper()

	start := time.Now()

	cancel()
	broker.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned err: %v", err)
		}

		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("shutdown took %v, want < 2s", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve hung on shutdown with active SSE stream")
	}
}

func TestServe_CancelsActiveSSEStreamWithoutClosingBroker(t *testing.T) {
	t.Parallel()

	broker := httpapi.NewSSEBroker()
	defer broker.Close()

	mux := http.NewServeMux()
	mux.Handle("GET /v1/events", broker)

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srvCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		done <- httpapi.Serve(srvCtx, ln, mux)
	}()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+ln.Addr().String()+"/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 0}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/events: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	assertInitialComment(t, bufio.NewReader(resp.Body))

	// Cancel server context ONLY (do NOT call broker.Close()): BaseContext must
	// cancel the active SSE request so Serve exits well under 2s.
	start := time.Now()

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve err = %v", err)
		}

		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("shutdown took %v without broker.Close(), want < 2s", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve hung waiting for active SSE stream (BaseContext missing?)")
	}
}

func TestSSEBroker_PreFilterPreventsUnrelatedBurstFromDroppingScopedEvents(t *testing.T) {
	t.Parallel()

	broker := httpapi.NewSSEBroker()
	mux := http.NewServeMux()
	mux.Handle("GET /v1/events", broker)

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srvCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		done <- httpapi.Serve(srvCtx, ln, mux)
	}()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+ln.Addr().String()+"/v1/events?subject=mission/TARGET", nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 0}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/events: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	reader := bufio.NewReader(resp.Body)
	assertInitialComment(t, reader)

	// Flood 500 events for unrelated missions before sending the target event:
	// pre-filtering must keep the target subscriber's channel completely empty.
	now := time.Now().UTC()
	for i := range 500 {
		broker.Publish(api.EventStreamMessage{
			ID: fmt.Sprintf("other-%d", i), Type: "activity", Project: "p",
			Subject: fmt.Sprintf("mission/OTHER-%d", i%100), At: now,
		})
	}

	broker.Publish(api.EventStreamMessage{
		ID: "target-1", Type: "activity", Project: "p", Subject: "mission/TARGET", At: now,
	})

	gotData := readNextDataLine(t, reader)
	if !strings.Contains(gotData, `"id":"target-1"`) {
		t.Fatalf("scoped stream missed target event after unrelated burst: %s", gotData)
	}

	assertPromptShutdown(t, cancel, broker, done)
}
