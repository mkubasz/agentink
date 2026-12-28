package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const (
	bridgeQueue   = 256
	bridgeTimeout = 5 * time.Second
	// channelActorPrefix marks an answer that came through the session channel itself; the
	// channel already made its own answer_recorded event for it.
	channelActorPrefix = "channel:"
)

// sessionBridge is the first domain event bridged onto the session channel: a question
// confirmed by any source other than the channel (the browser panel, the CLI, the e-ink reader,
// a batch) becomes `answer_recorded` on the profile's channel log. It is a live reaction
// (bus.React, never replayed at start, so a restart cannot re-emit old confirmations) on a
// bounded queue with one worker that App.Close drains. Delivery is at most once: an event that
// finds the hub already closed is logged and dropped, and a device refetches its inbox when it
// reconnects.
type sessionBridge struct {
	hub    *session.Hub
	logger *slog.Logger
	queue  chan eventlog.Envelope
	done   chan struct{}

	mu     sync.Mutex
	closed bool
}

func newSessionBridge(hub *session.Hub, logger *slog.Logger) *sessionBridge {
	b := &sessionBridge{hub: hub, logger: logger, queue: make(chan eventlog.Envelope, bridgeQueue), done: make(chan struct{})}

	go b.run()

	return b
}

// Handle is the bus reaction for AnswerConfirmed: it queues the event and never blocks the publisher.
func (b *sessionBridge) Handle(_ context.Context, e eventlog.Envelope) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil
	}

	select {
	case b.queue <- e:
	default:
		b.logger.Warn("session bridge queue full, answer not announced", "question", e.Subject)
	}

	return nil
}

func (b *sessionBridge) run() {
	defer close(b.done)

	for e := range b.queue {
		b.announce(e)
	}
}

func (b *sessionBridge) announce(e eventlog.Envelope) {
	var doc struct {
		QuestionID  string `json:"question_id"`
		QuestionRev int    `json:"question_rev"`
		Source      struct {
			Actor string `json:"actor"`
		} `json:"source"`
	}

	if err := json.Unmarshal(e.Data, &doc); err != nil || doc.QuestionID == "" || doc.QuestionRev < 1 {
		return
	}

	if strings.HasPrefix(doc.Source.Actor, channelActorPrefix) {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), bridgeTimeout)
	defer cancel()

	if err := b.hub.RecordAnswer(ctx, tenancy.DefaultScope(), doc.QuestionID, doc.QuestionRev); err != nil {
		b.logger.Warn("session bridge: answer not announced", "question", doc.QuestionID, "err", err)
	}
}

// Close stops taking events and waits until the queue is drained. It is safe to call twice.
func (b *sessionBridge) Close() {
	b.mu.Lock()

	if !b.closed {
		b.closed = true

		close(b.queue)
	}

	b.mu.Unlock()

	<-b.done
}
