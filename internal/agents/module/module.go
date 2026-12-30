// Package module wires the agents context: its projections, the live reactions
// of its workers, its HTTP routes and the order its workers stop in (ADR 0052).
// It is the only package of the context that knows which slices exist; the
// slices stay unaware of each other.
//
// The slices themselves are built by internal/app, because they need hub-wide
// things this package may not import (the runtime, the hosts link, the module
// maps). The app hands them over once with Attach.
package module

import (
	"context"
	"net/http"
	"sync"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Dispatcher is the dispatch slice: the mission launch and control routes, the
// wake events it reacts to, and a bounded queue it drains on Close.
type Dispatcher interface {
	HandleList(http.ResponseWriter, *http.Request)
	HandlePreview(http.ResponseWriter, *http.Request)
	HandleLaunch(http.ResponseWriter, *http.Request)
	HandleRegister(http.ResponseWriter, *http.Request)
	HandleFocus(http.ResponseWriter, *http.Request)
	HandleSendInput(http.ResponseWriter, *http.Request)
	HandleStop(http.ResponseWriter, *http.Request)
	HandleFinish(http.ResponseWriter, *http.Request)
	HandleReopen(http.ResponseWriter, *http.Request)
	HandleRequeue(http.ResponseWriter, *http.Request)
	HandleRelease(http.ResponseWriter, *http.Request)
	HandleEvent(context.Context, eventlog.Envelope) error
	Close()
}

// HandleWorker is a background worker that reacts through Handle.
type HandleWorker interface {
	Handle(context.Context, eventlog.Envelope) error
	Close()
}

// EventWorker is a background worker that reacts through HandleEvent.
type EventWorker interface {
	HandleEvent(context.Context, eventlog.Envelope) error
	Close()
}

// Branches are the panel's buttons of a held or failed branch. The relay that
// owns them belongs to another context, so the app passes them in.
type Branches interface {
	HandleRelease(http.ResponseWriter, *http.Request)
	HandleDrop(http.ResponseWriter, *http.Request)
}

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Deps is what the module needs from the rest of the hub when it is built.
type Deps struct {
	// Guard wraps the TCP routes that start missions or read host files
	// (ADR 0013); nil lets them through unwrapped.
	Guard func(http.Handler) http.Handler
	// LaunchEnabled turns on the dispatcher's reaction to wake events.
	LaunchEnabled bool

	Refs     *runtime.Refs
	Missions *mission.Missions
	Reviews  *review.Reviews

	// Bus is what the slices that emit events publish to.
	Bus Publisher
	// LastLook records what a mission changed before its directory is removed.
	LastLook func(context.Context, api.MissionView)
	// MissionChanges serves GET /v1/missions/{id}/changes. It reads the
	// mission's repository, which stays with the app.
	MissionChanges http.Handler

	// Files are the workspace file routes (attachments, file content and
	// search, folder picker, project install).
	Files FileHandlers

	// Resume serves GET /v1/missions/{id}/resume. It reads the activity log and
	// the index, which stay with the app.
	Resume http.Handler
}

// Slices are the slices the app builds and hands to the module.
type Slices struct {
	// Deliver types answers back into the agents that asked (required).
	Deliver HandleWorker
	// ReviewChanges delivers a finished review to the mission's agent. It types
	// into sessions through Dispatch, so it stops first.
	ReviewChanges ReviewChanges
	// Watch is nil unless mission launch is on and a runtime exists.
	Watch HandleWorker
	// Dispatch launches and controls missions.
	Dispatch Dispatcher
	// RecordChanges looks at a mission's folders once the missions have ended.
	RecordChanges EventWorker
	// Branches is nil when the machines' port is off.
	Branches Branches
	// RecordActivity, DeleteActivity and ActivityLive serve the per-mission
	// activity timeline; the broker is closed by the app, not here.
	RecordActivity RecordActivity
	DeleteActivity http.Handler
	ActivityLive   http.Handler
}

// Module is the agents context.
type Module struct {
	deps   Deps
	guard  func(http.Handler) http.Handler
	slices Slices

	worktree http.Handler

	closeOnce sync.Once
}

// New builds the module. The slices come later through Attach.
func New(d Deps) *Module {
	guard := d.Guard
	if guard == nil {
		guard = func(next http.Handler) http.Handler { return next }
	}

	return &Module{deps: d, guard: guard, worktree: newWorktreeCleaner(d)}
}

// Attach hands over the slices. Call it once, before RegisterReactions and
// RegisterRoutes.
func (m *Module) Attach(s Slices) { m.slices = s }

// RegisterProjections subscribes the context's three read models.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return m.deps.Refs.Apply(e) })
	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return m.deps.Missions.Apply(e) })
	b.Subscribe("agents.reviews", func(_ context.Context, e eventlog.Envelope) error { return m.deps.Reviews.Apply(e) })
}

// RegisterReactions attaches the live side effects with bus.React, never
// Subscribe, so a restart does not replay them. The order is the one the hub
// always used: delivery, watching, dispatch, review, change recording.
func (m *Module) RegisterReactions(b *bus.Bus) {
	s := m.slices

	b.React("agents.deliveranswer", s.Deliver.Handle, runtime.EventConfirmed, mission.EventBatchConfirmed)

	if s.Watch != nil {
		b.React("agents.watchmissions", s.Watch.Handle, mission.EventMissionRunning, mission.EventMissionReopened)
	}

	if m.deps.LaunchEnabled {
		b.React("agents.dispatchmission", s.Dispatch.HandleEvent, dispatchmission.WakeEvents()...)
	}

	b.React("agents.reviewchanges", s.ReviewChanges.HandleEvent, review.EventReviewFinished)
	b.React("agents.recordchanges", s.RecordChanges.HandleEvent, mission.EventMissionLaunching, mission.EventMissionRunning,
		mission.EventMissionReopened, mission.EventMissionFinished, mission.EventMissionFailed, mission.EventMissionStopped)
}

// Close stops the workers in the order the hub needs. It is idempotent, and a
// module that was never attached has nothing to stop.
func (m *Module) Close() error {
	m.closeOnce.Do(func() {
		s := m.slices

		if s.Deliver != nil {
			s.Deliver.Close()
		}

		// Before the dispatcher: it types into and reopens sessions through it.
		if s.ReviewChanges != nil {
			s.ReviewChanges.Close()
		}

		if s.Watch != nil {
			s.Watch.Close()
		}

		if s.Dispatch != nil {
			s.Dispatch.Close()
		}

		// After what ends missions: it looks at their folders once more.
		if s.RecordChanges != nil {
			s.RecordChanges.Close()
		}
	})

	return nil
}
