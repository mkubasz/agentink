// Package app is agentinkd's composition root: it opens the store, builds the bus
// and the projections, replays the logs, wires the slices to routes, and
// exposes the handler and the lifecycle. cmd/agentinkd is a thin shell over it.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deleteactivity"
	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	agentsmodule "github.com/mkubasz/agentink/internal/agents/module"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/agents/reviewchanges"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
	"github.com/mkubasz/agentink/internal/app/installer"
	"github.com/mkubasz/agentink/internal/app/resume"
	"github.com/mkubasz/agentink/internal/app/runtimenotify"
	"github.com/mkubasz/agentink/internal/app/scoutlauncher"
	"github.com/mkubasz/agentink/internal/app/workspace"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	hostsmodule "github.com/mkubasz/agentink/internal/hosts/module"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	inboxmodule "github.com/mkubasz/agentink/internal/inbox/module"
	inkdomain "github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/ink/ingestink"
	inkmodule "github.com/mkubasz/agentink/internal/ink/module"
	"github.com/mkubasz/agentink/internal/ink/publishpage"
	knowledgedomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	knowledgemodule "github.com/mkubasz/agentink/internal/knowledge/module"
	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	ordersmodule "github.com/mkubasz/agentink/internal/orders/module"
	pagesdomain "github.com/mkubasz/agentink/internal/pages/domain"
	"github.com/mkubasz/agentink/internal/pages/renderpage"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/outbox"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	"github.com/mkubasz/agentink/internal/platform/webdav"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	projectsmodule "github.com/mkubasz/agentink/internal/projects/module"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmanage "github.com/mkubasz/agentink/internal/scout/manage"
	scoutmodule "github.com/mkubasz/agentink/internal/scout/module"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	specflowmodule "github.com/mkubasz/agentink/internal/specflow/module"
	"github.com/mkubasz/agentink/internal/specflow/obsidianbackup"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
	stewardchat "github.com/mkubasz/agentink/internal/steward/chat"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
	stewardmodule "github.com/mkubasz/agentink/internal/steward/module"
	worldsmodule "github.com/mkubasz/agentink/internal/worlds/module"
)

// App is a running hub without its listener.
type App struct {
	cfg              config.Config
	version          string
	store            *eventlog.Store
	duck             *duckindex.Index
	bus              *bus.Bus
	registry         *projdomain.Registry
	modules          *projdomain.ModuleMaps
	workspace        *workspace.Service
	installer        *installer.Installer
	resume           *resume.Service
	projectsModule   *projectsmodule.Module
	worldsModule     *worldsmodule.Module
	scoutModule      *scoutmodule.Module
	inkModule        *inkmodule.Module
	inbox            *inboxdomain.Inbox
	questions        *inboxdomain.Questions
	inboxModule      *inboxmodule.Module
	agentsModule     *agentsmodule.Module
	devices          *inkdomain.Devices
	agentRefs        *agentruntime.Refs
	missions         *mission.Missions
	reviews          *review.Reviews
	profiles         *agentprofiles.Catalog
	skills           *agentprofiles.SkillsCatalog
	runtime          agentruntime.Runtime
	dispatch         *dispatchmission.Handler
	watchMissions    *watchmissions.Worker
	reviewChanges    *reviewchanges.Handler
	scoutExps        *scoutdomain.Expeditions
	activity         *activitylog.Store
	recordActivity   *recordactivity.Handler
	recordChanges    *recordchanges.Handler
	deleteActivity   *deleteactivity.Handler
	activityLive     *httpapi.SSEBroker
	scoutVault       *scoutdomain.EquipmentVault
	stewardVault     *stewardvault.Vault
	stewardHandler   *stewardchat.Handler
	stewardModule    *stewardmodule.Module
	knowledgeStore   *knowledgedomain.Store
	knowledgeHandler *knowledgemanage.Handler
	knowledgeAuto    *knowledgeAutoWorker
	knowledgeModule  *knowledgemodule.Module
	ordersStore      *ordersdomain.Store
	ordersHandler    *ordersmanage.Handler
	ordersModule     *ordersmodule.Module
	specstore        *specdomain.Store
	workflowLib      *workflowkit.WorkflowLibrary
	specflowModule   *specflowmodule.Module
	scanner          *syncworkspace.Scanner
	deliver          *deliveranswer.Worker
	deliverOutbox    *outbox.Executor
	ingest           *ingestink.Handler
	share            *webdav.Handler
	sse              *httpapi.SSEBroker
	health           *httpapi.HealthHandler
	mux              *http.ServeMux
	webMux           *http.ServeMux
	logger           *slog.Logger
	render           string // "on", or why rendering is off
	webdavURL        string // what readers use, or why the share is off
	httpURL          string // local browser panel URL, or "off"
	hosts            *hostsdomain.Hosts
	hostsModule      *hostsmodule.Module
	enroll           *enrollhost.Handler
	hostLink         *hostlink.Handler
	branches         *relaybranch.Handler // nil when the machines' port is off
	hostAddr         string               // the machines' port, empty when it is off
	runtimeNotify    *runtimenotify.Notifier
	closeOnce        sync.Once
	bearerMu         sync.Mutex
	bearer           *httpapi.Bearer
	sessionsMu       sync.Mutex
	sessions         *session.Hub
	closeErr         error
}

