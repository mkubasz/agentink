package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deleteactivity"
	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	agentsmodule "github.com/mkubasz/agentink/internal/agents/module"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/agents/reviewchanges"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
	"github.com/mkubasz/agentink/internal/app/knowledgebridge"
	"github.com/mkubasz/agentink/internal/app/runtimenotify"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	inboxmodule "github.com/mkubasz/agentink/internal/inbox/module"
	"github.com/mkubasz/agentink/internal/ink/ingestink"
	inkmodule "github.com/mkubasz/agentink/internal/ink/module"
	knowledgedomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	knowledgemodule "github.com/mkubasz/agentink/internal/knowledge/module"
	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	ordersmodule "github.com/mkubasz/agentink/internal/orders/module"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/outbox"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	projectsmodule "github.com/mkubasz/agentink/internal/projects/module"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmodule "github.com/mkubasz/agentink/internal/scout/module"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	specflowmodule "github.com/mkubasz/agentink/internal/specflow/module"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
	stewardchat "github.com/mkubasz/agentink/internal/steward/chat"
	stewardmodule "github.com/mkubasz/agentink/internal/steward/module"
	worlddomain "github.com/mkubasz/agentink/internal/worlds/domain"
	worldsmodule "github.com/mkubasz/agentink/internal/worlds/module"
)

// ProfileRuntime is the world of one profile (INK-69, ADR 0070): its event store,
// bus, index, projections, modules, workers and the panel's SSE stream. The hub
// opens one per tenancy.Scope through a tenancy.Registry; today only the default
// scope exists and the on-disk layout is unchanged (migration is slices M1 to M4).
//
// New builds the stores and the empty shells (the Opener); the composition root
// then wires modules and workers into it, because they need host-level parts too.
type ProfileRuntime struct {
	scope        tenancy.Scope
	profilePaths layout.Profile
	record       layout.ProfileRecord // profile.json as read or created at open

	store *eventlog.Store
	duck  *duckindex.Index
	bus   *bus.Bus
	sse   *httpapi.SSEBroker

	registry       *projdomain.Registry
	modules        *projdomain.ModuleMaps
	projectsModule *projectsmodule.Module
	worldsModule   *worldsmodule.Module
	scoutModule    *scoutmodule.Module
	scoutExps      *scoutdomain.Expeditions
	inkModule      *inkmodule.Module
	ingest         *ingestink.Handler

	inbox       *inboxdomain.Inbox
	questions   *inboxdomain.Questions
	inboxModule *inboxmodule.Module

	agentsModule  *agentsmodule.Module
	missions      *mission.Missions
	reviews       *review.Reviews
	dispatch      *dispatchmission.Handler
	watchMissions *watchmissions.Worker
	reviewChanges *reviewchanges.Handler
	deliver       *deliveranswer.Worker
	deliverOutbox *outbox.Executor
	hostLink      *hostlink.Handler
	branches      *relaybranch.Handler // nil when the machines' port is off
	runtimeNotify *runtimenotify.Notifier

	activity       *activitylog.Store
	recordActivity *recordactivity.Handler
	recordChanges  *recordchanges.Handler
	deleteActivity *deleteactivity.Handler
	activityLive   *httpapi.SSEBroker

	stewardHandler   *stewardchat.Handler
	stewardModule    *stewardmodule.Module
	knowledgeStore   *knowledgedomain.Store
	knowledgeHandler *knowledgemanage.Handler
	knowledgeAuto    *knowledgebridge.AutoWorker
	knowledgeModule  *knowledgemodule.Module
	ordersStore      *ordersdomain.Store
	ordersHandler    *ordersmanage.Handler
	ordersModule     *ordersmodule.Module

	specstore      *specdomain.Store
	workflowLib    *workflowkit.WorkflowLibrary
	specflowModule *specflowmodule.Module
	scanner        *syncworkspace.Scanner

	onClose func(step string) // tests only: records the order Close releases things in

	once sync.Once
	err  error
}

// ErrProfileNotFound says a request or an open named a profile that does not exist. Only
// creating a profile (slice H5) makes one; an open never does (Q9 = A).
var ErrProfileNotFound = layout.ErrProfileNotFound

// errProfileNotComposed is the Opener's answer for a profile that exists on disk but that this
// build cannot compose yet: wiring a second profile's modules is slice H5.
var errProfileNotComposed = errors.New("app: only the default profile is composed until slice H5")

