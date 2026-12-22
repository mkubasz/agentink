package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	sseSubBuffer = 256
	sseKeepAlive = 25 * time.Second
)

type sseSubscriber struct {
	ch      chan api.EventStreamMessage
	project string
	subject string
}

// SSEBroker fans out live hub events to connected GET /v1/events clients.
// Filtering by project/subject happens before buffering so bursts from other
// missions never overflow a scoped stream. Publishing never blocks on slow
// consumers, and Close immediately terminates active streams so agentink-service shuts
// down without waiting for HTTP write timeouts.
type SSEBroker struct {
	mu     sync.Mutex
	closed bool
	nextID uint64
	subs   map[uint64]sseSubscriber
}

// NewSSEBroker constructs a live event broker.
func NewSSEBroker() *SSEBroker {
	return &SSEBroker{subs: map[uint64]sseSubscriber{}}
}

// Publish broadcasts msg to every matching connected subscriber without blocking.
func (b *SSEBroker) Publish(msg api.EventStreamMessage) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	for _, sub := range b.subs {
		if !matchesStreamFilter(msg, sub.project, sub.subject) {
			continue
		}

		select {
		case sub.ch <- msg:
		default:
		}
	}
}

// Close closes every subscriber channel so active ServeHTTP handlers return.
func (b *SSEBroker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	b.closed = true

	for id, sub := range b.subs {
		close(sub.ch)
		delete(b.subs, id)
	}
}

func (b *SSEBroker) subscribe(project, subject string) (uint64, chan api.EventStreamMessage, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return 0, nil, false
	}

	b.nextID++
	id := b.nextID
	ch := make(chan api.EventStreamMessage, sseSubBuffer)
	b.subs[id] = sseSubscriber{ch: ch, project: project, subject: subject}

	return id, ch, true
}

func (b *SSEBroker) unsubscribe(id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if sub, ok := b.subs[id]; ok {
		delete(b.subs, id)
		close(sub.ch)
	}
}

// ServeHTTP streams matching events over Server-Sent Events (GET /v1/events).
// Optional query parameters: project, subject.
func (b *SSEBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, http.StatusInternalServerError, errors.New("httpapi: streaming unsupported"))

		return
	}

	// Clear the server-level WriteTimeout for this long-lived stream.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	project := r.URL.Query().Get("project")
	subject := r.URL.Query().Get("subject")

	subID, ch, ok := b.subscribe(project, subject)
	if !ok {
		WriteError(w, http.StatusServiceUnavailable, errors.New("httpapi: event stream closed"))

		return
	}
	defer b.unsubscribe(subID)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprint(w, ": connected\n\n")

	flusher.Flush()

	b.streamLoop(w, r, flusher, ch)
}

func (b *SSEBroker) streamLoop(w http.ResponseWriter, r *http.Request, flusher http.Flusher, ch <-chan api.EventStreamMessage) {
	ticker := time.NewTicker(sseKeepAlive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}

			if !writeSSEEvent(w, flusher, msg) {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}

			flusher.Flush()
		}
	}
}

func matchesStreamFilter(msg api.EventStreamMessage, project, subject string) bool {
	if project != "" && msg.Project != project {
		return false
	}

	if subject != "" && msg.Subject != subject {
		return false
	}

	return true
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, msg api.EventStreamMessage) bool {
	payload, err := json.Marshal(msg)
	if err != nil {
		return true
	}

	if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", msg.ID, msg.Type, payload); err != nil {
		return false
	}

	flusher.Flush()

	return true
}