// New opens the store, replays every project's log into the projections and
// wires the routes. Close releases the store.
func New(cfg config.Config, version string, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	st, err := openHubStores(cfg, logger)
	if err != nil {
		return nil, err
	}

	a := &App{
		cfg: cfg, version: version, store: st.events, duck: st.duck,
		workspace: workspace.New(), installer: installer.New(), resume: resume.New(), logger: logger,
		agentRefs:    agentruntime.NewRefs(),
		missions:     mission.NewMissions(),
		reviews:      review.NewReviews(),
		profiles:     st.profiles,
		skills:       st.skills,
		scoutVault:   st.scoutVault,
		stewardVault: st.stewardVault,
		specstore:    specdomain.NewStore(),
		sse:          httpapi.NewSSEBroker(),
		mux:          http.NewServeMux(),
		webMux:       http.NewServeMux(),
	}

	a.missions.UseProfiles(st.profiles)
	a.bus = bus.New(st.events, logger)
	a.runtimeNotify = runtimenotify.New(a.sse)
	a.projectsModule = projectsmodule.New(projectsmodule.Deps{
		Bus: a.bus,
		WorkflowLookup: func(slug string) (api.WorkflowDefinition, bool) {
			pw := a.specstore.Workflow(slug)
			if len(pw.Definition.Stages) == 0 {
				return api.WorkflowDefinition{}, false
			}

			return pw.Definition, true
		},
		Shipped: a.workspace.HandleShippedModules,
	})
	a.registry, a.modules = a.projectsModule.Registry(), a.projectsModule.Modules()
	a.inboxModule = inboxmodule.New(inboxmodule.Deps{
		Bus: a.bus, Projects: a.registry,
		PlanLookup: a.specstore.PlanIDForSpec,
		CanRetry:   a.canRetryDelivery,
		Query: func(ctx context.Context, f inboxdomain.InboxFilter) ([]api.InboxRow, error) {
			rows, err := a.duck.QueryInbox(ctx, duckindex.InboxQuery{
				Project: f.Project, Status: f.Status, SpecID: f.SpecID, MissionID: f.MissionID, RoundID: f.RoundID,
				PlanID: f.PlanID, Area: f.Area, Tag: f.Tag,
			})
			if err != nil {
				a.logger.Warn("duckindex inbox query failed, falling back to memory", "err", err)
			}

			return rows, err
		},
	})
	a.inbox, a.questions = a.inboxModule.Inbox(), a.inboxModule.Questions()
	a.agentsModule = agentsmodule.New(agentsmodule.Deps{
		Guard:         a.launchGuard,
		LaunchEnabled: a.cfg.EnableAgentLaunch,
		Refs:          a.agentRefs, Missions: a.missions, Reviews: a.reviews,
		Bus:            a.bus,
		LastLook:       a.workspace.LastLookAtChanges,
		MissionChanges: http.HandlerFunc(a.workspace.HandleMissionChanges),
		Files: agentsmodule.FileHandlers{
			Upload:         http.HandlerFunc(a.workspace.HandleUploadAttachment),
			Attachment:     http.HandlerFunc(a.workspace.HandleGetAttachment),
			Content:        http.HandlerFunc(a.workspace.HandleGetFileContent),
			Search:         http.HandlerFunc(a.workspace.HandleSearchFiles),
			PickFolder:     http.HandlerFunc(a.installer.HandlePickFolder),
			InstallProject: http.HandlerFunc(a.installer.HandleInstallProject),
		},
		Resume: http.HandlerFunc(a.resume.HandleMissionResume),
	})
	a.health = newHealthHandler(cfg.DataDir, st.duck, logger)
	a.newScoutWorldsInk(cfg, logger)
	a.specflowModule = specflowmodule.New(specflowmodule.Deps{
		Bus: a.bus, Projects: a.registry, Index: a.duck,
		Questions:         specQuestionsAdapter{qs: a.questions, store: a.specstore},
		Store:             a.specstore,
		WorkflowDir:       filepath.Join(cfg.DataDir, "workflows"),
		OnChanged:         a.notifySpecsRescanned,
		SyncSkills:        a.installer.HandleSyncProjectWorkflowSkills,
		ProjectRegistered: projdomain.EventRegistered,
		Backup:            a.obsidianBackup(),
		Logger:            logger,
	})
	a.scanner, a.workflowLib = a.specflowModule.Scanner(), a.specflowModule.Library()
	a.installer.Attach(installer.Deps{
		Registry: a.registry, Scanner: a.scanner, Library: a.workflowLib, InkBin: a.inkBin, Logger: a.logger,
	})
	a.newHostsModule(logger)

	if err := a.wire(); err != nil {
		_ = a.Close()

		return nil, err
	}

	if err := a.knowledgeHandler.SyncToDuckDB(context.Background()); err != nil {
		a.logger.Warn("knowledge sync to duckdb failed", "err", err)
	}

	if a.watchMissions != nil {
		a.watchMissions.ReconcileOnce(context.Background())
	}

	a.hydrateRunningMissionTelemetry()

	_ = a.scanner.ScanAll(context.Background())

	a.markHub(api.ActivityHubStarted)
	a.routes()

	return a, nil
}