// profileOpener is the tenancy.Opener of the hub. It resolves the scope's paths with the layout
// package and opens that profile's stores there. The default profile is created on first use;
// any other profile must already exist (it has a profile.json) and no open creates a directory.
func profileOpener(cfg config.Config, logger *slog.Logger) tenancy.Opener[*ProfileRuntime] {
	return func(_ context.Context, scope tenancy.Scope) (*ProfileRuntime, error) {
		paths, err := layout.NewProfile(cfg.DataDir, scope)
		if err != nil {
			return nil, fmt.Errorf("app: %w", err)
		}

		record, err := profileRecord(paths, scope)
		if err != nil {
			return nil, err
		}

		if scope != tenancy.DefaultScope() {
			return nil, fmt.Errorf("%w: %s/%s", errProfileNotComposed, scope.User, scope.Profile)
		}

		events, duck, err := openProfileStores(paths, cfg, logger)
		if err != nil {
			return nil, err
		}

		p := &ProfileRuntime{
			scope: scope, profilePaths: paths, record: record, store: events, duck: duck,
			missions:  mission.NewMissions(),
			reviews:   review.NewReviews(),
			specstore: specdomain.NewStore(),
			sse:       httpapi.NewSSEBroker(),
		}
		p.bus = bus.New(events, logger)
		p.runtimeNotify = runtimenotify.New(p.sse)

		return p, nil
	}
}

// profileRecord reads the profile's profile.json. The default profile gets one on first use; any
// other profile without one is not found, and nothing is written for it.
func profileRecord(paths layout.Profile, scope tenancy.Scope) (layout.ProfileRecord, error) {
	rec, err := paths.ReadRecord()
	if err == nil {
		return rec, nil
	}

	if !errors.Is(err, ErrProfileNotFound) || scope != tenancy.DefaultScope() {
		return layout.ProfileRecord{}, err
	}

	now := time.Now()
	rec = paths.NewRecord(eventlog.NewID(now), worlddomain.DefaultWorld, now)

	if err := paths.WriteRecord(rec); err != nil {
		return layout.ProfileRecord{}, fmt.Errorf("app: %w", err)
	}

	return rec, nil
}

// openProfileStores opens the profile's event log and its disposable index.
func openProfileStores(paths layout.Profile, cfg config.Config, logger *slog.Logger) (*eventlog.Store, *duckindex.Index, error) {
	events, err := eventlog.OpenStore(paths.Dir())
	if err != nil {
		return nil, nil, err
	}

	// Refuse a log written by a newer binary before anything else touches it.
	if err := events.CheckVersions(); err != nil {
		_ = events.Close()

		return nil, nil, fmt.Errorf("app: event log: %w", err)
	}

	duck, err := duckindex.OpenWith(context.Background(), paths.IndexDB(), logger,
		duckindex.Limits{MemoryLimit: cfg.DuckMemoryLimit, Threads: cfg.DuckThreads})
	if err != nil {
		_ = events.Close()

		return nil, nil, err
	}

	return events, duck, nil
}

// busy says whether the profile does work no request shows: a mission that is queued, launching or
// running. Such a runtime is never closed as idle (Q6 = A).
func (p *ProfileRuntime) busy() bool {
	return p.missions != nil && (p.missions.ActiveCount() > 0 || p.missions.InFlightCount() > 0)
}

func (p *ProfileRuntime) step(name string) {
	if p.onClose != nil {
		p.onClose(name)
	}
}

// quiesce stops what feeds live panel streams. App.Close calls it first, as the
// hub always stopped streams before anything else.
func (p *ProfileRuntime) quiesce() {
	p.runtimeNotify.Close()
	p.sse.Close()
}

// Close releases the index and the store, in that order. It is idempotent. Workers
// and modules are stopped by App.Close before it runs, because they reach host
// parts; moving them here is slice H3 (idle close).
func (p *ProfileRuntime) Close() error {
	p.once.Do(func() {
		var errs []error

		if p.duck != nil {
			errs = append(errs, p.duck.Close())
			p.step("index")
		}

		if p.store != nil {
			errs = append(errs, p.store.Close())
			p.step("store")
		}

		p.err = errors.Join(errs...)
	})

	return p.err
}
