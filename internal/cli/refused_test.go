package cli

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
)

const refusedID = "01MA0000000000000000000042"

// refusingDaemon is a machine's daemon whose hub refused the question: it is asked
// for the first gets, then refused, and its events say so.
func refusingDaemon(t *testing.T, askedFor int32) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "ik") //nolint:usetesting // a macOS socket path has at most 104 bytes
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	socket := filepath.Join(dir, "d.sock")

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var gets atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/questions", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"question_id":%q,"project":"agentink","rev":1,"status":"asked"}`, refusedID)
	})
	mux.HandleFunc("GET /v1/questions/{id}", func(w http.ResponseWriter, _ *http.Request) {
		status := "refused"
		if gets.Add(1) <= askedFor {
			status = "asked"
		}

		_, _ = fmt.Fprintf(w, `{"question_id":%q,"project":"agentink","rev":1,"status":%q,"refusal":"the mission is not of this machine"}`, refusedID, status)
	})
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")

		_, _ = fmt.Fprintf(w, "event: QuestionRefused\ndata: {\"subject\":\"question/%s\"}\n\n", refusedID)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})

	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	return socket
}

// TestInk_RefusedQuestionEndsTheWait: a question that the hub refused will never be
// answered. `agentink-cli ask --wait` hears it and `agentink-cli answer` says it, both with exit 1
// and the hub's reason, so the agent does not wait.
func TestInk_RefusedQuestionEndsTheWait(t *testing.T) {
	t.Parallel()

	question := `{"kind":"decision","title":"Which port?","options":[{"key":"A","label":"8090"},{"key":"B","label":"8091"}]}`

	r := ink(refusingDaemon(t, 2), nil, "/", question, "ask", "--wait", "30s", "-")
	if r.code != clikit.ExitError || !strings.Contains(r.stderr, "refused by the hub: the mission is not of this machine") {
		t.Fatalf("ask --wait: %+v", r)
	}

	r = ink(refusingDaemon(t, 0), nil, "/", "", "answer", refusedID)
	if r.code != clikit.ExitError || !strings.Contains(r.stdout, "refused by the hub") || !strings.Contains(r.stderr, "was refused by the hub") {
		t.Fatalf("answer: %+v", r)
	}
}