// wire connects projections, live reactors and workers to the bus, then replays
// the log. Projections subscribe before the replay so that they see all of it.
func (a *App) wire() error {
	if err := a.wireShare(); err != nil {
		return err
	}

	a.subscribeProjections()

	if err := a.wireHosts(); err != nil {
		return err
	}

	a.wireRender()
	a.wireActivity()
	a.wireOptionalWorkers()
	a.wireReactors()

	if err := a.initKnowledge(); err != nil {
		return err
	}

	if err := a.initOrders(); err != nil {
		return err
	}

	a.knowledgeModule.RegisterReactions(a.bus)

	if err := a.replay(); err != nil {
		return err
	}

	if err := a.hostLink.Recover(context.Background()); err != nil {
		return err
	}

	a.resendHostAnswers(context.Background())
	a.recoverDelivery(context.Background())

	if a.branches != nil {
		a.branches.Start()
	}

	return nil
}

// newHostsModule builds the hosts module.
func (a *App) newHostsModule(logger *slog.Logger) {
	a.hostsModule = hostsmodule.New(hostsmodule.Deps{
		Bus: a.bus,
		Known: func(slug string) bool {
			_, err := a.registry.Get(slug)

			return err == nil
		},
		Missions: hostMissions{a},
		Addr:     func() string { return a.hostAddr },
		Logger:   logger,
	})
	a.hosts, a.enroll = a.hostsModule.Hosts(), a.hostsModule.Enroll()
}

// newScoutWorldsInk builds the scout, worlds and ink modules (ADR 0052).
func (a *App) newScoutWorldsInk(cfg config.Config, logger *slog.Logger) {
	a.worldsModule = worldsmodule.New(worldsmodule.Deps{Bus: a.bus, Guard: a.launchGuard})
	a.scoutModule = scoutmodule.New(scoutmodule.Deps{
		Bus:           a.bus,
		Projects:      a.registry,
		Vault:         a.scoutVault,
		Launcher:      scoutlauncher.Lazy{On: cfg.EnableAgentLaunch, Profiles: a.profiles, Runtime: func() agentruntime.Runtime { return a.runtime }},
		SandboxRunner: a.scoutSandboxRunner(),
		DataDir:       cfg.DataDir,
		SocketPath:    cfg.SocketPath,
		Guard:         a.launchGuard,
	})
	a.scoutExps = a.scoutModule.Expeditions()
	a.inkModule = inkmodule.New(inkmodule.Deps{
		Bus: a.bus, Logger: logger,
		Share:    func() publishpage.Share { return a.share },
		ShareURL: a.ShareURL,
	})
	a.devices, a.ingest = a.inkModule.Devices(), a.inkModule.Ingest()
}

func (a *App) subscribeProjections() {
	a.worldsModule.RegisterProjections(a.bus)
	a.projectsModule.RegisterProjections(a.bus)
	a.inboxModule.RegisterProjections(a.bus)
	a.inkModule.RegisterProjections(a.bus)
	a.agentsModule.RegisterProjections(a.bus)
	a.scoutModule.RegisterProjections(a.bus)
	a.bus.Subscribe("platform.duckindex", func(ctx context.Context, e eventlog.Envelope) error {
		if err := a.duck.ApplyEvent(ctx, e); err != nil {
			a.logger.Warn("duckindex apply failed", "type", e.Type, "id", e.ID, "err", err)
		}

		return nil
	})
}

func (a *App) wireReactors() {
	a.inkModule.RegisterReactions(a.bus)

	if a.cfg.SessionBridge == "on" { // off for a zero-value config, so tests never start the feed
		// The bus only rings the doorbell (ADR 0069): the profile's feed reads the project logs
		// after its durable cursor, so a full queue, a crash or a closed hub loses nothing.
		hub := a.SessionHub()
		a.bus.React("session.feed.doorbell", func(context.Context, eventlog.Envelope) error {
			hub.Wake(tenancy.DefaultScope())

			return nil
		}, session.FeedTypes()...)

		hub.Wake(tenancy.DefaultScope()) // catch up at start
	}

	a.bus.React("httpapi.sse", func(_ context.Context, e eventlog.Envelope) error {
		if strings.HasPrefix(e.Type, outbox.TypePrefix) {
			return nil // the outbox is the hub's own bookkeeping, never the panel's
		}

		msg := api.EventStreamMessage{ID: e.ID, Type: e.Type, Project: e.Project, Subject: e.Subject, At: e.At}
		if e.Type == agentruntime.EventDeliveryFailed {
			msg.Reason = extractDeliveryFailedReason(e.Data)
		}

		a.sse.Publish(msg)

		return nil
	})
	a.specflowModule.RegisterReactions(a.bus)
}

