// Package runtimenotify publishes the throttled, SSE-only MissionRuntimeUpdated
// nudge that tells the panel a mission's subagent or shell telemetry changed. It
// was split out of internal/app (INK-53).
package runtimenotify

import (
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	minInterval = 400 * time.Millisecond
	eventType   = "MissionRuntimeUpdated"
)

// Notifier throttles the nudges per mission.
type Notifier struct {
	sse      *httpapi.SSEBroker
	mu       sync.Mutex
	notified map[string]time.Time
	timers   map[string]*time.Timer
	pending  map[string]pending
	closed   bool
}

// New is a Notifier that publishes on sse.
func New(sse *httpapi.SSEBroker) *Notifier { return &Notifier{sse: sse} }

type pending struct {
	project string
	at      time.Time
}

// Notify publishes a throttled, SSE-only MissionRuntimeUpdated
// nudge when a running mission's active subagent or shell telemetry changes
// (never persisted to events.jsonl and bounded so bursts never flood SSE).
// Any update suppressed inside the 400ms window schedules a single trailing
// flush timer so final state transitions are never dropped (ADR 0023).
func (n *Notifier) Notify(missionID, project string, at time.Time) {
	if n.sse == nil || strings.TrimSpace(missionID) == "" {
		return
	}

	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}

	if !n.tryAcquireRuntimeNotify(missionID, project, now, at) {
		return
	}

	n.publishMissionRuntimeSSE(missionID, project, now, at)
}

func (n *Notifier) tryAcquireRuntimeNotify(missionID, project string, now, at time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.closed {
		return false
	}

	if n.notified == nil {
		n.notified = map[string]time.Time{}
	}

	if last, ok := n.notified[missionID]; ok && now.Sub(last) < minInterval {
		n.scheduleMissionRuntimeFlushLocked(missionID, project, now, at, last)

		return false
	}

	if t, ok := n.timers[missionID]; ok {
		t.Stop()
		delete(n.timers, missionID)
	}

	delete(n.pending, missionID)
	n.notified[missionID] = now
	n.pruneRuntimeNotifiedLocked(now)

	return true
}

func (n *Notifier) scheduleMissionRuntimeFlushLocked(missionID, project string, now, at, last time.Time) {
	if n.pending == nil {
		n.pending = map[string]pending{}
	}

	if n.timers == nil {
		n.timers = map[string]*time.Timer{}
	}

	n.pending[missionID] = pending{project: project, at: at.UTC()}

	if _, scheduled := n.timers[missionID]; !scheduled {
		wait := max(minInterval-now.Sub(last), time.Millisecond)
		n.timers[missionID] = time.AfterFunc(wait, func() {
			n.flushMissionRuntime(missionID)
		})
	}
}

func (n *Notifier) pruneRuntimeNotifiedLocked(now time.Time) {
	if len(n.notified) <= 256 {
		return
	}

	for id, ts := range n.notified {
		if now.Sub(ts) > time.Minute {
			delete(n.notified, id)
		}
	}
}

func (n *Notifier) flushMissionRuntime(missionID string) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()

		return
	}

	delete(n.timers, missionID)

	pending, ok := n.pending[missionID]
	delete(n.pending, missionID)

	if !ok {
		n.mu.Unlock()

		return
	}

	now := time.Now().UTC()
	n.notified[missionID] = now
	n.mu.Unlock()

	n.publishMissionRuntimeSSE(missionID, pending.project, now, pending.at)
}

func (n *Notifier) publishMissionRuntimeSSE(missionID, project string, now, at time.Time) {
	if n.sse == nil {
		return
	}

	n.sse.Publish(api.EventStreamMessage{
		ID:      eventlog.NewID(now),
		Type:    eventType,
		Project: mission.StreamProject(project),
		Subject: "mission/" + missionID,
		At:      at.UTC(),
	})
}

// Close stops the pending flush timers; later nudges are dropped.
func (n *Notifier) Close() {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.closed = true

	for id, t := range n.timers {
		t.Stop()
		delete(n.timers, id)
	}

	clear(n.pending)
}