// hubStores is everything New reads from disk before it wires the hub.
type hubStores struct {
	events       *eventlog.Store
	duck         *duckindex.Index
	profiles     *agentprofiles.Catalog
	skills       *agentprofiles.SkillsCatalog
	scoutVault   *scoutdomain.EquipmentVault
	stewardVault *stewardvault.Vault
}

func openHubStores(cfg config.Config, logger *slog.Logger) (*hubStores, error) {
	events, err := eventlog.OpenStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	// Refuse a log written by a newer binary before anything else touches it.
	if err := events.CheckVersions(); err != nil {
		_ = events.Close()

		return nil, fmt.Errorf("app: event log: %w", err)
	}

	duck, err := duckindex.Open(context.Background(), filepath.Join(cfg.DataDir, "hub.duckdb"), logger)
	if err != nil {
		_ = events.Close()

		return nil, err
	}

	st := &hubStores{events: events, duck: duck}
	if err := st.loadCatalogs(cfg); err != nil {
		_ = duck.Close()
		_ = events.Close()

		return nil, err
	}

	return st, nil
}

func (st *hubStores) loadCatalogs(cfg config.Config) error {
	var err error

	if st.profiles, err = agentprofiles.LoadProfiles(cfg.ProfilesFile); err != nil {
		return err
	}

	if st.skills, err = agentprofiles.LoadSkills(cfg.SkillsFile, cfg.SkillDirs); err != nil {
		return err
	}

	st.scoutVault, st.stewardVault, err = openAuxiliaryVaults(cfg.DataDir, cfg.StewardOffline)

	return err
}

func openAuxiliaryVaults(dataDir string, stewardOffline bool) (*scoutdomain.EquipmentVault, *stewardvault.Vault, error) {
	scoutVault, err := scoutdomain.OpenEquipmentVault(filepath.Join(dataDir, "scout-equipment.json"))
	if err != nil {
		return nil, nil, err
	}

	var lookPath func(string) (string, error)
	if stewardOffline {
		lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	}

	stewardVault, err := stewardvault.OpenVault(filepath.Join(dataDir, "steward.json"), lookPath)
	if err != nil {
		return nil, nil, err
	}

	return scoutVault, stewardVault, nil
}

func newHealthHandler(dataDir string, duck *duckindex.Index, logger *slog.Logger) *httpapi.HealthHandler {
	return httpapi.NewHealthHandler([]httpapi.DependencyCheck{
		{
			Name: "eventlog",
			Check: func(context.Context) error {
				info, err := os.Stat(dataDir)
				if err != nil {
					return err
				}

				if !info.IsDir() {
					return fmt.Errorf("app: data dir %q is not a directory", dataDir)
				}

				return nil
			},
		},
		{
			Name:  "duckdb",
			Check: duck.Ping,
		},
	}, logger)
}

// wireShare builds the readers' WebDAV tree under <data>/dav and hands every
// upload to ingestink; the listener itself is the daemon's (see ShareHandler).
func (a *App) wireShare() error {
	share, err := webdav.New(filepath.Join(a.cfg.DataDir, "dav"), a.devices, inkdomain.Allowed, a.onPut, webdav.DefaultMaxUpload)
	if err != nil {
		return err
	}

	a.share = share

	switch {
	case a.cfg.WebDAVListen == config.WebDAVOff:
		a.webdavURL = "off"
	case a.cfg.WebDAVURL != "":
		a.webdavURL = a.cfg.WebDAVURL
	default:
		a.webdavURL = "http://" + a.cfg.WebDAVListen + "/Ink/"
	}

	return nil
}

// onPut is the share's hook: an upload is ink until ingestink says otherwise.
func (a *App) onPut(p webdav.Put) {
	up := ingestink.Upload{Project: p.Project, Device: p.Device.Name, Rel: p.Rel, Path: p.Path, Size: p.Size, Source: "webdav", At: p.At}

	if err := a.ingest.Ingest(context.Background(), up); err != nil && !errors.Is(err, ingestink.ErrIgnored) {
		a.logger.Error("ingest from share failed", "project", p.Project, "file", p.Rel, "err", err)
	}
}

// RestoreMissions goes on with the missions that waited when the hub went down. Call it
// once the listeners are bound: only then is this the one hub of its data folder.
func (a *App) RestoreMissions() { a.dispatch.Restore() }

// HasWatchers reports whether any sync folders are configured for Watch.
func (a *App) HasWatchers() bool { return len(a.cfg.Watch) > 0 }

// Watch polls the configured sync folders until ctx is done (spec 3.2b). It
// returns at once when none is configured.
func (a *App) Watch(ctx context.Context) {
	if len(a.cfg.Watch) == 0 {
		return
	}

	folders := make([]ingestink.Folder, 0, len(a.cfg.Watch))
	for _, w := range a.cfg.Watch {
		folders = append(folders, ingestink.Folder{Device: w.Device, Root: w.Path})
		a.logger.Info("watching sync folder", "device", w.Device, "path", w.Path)
	}

	ingestink.NewWatcher(a.ingest, folders, 0, a.logger).Run(ctx)
}

// WatchSpecs polls every project's docs/specs and docs/plans and rescans one
// whose files changed, nudging the panel over SSE (INK-8 R14) until ctx is done.
func (a *App) WatchSpecs(ctx context.Context) {
	watchspecs.New(a.registry, a.scanner, a.specstore, a.notifySpecsRescanned, 0, a.logger).Run(ctx)
}

// ShareHandler is the readers' WebDAV tree, served by agentinkd on its own listener.
func (a *App) ShareHandler() http.Handler { return a.share }

// ShareURL is what the owner types into a reader.
func (a *App) ShareURL() string { return a.webdavURL }

// SetShareURL records the address the share ended up on (after binding).
func (a *App) SetShareURL(url string) { a.webdavURL = url }

// SetHTTPURL records the browser panel URL (after binding, or "off").
func (a *App) SetHTTPURL(url string) { a.httpURL = url }

// obsidianBackup is the specflow backup's setup, or nil while it is off.
func (a *App) obsidianBackup() *obsidianbackup.Options {
	if a.cfg.ObsidianBackup != "on" {
		return nil
	}

	return &obsidianbackup.Options{Vault: a.cfg.ObsidianVault, Obsidian: a.cfg.ObsidianBin, Logger: a.logger}
}

// attachAgents hands the slices built so far to the agents module and lets it
// register their reactions. It runs where those reactions always were, after
// the dispatcher and the review courier exist, so the order on the bus holds.
func (a *App) attachAgents() {
	s := agentsmodule.Slices{
		Deliver:       a.deliver,
		ReviewChanges: a.reviewChanges,
		Dispatch:      a.dispatch,
		RecordChanges: a.recordChanges,

		RecordActivity: a.recordActivity,
		DeleteActivity: a.deleteActivity,
		ActivityLive:   a.activityLive,
	}

	// A nil *Worker in an interface is not nil, so only set what exists.
	if a.watchMissions != nil {
		s.Watch = a.watchMissions
	}

	if a.branches != nil {
		s.Branches = a.branches
	}

	a.agentsModule.Attach(s)
	a.agentsModule.RegisterReactions(a.bus)
}

// wireOptionalWorkers starts Obsidian backup and Rex delivery only when
// explicitly enabled; empty config values stay off for isolated tests.
func (a *App) wireOptionalWorkers() {
	// The answers of a machine's questions go back over the link at any config; a
	// Rex here is woken only when one is configured.
	a.deliverOutbox = outbox.New(outbox.Options{Kind: deliveranswer.OutboxKind, Bus: a.bus})
	a.deliver = deliveranswer.New(deliveranswer.Options{
		Bus:    a.bus,
		Refs:   a.agentRefs,
		RexBin: a.cfg.RexBin,
		Hosts:  hostAnswers{a},
		Outbox: a.deliverOutbox,
		Logger: a.logger,
	})

	// Projections of the delivery process: they see the whole replay, and the
	// worker acts on what they found only afterwards (recoverDelivery).
	a.bus.Subscribe("platform.outbox.answer-delivery", func(_ context.Context, e eventlog.Envelope) error {
		return a.deliverOutbox.Apply(e)
	}, outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted)
	a.bus.Subscribe("agents.deliveranswer.state", func(_ context.Context, e eventlog.Envelope) error {
		return a.deliver.Apply(e)
	}, outbox.EventIntent, agentruntime.EventConfirmed, mission.EventBatchConfirmed, agentruntime.EventDelivered, agentruntime.EventDeliveryFailed)

	if a.cfg.RexBin != "" && a.cfg.RexBin != "off" {
		if a.cfg.EnableAgentLaunch {
			a.runtime = a.observe(rex.NewRexRuntime(rex.RuntimeOptions{
				RexBin:    a.cfg.RexBin,
				RexServer: a.cfg.RexServer,
			}))
			a.watchMissions = watchmissions.New(watchmissions.Options{
				Bus:                a.bus,
				Missions:           a.missions,
				Runtime:            a.runtime,
				Logger:             a.logger,
				OnTelemetryChanged: a.runtimeNotify.Notify,
			})
		}
	}

	a.dispatch = dispatchmission.New(dispatchmission.Options{
		Bus:          a.bus,
		Projects:     a.registry,
		Missions:     a.missions,
		Profiles:     a.profiles,
		Skills:       a.skills,
		Runtime:      a.runtime,
		EnableLaunch: a.cfg.EnableAgentLaunch,
		MaxActive:    a.maxActiveMissions(),
		MaxActiveFn:  a.maxActiveMissions,
		QueueEnabled: a.cfg.EnableAgentLaunch,
		DataDir:      a.cfg.DataDir,
		Modules:      a.workspace.ModuleContext,
		Hosts: &dispatchmission.Hosts{
			Commander:  hostCommander{hosts: a.hosts, link: a.hostLink, missions: a.missions},
			Grant:      a.enroll.Allow,
			Branch:     a.branchHolder(),
			BranchView: a.branchView(),
		},
	})

	a.reviewChanges = reviewchanges.New(reviewchanges.Options{
		Bus: a.bus, Missions: a.missions, Reviews: a.reviews, Agent: a.dispatch, Logger: a.logger,
	})
	a.attachAgents()

	a.stewardHandler = stewardchat.New(stewardchat.Options{
		Vault: a.stewardVault,
		FactoryOpts: stewardprovider.FactoryOptions{
			WorkDir: a.cfg.DataDir,
		},
		OnConfigUpdated: func(api.StewardConfigPublic) {
			if a.dispatch != nil {
				a.dispatch.NotifyCapacityChanged()
			}
		},
	})
	a.stewardModule = stewardmodule.New(stewardmodule.Deps{Handler: a.stewardHandler, Guard: a.launchGuard})
}

// scoutSandboxRunner is the OpenShell runner when agents launch or the web
// surface is on, otherwise nil.
func (a *App) scoutSandboxRunner() scoutdomain.SandboxRunner {
	if a.cfg.EnableAgentLaunch || (a.cfg.HTTPListen != "" && a.cfg.HTTPListen != config.HTTPOff) {
		return scoutmanage.NewOpenShellSandboxRunner(scoutmanage.OpenShellSandboxRunnerOptions{})
	}

	return nil
}

func (a *App) maxActiveMissions() int {
	if a.stewardVault != nil {
		if n := a.stewardVault.MaxActiveMissions(); n > 0 {
			return n
		}
	}

	if a.cfg.MaxActiveMissions > 0 {
		return a.cfg.MaxActiveMissions
	}

	return config.DefaultMaxActiveMissions
}

// wireRender subscribes the renderer when typst and the device profile are
// available; otherwise the daemon runs with rendering off and says so.
func (a *App) wireRender() {
	if a.cfg.RenderOff {
		a.render = config.RenderOff
		a.logger.Info("rendering off")

		return
	}

	device, err := pagesdomain.Lookup(a.cfg.Device)
	if err != nil {
		a.render = err.Error()
		a.logger.Warn("rendering off", "reason", a.render)

		return
	}

	typst, err := renderpage.NewTypst(context.Background(), a.cfg.TypstBin, filepath.Join(a.cfg.DataDir, "render"))
	if err != nil {
		a.render = err.Error()
		a.logger.Warn("rendering off", "reason", a.render)

		return
	}

	h := renderpage.New(a.bus, typst, a.cfg.DataDir, device, nil)
	a.bus.React("pages.renderpage", h.Handle, renderpage.EventAsked)
	a.render = "on"
}

func (a *App) replay() error {
	ctx := context.Background()

	if err := a.store.ReplayAll(func(e eventlog.Envelope) error {
		a.bus.Replay(ctx, e)

		return nil
	}); err != nil {
		return fmt.Errorf("app: replay: %w", err)
	}

	return nil
}

func (a *App) routes() {
	a.registerSharedRoutes(a.mux)
	a.inkModule.RegisterSocketRoutes(a.mux)
	a.agentsModule.RegisterSocketRoutes(a.mux)
	a.worldsModule.RegisterRoutes(a.mux)
	a.projectsModule.RegisterSocketRoutes(a.mux)
	a.mux.Handle("POST /v1/questions/{id}/retry-delivery", http.HandlerFunc(a.handleRetryDelivery))
	a.specflowModule.RegisterSocketRoutes(a.mux)
	a.scoutModule.RegisterRoutes(a.mux)
	a.stewardModule.RegisterRoutes(a.mux)
	a.registerDecisionAnalyticsRoutes(a.mux, false)
	a.knowledgeModule.RegisterRoutes(a.mux)
	a.ordersModule.RegisterRoutes(a.mux)

	// TCP web handler deliberately omits /v1/devices* (Unix socket only; security.md #20)
	// and wraps mission launch/control endpoints in LocalLaunchGuard (ADR 0013).
	a.registerSharedRoutes(a.webMux)
	a.agentsModule.RegisterWebRoutes(a.webMux)
	a.worldsModule.RegisterWebRoutes(a.webMux)
	a.inkModule.RegisterRoutes(a.webMux)
	a.projectsModule.RegisterWebRoutes(a.webMux, a.launchGuard)
	a.webMux.Handle("POST /v1/questions/{id}/retry-delivery", a.launchGuard(http.HandlerFunc(a.handleRetryDelivery)))
	a.specflowModule.RegisterWebRoutes(a.webMux, a.launchGuard)
	a.scoutModule.RegisterWebRoutes(a.webMux)
	a.stewardModule.RegisterGuardedRoutes(a.webMux)
	a.registerDecisionAnalyticsRoutes(a.webMux, true)
	a.knowledgeModule.RegisterGuardedRoutes(a.webMux)
	a.ordersModule.RegisterGuardedRoutes(a.webMux)
	a.hostsModule.RegisterSocketRoutes(a.mux)
	a.hostsModule.RegisterWebRoutes(a.webMux, a.launchGuard)

	// No "/" handler: the hub serves the API only. The UI belongs to the desktop shell (INK-54, ADR 0057).
}

func (a *App) registerSharedRoutes(mux *http.ServeMux) {
	mux.Handle("GET /healthz/live", http.HandlerFunc(a.health.HandleLive))
	mux.Handle("GET /healthz/ready", http.HandlerFunc(a.health.HandleReady))
	mux.Handle("GET /v1/status", http.HandlerFunc(a.status))
	a.projectsModule.RegisterRoutes(mux)
	a.inboxModule.RegisterRoutes(mux)
	mux.Handle("GET /v1/events", a.sse)
	a.specflowModule.RegisterRoutes(mux)
	a.agentsModule.RegisterRoutes(mux)
}

func (a *App) status(w http.ResponseWriter, _ *http.Request) {
	summaries := a.profiles.Summaries()
	if a.stewardVault != nil {
		if overrides := a.stewardVault.ProfileWorkflows(); len(overrides) > 0 {
			for i := range summaries {
				if wfID, ok := overrides[summaries[i].ID]; ok && wfID != "" {
					summaries[i].DefaultWorkflow = wfID
				}
			}
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, api.Status{
		Version: a.version, DataDir: a.cfg.DataDir, Render: a.render, WebDAV: a.webdavURL,
		HTTP: a.httpURL, Projects: len(a.registry.List()), OpenQuestions: a.inbox.Open(),
		AgentLaunchEnabled: a.cfg.EnableAgentLaunch,
		MaxActiveMissions:  a.maxActiveMissions(),
		AgentProfiles:      summaries,
	})
}

// Handler is the daemon's Unix-socket HTTP API (includes /v1/devices*).
func (a *App) Handler() http.Handler {
	return httpapi.RecoverPanic(a.logger, httpapi.LogAccess(a.logger, a.mux))
}

// WebHandler is the hardened loopback TCP handler (the shared API, excluding
// /v1/devices* and guarded against DNS rebinding and CSRF). It serves no UI.
func (a *App) WebHandler() http.Handler {
	return httpapi.HostGuard(a.cfg.HTTPAllowedHosts, httpapi.RecoverPanic(a.logger, httpapi.LogAccess(a.logger, a.webRoutes())))
}

// ShellHandler is the restricted API for the desktop shell on its private Unix socket
// (web.sock, mode 0600): the same routes as WebHandler, so /v1/devices* stays socket-only
// to the CLI. There is no Host check (a Unix peer sends none that matters) and the
// launch guard accepts the socket as local (INK-54, ADR 0057).
func (a *App) ShellHandler() http.Handler {
	return httpapi.MarkLocalSocket(httpapi.RecoverPanic(a.logger, httpapi.LogAccess(a.logger, a.withSession(a.webRoutes()))))
}

// RemoteHandler is the authenticated remote listener's handler (INK-55, ADR 0068): the route
// set of web.sock behind `Authorization: Bearer <client token>`, which every request needs,
// loopback peers included. Its requests are marked remote, so the launch guard refuses them.
func (a *App) RemoteHandler() http.Handler {
	sessions := a.SessionHub() // before the bearer: its revocation hook is registered first

	a.bearerMu.Lock()
	if a.bearer == nil {
		a.bearer = httpapi.NewBearer(a.devices)
	}

	bearer := a.bearer
	a.bearerMu.Unlock()

	return httpapi.RecoverPanic(a.logger, httpapi.LogAccess(a.logger, bearer.Wrap(withSessionRoute(sessions, a.webRoutes()))))
}

// SessionHub is the hub of the WebSocket session channel (INK-68, ADR 0067), created on first
// use. It is served on the remote listener and on web.sock, never on the loopback web listener,
// and runs as a managed lifecycle unit of agentinkd.
func (a *App) SessionHub() *session.Hub {
	a.sessionsMu.Lock()
	defer a.sessionsMu.Unlock()

	if a.sessions == nil {
		cfg := session.Config{
			DataDir: a.cfg.DataDir, OriginPatterns: a.cfg.HTTPAllowedHosts, Logger: a.logger, OnRevoked: a.OnDeviceRevoked,
			Answerer: channelAnswerer{confirm: a.inboxModule.Confirm()},
		}

		if a.cfg.SessionBridge == "on" { // off for a zero-value config: no feed goroutine, no cursor file
			cfg.Feed = a.sessionFeed
		}

		a.sessions = session.New(cfg)
	}

	return a.sessions
}

// sessionFeed is the domain event source of a profile for the session channel: the default
// profile's event store, nothing for any other profile (INK-69 slice H7
// gives each profile its own).
func (a *App) sessionFeed(scope tenancy.Scope) session.FeedSource {
	if scope != tenancy.DefaultScope() {
		return nil
	}

	return a.store
}

func (a *App) withSession(next http.Handler) http.Handler {
	return withSessionRoute(a.SessionHub(), next)
}

// withSessionRoute serves GET /v1/session from the hub and everything else from next. The
// route is not in the shared mux, so no listener gets it by accident.
func withSessionRoute(hub *session.Hub, next http.Handler) http.Handler {
	sessionHandler := hub.Handler()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/session" {
			sessionHandler.ServeHTTP(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// ActiveClientTokens counts the client devices that can still sign in to the remote listener.
func (a *App) ActiveClientTokens() int { return a.devices.ActiveClients() }

// OnDeviceRevoked calls fn with the device name each time a device is revoked, after the
// projection changed. The session channel uses it to close a revoked device's sockets. fn must
// not block; the returned function removes the hook.
func (a *App) OnDeviceRevoked(fn func(name string)) (cancel func()) { return a.devices.OnRevoked(fn) }

// launchGuard protects the TCP endpoints that start missions or read host files
// (ADR 0013). With HTTPTrustProxy the operator vouches for an authenticating
// reverse proxy in front of the listener (ADR 0027), so the loopback-only
// refusals are lifted; Host and Origin checks in WebHandler stay in force.
func (a *App) launchGuard(next http.Handler) http.Handler {
	if a.cfg.HTTPTrustProxy {
		// The operator vouches for the proxy in front of the panel, not for remote clients.
		return httpapi.RefuseRemote(next)
	}

	return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, next)
}

// Bus is the daemon's event bus: the seam the end-to-end skeleton uses to
// stand in for the slices later phases add, and that those slices subscribe
// to when they land.
func (a *App) Bus() *bus.Bus { return a.bus }

// DataDir is where the daemon keeps its logs and pages.
func (a *App) DataDir() string { return a.cfg.DataDir }

const sessionCloseTimeout = 10 * time.Second

// Close drains background workers, stops live event streams, and releases DuckDB
// and the store. Close is idempotent via sync.Once and returns all errors joined.
func (a *App) Close() error {
	a.closeOnce.Do(func() {
		a.markHub(api.ActivityHubStopped)
		a.runtimeNotify.Close()
		a.sse.Close()

		a.bearerMu.Lock()
		if a.bearer != nil {
			a.bearer.Close()
		}
		a.bearerMu.Unlock()

		var errs []error

		a.sessionsMu.Lock()
		hub := a.sessions
		a.sessionsMu.Unlock()

		if hub != nil { // idempotent: agentinkd already stopped it as a lifecycle unit
			ctx, cancel := context.WithTimeout(context.Background(), sessionCloseTimeout)
			errs = append(errs, hub.Close(ctx))

			cancel()
		}

		if err := a.closeWorkers(); err != nil {
			errs = append(errs, err)
		}

		errs = append(errs, a.closeModules()...)

		if a.duck != nil {
			if err := a.duck.Close(); err != nil {
				errs = append(errs, err)
			}
		}

		if a.store != nil {
			if err := a.store.Close(); err != nil {
				errs = append(errs, err)
			}
		}

		a.closeErr = errors.Join(errs...)
	})

	return a.closeErr
}

// closeModules closes every context module and returns what failed. The first
// seven always exist once New passes the stores; the last three are optional.
func (a *App) closeModules() []error {
	var errs []error

	closers := []interface{ Close() error }{
		a.inboxModule, a.scoutModule, a.worldsModule, a.inkModule,
		a.hostsModule, a.specflowModule, a.projectsModule,
	}
	if a.knowledgeModule != nil {
		closers = append(closers, a.knowledgeModule)
	}

	if a.ordersModule != nil {
		closers = append(closers, a.ordersModule)
	}

	if a.stewardModule != nil {
		closers = append(closers, a.stewardModule)
	}

	for _, m := range closers {
		if err := m.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	return errs
}

func (a *App) closeWorkers() error {
	if a.activityLive != nil {
		a.activityLive.Close()
	}

	// The agents module stops its workers in the order the hub needs: answer
	// delivery, the review courier (it types into sessions through the
	// dispatcher), the mission watcher, the dispatcher, and last the change
	// recorder (it looks at the missions' folders once more). The relay branch
	// worker below goes after them all, as it always did.
	agentsErr := a.agentsModule.Close()

	if a.branches != nil {
		a.branches.Close()
	}

	return agentsErr
}

type specQuestionsAdapter struct {
	qs    *inboxdomain.Questions
	store *specdomain.Store
}

func (a specQuestionsAdapter) RowsBySpec(project, specID string) []api.InboxRow {
	return a.qs.Rows(inboxdomain.InboxFilter{Project: project, Status: "all", SpecID: specID}, a.store.PlanIDForSpec)
}

func (a specQuestionsAdapter) OpenCountsBySpec() map[string]int {
	rows := a.qs.Rows(inboxdomain.InboxFilter{Status: "pending"}, a.store.PlanIDForSpec)
	counts := make(map[string]int, len(rows))

	for _, r := range rows {
		if r.SpecID != "" {
			counts[r.Project+"/"+r.SpecID]++
		}
	}

	return counts
}

func (a specQuestionsAdapter) OpenCriticalCountsBySpec() map[string]int {
	rows := a.qs.Rows(inboxdomain.InboxFilter{Status: "pending"}, a.store.PlanIDForSpec)
	counts := make(map[string]int, len(rows))

	for _, r := range rows {
		if r.Critical && r.SpecID != "" {
			counts[r.Project+"/"+r.SpecID]++
		}
	}

	return counts
}
