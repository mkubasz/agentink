// Package app is inkd's composition root: it opens the store, builds the bus
// and the projections, replays the logs, wires the slices to routes, and
// exposes the handler and the lifecycle. cmd/inkd is a thin shell over it.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deleteactivity"
	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/agents/reviewchanges"
	"github.com/mkubasz/agentink/internal/agents/watchmissions"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/relaybranch"
	"github.com/mkubasz/agentink/internal/inbox/askquestion"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/getquestion"
	"github.com/mkubasz/agentink/internal/inbox/listinbox"
	"github.com/mkubasz/agentink/internal/inbox/withdrawquestion"
	"github.com/mkubasz/agentink/internal/ink/adddevice"
	inkdomain "github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/ink/ingestink"
	"github.com/mkubasz/agentink/internal/ink/listdevices"
	"github.com/mkubasz/agentink/internal/ink/publishpage"
	"github.com/mkubasz/agentink/internal/ink/revokedevice"
	knowledgedomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
	ordersimprove "github.com/mkubasz/agentink/internal/orders/improve"
	ordersmanage "github.com/mkubasz/agentink/internal/orders/manage"
	pagesdomain "github.com/mkubasz/agentink/internal/pages/domain"
	pagesfonts "github.com/mkubasz/agentink/internal/pages/domain/fonts"
	"github.com/mkubasz/agentink/internal/pages/renderpage"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/webdav"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/projects/listprojects"
	"github.com/mkubasz/agentink/internal/projects/registerproject"
	"github.com/mkubasz/agentink/internal/projects/village"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmanage "github.com/mkubasz/agentink/internal/scout/manage"
	"github.com/mkubasz/agentink/internal/specflow/acceptplan"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/editspec"
	"github.com/mkubasz/agentink/internal/specflow/logspec"
	"github.com/mkubasz/agentink/internal/specflow/manageplan"
	"github.com/mkubasz/agentink/internal/specflow/manageworkflow"
	"github.com/mkubasz/agentink/internal/specflow/movespec"
	"github.com/mkubasz/agentink/internal/specflow/obsidianbackup"
	"github.com/mkubasz/agentink/internal/specflow/recordcheck"
	"github.com/mkubasz/agentink/internal/specflow/recordreview"
	"github.com/mkubasz/agentink/internal/specflow/registerspec"
	"github.com/mkubasz/agentink/internal/specflow/setlevel"
	"github.com/mkubasz/agentink/internal/specflow/syncworkspace"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
	stewardchat "github.com/mkubasz/agentink/internal/steward/chat"
	stewarddomain "github.com/mkubasz/agentink/internal/steward/domain"
	"github.com/mkubasz/agentink/internal/web"
	worldsdomain "github.com/mkubasz/agentink/internal/worlds/domain"
	"github.com/mkubasz/agentink/internal/worlds/selectworld"
)

// App is a running hub without its listener.
type App struct {
	cfg                  config.Config
	version              string
	store                *eventlog.Store
	duck                 *duckindex.Index
	bus                  *bus.Bus
	registry             *projdomain.Registry
	modules              *projdomain.ModuleMaps
	suppliers            *supplierLogs
	village              *village.Handler
	worldSel             *worldsdomain.Selection
	worldHandler         *selectworld.Handler
	inbox                *inboxdomain.Inbox
	questions            *inboxdomain.Questions
	confirm              *confirmanswer.Handler
	ask                  *askquestion.Handler
	withdraw             *withdrawquestion.Handler
	devices              *inkdomain.Devices
	pages                *inkdomain.Pages
	agentRefs            *agentsdomain.Refs
	missions             *agentsdomain.Missions
	reviews              *agentsdomain.Reviews
	checks               *specdomain.Checks
	recordCheck          *recordcheck.Handler
	acceptPlan           *acceptplan.Handler
	recordReview         *recordreview.Handler
	profiles             *agentsdomain.ProfilesCatalog
	skills               *agentsdomain.SkillsCatalog
	runtime              agentsdomain.Runtime
	dispatch             *dispatchmission.Handler
	watchMissions        *watchmissions.Worker
	reviewChanges        *reviewchanges.Handler
	scoutExps            *scoutdomain.Expeditions
	activity             *activitylog.Store
	recordActivity       *recordactivity.Handler
	recordChanges        *recordchanges.Handler
	deleteActivity       *deleteactivity.Handler
	activityLive         *httpapi.SSEBroker
	scoutVault           *scoutdomain.EquipmentVault
	scoutHandler         *scoutmanage.Handler
	stewardVault         *stewarddomain.Vault
	stewardHandler       *stewardchat.Handler
	knowledgeStore       *knowledgedomain.Store
	knowledgeHandler     *knowledgemanage.Handler
	knowledgeAuto        *knowledgeAutoWorker
	ordersStore          *ordersdomain.Store
	ordersHandler        *ordersmanage.Handler
	improveHandler       *ordersimprove.Handler
	editSpec             *editspec.Handler
	specstore            *specdomain.Store
	workflowLib          *workflowkit.WorkflowLibrary
	workflowHandler      *manageworkflow.Handler
	planHandler          *manageplan.Handler
	scanner              *syncworkspace.Scanner
	obsBackup            *obsidianbackup.Worker
	deliver              *deliveranswer.Worker
	ingest               *ingestink.Handler
	share                *webdav.Handler
	sse                  *httpapi.SSEBroker
	health               *httpapi.HealthHandler
	mux                  *http.ServeMux
	webMux               *http.ServeMux
	logger               *slog.Logger
	render               string // "on", or why rendering is off
	webdavURL            string // what readers use, or why the share is off
	httpURL              string // local browser panel URL, or "off"
	hosts                *hostsdomain.Hosts
	enroll               *enrollhost.Handler
	hostLink             *hostlink.Handler
	branches             *relaybranch.Handler // nil when the machines' port is off
	hostAddr             string               // the machines' port, empty when it is off
	runtimeNotifyMu      sync.Mutex
	runtimeNotified      map[string]time.Time
	runtimeNotifyTimers  map[string]*time.Timer
	runtimeNotifyPending map[string]runtimeNotifyPending
	runtimeNotifyClosed  bool
	closeOnce            sync.Once
	closeErr             error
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
		registry: projdomain.NewRegistry(), modules: projdomain.NewModuleMaps(), suppliers: newSupplierLogs(), inbox: inboxdomain.NewInbox(), questions: inboxdomain.NewQuestions(),
		devices: inkdomain.NewDevices(), pages: inkdomain.NewPages(),
		hosts:        hostsdomain.NewHosts(),
		agentRefs:    agentsdomain.NewRefs(),
		missions:     agentsdomain.NewMissions(),
		reviews:      agentsdomain.NewReviews(),
		checks:       specdomain.NewChecks(),
		profiles:     st.profiles,
		skills:       st.skills,
		scoutExps:    scoutdomain.NewExpeditions(),
		scoutVault:   st.scoutVault,
		stewardVault: st.stewardVault,
		specstore:    specdomain.NewStore(),
		workflowLib:  workflowkit.NewWorkflowLibrary(filepath.Join(cfg.DataDir, "workflows")),
		sse:          httpapi.NewSSEBroker(),
		mux:          http.NewServeMux(),
		webMux:       http.NewServeMux(),
	}

	a.missions.UseProfiles(st.profiles)
	a.bus = bus.New(st.events, logger)
	a.logger = logger
	a.village = village.NewHandler(a.registry, a.bus, nil).WithWorkflowLookup(func(slug string) (api.WorkflowDefinition, bool) {
		pw := a.specstore.Workflow(slug)
		if len(pw.Definition.Stages) == 0 {
			return api.WorkflowDefinition{}, false
		}

		return pw.Definition, true
	})
	a.health = newHealthHandler(cfg.DataDir, st.duck, logger)
	a.confirm = confirmanswer.New(a.bus, a.questions, nil)
	a.ask = askquestion.New(a.bus, a.registry, nil)
	a.withdraw = withdrawquestion.New(a.bus, a.questions, nil)
	a.recordCheck = recordcheck.New(a.bus, a.registry, a.checks, a.ask, nil)
	a.acceptPlan = acceptplan.New(a.bus, a.registry, a.checks, nil)
	a.recordReview = recordreview.New(a.bus, a.registry, a.checks, nil)
	a.editSpec = editspec.New(a.bus, a.registry, a.checks, a.specstore, a.duck, nil)
	a.worldSel = worldsdomain.NewSelection()
	a.worldHandler = selectworld.New(a.bus, a.worldSel, nil)
	a.ingest = ingestink.New(a.bus, a.pages, logger, nil)
	a.scanner = syncworkspace.New(a.registry, a.specstore, a.duck, specQuestionsAdapter{qs: a.questions, store: a.specstore}).WithLogger(logger)
	a.workflowHandler = manageworkflow.New(a.registry, a.workflowLib, a.scanner, a.bus, nil)
	a.planHandler = manageplan.New(a.registry, a.specstore, a.duck, manageplan.WithOnChanged(a.notifySpecsRescanned))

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

	a.bus.React("knowledge.autoenrich", a.knowledgeAuto.Handle, agentsdomain.EventMissionFinished, specdomain.EventSpecChanged)

	if err := a.replay(); err != nil {
		return err
	}

	if err := a.hostLink.Recover(context.Background()); err != nil {
		return err
	}

	a.resendHostAnswers(context.Background())

	if a.branches != nil {
		a.branches.Start()
	}

	return nil
}

func (a *App) subscribeProjections() {
	a.bus.Subscribe("worlds.selection", a.worldSel.Apply, worldsdomain.EventWorldSelected)
	a.bus.Subscribe("projects.registry", func(_ context.Context, e eventlog.Envelope) error { return a.registry.Apply(e) })
	a.bus.Subscribe("projects.modules", func(_ context.Context, e eventlog.Envelope) error { return a.modules.Apply(e) })
	a.bus.Subscribe("inbox.projection", func(_ context.Context, e eventlog.Envelope) error { return a.inbox.Apply(e) })
	a.bus.Subscribe("inbox.questions", func(_ context.Context, e eventlog.Envelope) error { return a.questions.Apply(e) })
	a.bus.Subscribe("ink.devices", func(_ context.Context, e eventlog.Envelope) error { return a.devices.Apply(e) })
	a.bus.Subscribe("ink.pages", func(_ context.Context, e eventlog.Envelope) error { return a.pages.Apply(e) })
	a.bus.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return a.agentRefs.Apply(e) })
	a.bus.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return a.missions.Apply(e) })
	a.bus.Subscribe("agents.reviews", func(_ context.Context, e eventlog.Envelope) error { return a.reviews.Apply(e) })
	a.bus.Subscribe("specflow.checks", func(_ context.Context, e eventlog.Envelope) error { return a.checks.Apply(e) })
	a.bus.Subscribe("scout.expeditions", func(_ context.Context, e eventlog.Envelope) error { return a.scoutExps.Apply(e) })
	a.bus.Subscribe("platform.duckindex", func(ctx context.Context, e eventlog.Envelope) error {
		if err := a.duck.ApplyEvent(ctx, e); err != nil {
			a.logger.Warn("duckindex apply failed", "type", e.Type, "id", e.ID, "err", err)
		}

		return nil
	})
}

func (a *App) wireReactors() {
	a.bus.React("ink.publishpage", publishpage.New(a.bus, a.share, nil).Handle, publishpage.EventRendered)
	a.bus.React("httpapi.sse", func(_ context.Context, e eventlog.Envelope) error {
		msg := api.EventStreamMessage{ID: e.ID, Type: e.Type, Project: e.Project, Subject: e.Subject, At: e.At}
		if e.Type == agentsdomain.EventDeliveryFailed {
			msg.Reason = extractDeliveryFailedReason(e.Data)
		}

		if specdomain.ChangesChecks(e.Type) {
			msg.Type = eventSpecChecksChanged
		}

		a.sse.Publish(msg)

		return nil
	})
	a.bus.React("specflow.syncworkspace", func(ctx context.Context, e eventlog.Envelope) error {
		if proj, err := a.registry.Get(e.Project); err == nil {
			_ = a.scanner.ScanProject(ctx, proj)
		}

		return nil
	}, projdomain.EventRegistered)
}

// hubStores is everything New reads from disk before it wires the hub.
type hubStores struct {
	events       *eventlog.Store
	duck         *duckindex.Index
	profiles     *agentsdomain.ProfilesCatalog
	skills       *agentsdomain.SkillsCatalog
	scoutVault   *scoutdomain.EquipmentVault
	stewardVault *stewarddomain.Vault
}

func openHubStores(cfg config.Config, logger *slog.Logger) (*hubStores, error) {
	events, err := eventlog.OpenStore(cfg.DataDir)
	if err != nil {
		return nil, err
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

	if st.profiles, err = agentsdomain.LoadProfiles(cfg.ProfilesFile); err != nil {
		return err
	}

	if st.skills, err = agentsdomain.LoadSkills(cfg.SkillsFile, cfg.SkillDirs); err != nil {
		return err
	}

	st.scoutVault, st.stewardVault, err = openAuxiliaryVaults(cfg.DataDir, cfg.StewardOffline)

	return err
}

func openAuxiliaryVaults(dataDir string, stewardOffline bool) (*scoutdomain.EquipmentVault, *stewarddomain.Vault, error) {
	scoutVault, err := scoutdomain.OpenEquipmentVault(filepath.Join(dataDir, "scout-equipment.json"))
	if err != nil {
		return nil, nil, err
	}

	var lookPath func(string) (string, error)
	if stewardOffline {
		lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	}

	stewardVault, err := stewarddomain.OpenVault(filepath.Join(dataDir, "steward.json"), lookPath)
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

// ShareHandler is the readers' WebDAV tree, served by inkd on its own listener.
func (a *App) ShareHandler() http.Handler { return a.share }

// ShareURL is what the owner types into a reader.
func (a *App) ShareURL() string { return a.webdavURL }

// SetShareURL records the address the share ended up on (after binding).
func (a *App) SetShareURL(url string) { a.webdavURL = url }

// SetHTTPURL records the browser panel URL (after binding, or "off").
func (a *App) SetHTTPURL(url string) { a.httpURL = url }

// wireOptionalWorkers starts Obsidian backup and Rex delivery only when
// explicitly enabled; empty config values stay off for isolated tests.
func (a *App) wireOptionalWorkers() {
	if a.cfg.ObsidianBackup == "on" {
		a.obsBackup = obsidianbackup.New(obsidianbackup.Options{
			Vault:    a.cfg.ObsidianVault,
			Obsidian: a.cfg.ObsidianBin,
			Logger:   a.logger,
		})
		a.bus.React("specflow.obsidianbackup", a.obsBackup.Handle, specdomain.EventSpecChanged)
	}

	// The answers of a machine's questions go back over the link at any config; a
	// Rex here is woken only when one is configured.
	a.deliver = deliveranswer.New(deliveranswer.Options{
		Bus:    a.bus,
		Refs:   a.agentRefs,
		RexBin: a.cfg.RexBin,
		Hosts:  hostAnswers{a},
		Logger: a.logger,
	})
	a.bus.React("agents.deliveranswer", a.deliver.Handle, agentsdomain.EventConfirmed, agentsdomain.EventBatchConfirmed)

	if a.cfg.RexBin != "" && a.cfg.RexBin != "off" {
		if a.cfg.EnableAgentLaunch {
			a.runtime = a.observe(agentsdomain.NewRexRuntime(agentsdomain.RexRuntimeOptions{
				RexBin:    a.cfg.RexBin,
				RexServer: a.cfg.RexServer,
			}))
			a.watchMissions = watchmissions.New(watchmissions.Options{
				Bus:                a.bus,
				Missions:           a.missions,
				Runtime:            a.runtime,
				Logger:             a.logger,
				OnTelemetryChanged: a.notifyMissionRuntime,
			})
			a.bus.React("agents.watchmissions", a.watchMissions.Handle, agentsdomain.EventMissionRunning, agentsdomain.EventMissionReopened)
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
		Modules:      a.moduleContext,
		Hosts: &dispatchmission.Hosts{
			Commander:  hostCommander{hosts: a.hosts, link: a.hostLink, missions: a.missions},
			Grant:      a.enroll.Allow,
			Branch:     a.branchHolder(),
			BranchView: a.branchView(),
		},
	})
	if a.cfg.EnableAgentLaunch {
		a.bus.React("agents.dispatchmission", a.dispatch.HandleEvent, dispatchmission.WakeEvents()...)
	}

	a.reviewChanges = reviewchanges.New(reviewchanges.Options{
		Bus: a.bus, Missions: a.missions, Reviews: a.reviews, Agent: a.dispatch, Logger: a.logger,
	})
	a.bus.React("agents.reviewchanges", a.reviewChanges.HandleEvent, agentsdomain.EventReviewFinished)
	a.bus.React("agents.recordchanges", a.recordChanges.HandleEvent, agentsdomain.EventMissionLaunching, agentsdomain.EventMissionRunning,
		agentsdomain.EventMissionReopened, agentsdomain.EventMissionFinished, agentsdomain.EventMissionFailed, agentsdomain.EventMissionStopped)

	var sandboxRunner scoutdomain.SandboxRunner
	if a.cfg.EnableAgentLaunch || (a.cfg.HTTPListen != "" && a.cfg.HTTPListen != config.HTTPOff) {
		sandboxRunner = scoutmanage.NewOpenShellSandboxRunner(scoutmanage.OpenShellSandboxRunnerOptions{})
	}

	a.scoutHandler = scoutmanage.New(scoutmanage.Options{
		Bus:         a.bus,
		Projects:    a.registry,
		Expeditions: a.scoutExps,
		Vault:       a.scoutVault,
		Reports:     scoutdomain.NewReportStore(a.cfg.DataDir),
		Launcher: scoutLauncherAdapter{
			enabled:  a.cfg.EnableAgentLaunch,
			profiles: a.profiles,
			runtime:  a.runtime,
		},
		SandboxRunner: sandboxRunner,
		DataDir:       a.cfg.DataDir,
		SocketPath:    a.cfg.SocketPath,
	})

	a.stewardHandler = stewardchat.New(stewardchat.Options{
		Vault: a.stewardVault,
		FactoryOpts: stewarddomain.ProviderFactoryOptions{
			WorkDir: a.cfg.DataDir,
		},
		OnConfigUpdated: func(api.StewardConfigPublic) {
			if a.dispatch != nil {
				a.dispatch.NotifyCapacityChanged()
			}
		},
	})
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
	a.mux.Handle("GET /v1/devices", listdevices.New(a.devices))
	a.mux.Handle("POST /v1/devices", adddevice.New(a.bus, a.devices, nil, a.ShareURL))
	a.mux.Handle("DELETE /v1/devices/{name}", revokedevice.New(a.bus, a.devices, nil))
	a.mux.Handle("POST /v1/missions/preview", http.HandlerFunc(a.dispatch.HandlePreview))
	a.mux.Handle("POST /v1/missions", http.HandlerFunc(a.dispatch.HandleLaunch))
	a.mux.Handle("POST /v1/missions/register", http.HandlerFunc(a.dispatch.HandleRegister))
	a.mux.Handle("POST /v1/projects/{slug}/missions/preview", http.HandlerFunc(a.dispatch.HandlePreview))
	a.mux.Handle("POST /v1/projects/{slug}/missions", http.HandlerFunc(a.dispatch.HandleLaunch))
	a.mux.Handle("POST /v1/missions/{id}/focus", http.HandlerFunc(a.dispatch.HandleFocus))
	a.mux.Handle("POST /v1/missions/{id}/input", http.HandlerFunc(a.dispatch.HandleSendInput))
	a.mux.Handle("POST /v1/missions/{id}/stop", http.HandlerFunc(a.dispatch.HandleStop))
	a.mux.Handle("POST /v1/missions/{id}/reopen", http.HandlerFunc(a.dispatch.HandleReopen))
	a.mux.Handle("PUT /v1/world", http.HandlerFunc(a.worldHandler.HandlePut))
	a.mux.Handle("POST /v1/missions/{id}/requeue", http.HandlerFunc(a.dispatch.HandleRequeue))
	a.mux.Handle("POST /v1/missions/{id}/release", http.HandlerFunc(a.dispatch.HandleRelease))
	a.mux.Handle("PUT /v1/projects/{slug}/village", http.HandlerFunc(a.village.HandlePut))
	a.mux.Handle("DELETE /v1/projects/{slug}/village", http.HandlerFunc(a.village.HandleDelete))
	a.mux.Handle("POST /v1/projects/{slug}/village/generate", http.HandlerFunc(a.village.HandleGenerate))
	a.mux.Handle("POST /v1/questions/{id}/retry-delivery", http.HandlerFunc(a.handleRetryDelivery))
	a.registerWorkflowWriteRoutes(a.mux, false)
	a.registerScoutWriteRoutes(a.mux, false)
	a.registerStewardRoutes(a.mux, false)
	a.registerDecisionAnalyticsRoutes(a.mux, false)
	a.registerKnowledgeRoutes(a.mux, false)
	a.registerOrdersRoutes(a.mux, false)
	a.registerPlanWriteRoutes(a.mux, false)

	// TCP web handler deliberately omits /v1/devices* (Unix socket only; security.md #20)
	// and wraps mission launch/control endpoints in LocalLaunchGuard (ADR 0013).
	a.registerSharedRoutes(a.webMux)
	a.webMux.Handle("POST /v1/missions/preview", a.launchGuard(http.HandlerFunc(a.dispatch.HandlePreview)))
	a.webMux.Handle("POST /v1/missions", a.launchGuard(http.HandlerFunc(a.dispatch.HandleLaunch)))
	a.webMux.Handle("POST /v1/projects/{slug}/missions/preview", a.launchGuard(http.HandlerFunc(a.dispatch.HandlePreview)))
	a.webMux.Handle("POST /v1/projects/{slug}/missions", a.launchGuard(http.HandlerFunc(a.dispatch.HandleLaunch)))
	a.webMux.Handle("POST /v1/missions/{id}/focus", a.launchGuard(http.HandlerFunc(a.dispatch.HandleFocus)))
	a.webMux.Handle("POST /v1/missions/{id}/input", a.launchGuard(http.HandlerFunc(a.dispatch.HandleSendInput)))
	a.webMux.Handle("POST /v1/missions/{id}/stop", a.launchGuard(http.HandlerFunc(a.dispatch.HandleStop)))
	a.webMux.Handle("POST /v1/missions/{id}/reopen", a.launchGuard(http.HandlerFunc(a.dispatch.HandleReopen)))
	a.webMux.Handle("POST /v1/missions/{id}/requeue", a.launchGuard(http.HandlerFunc(a.dispatch.HandleRequeue)))
	a.webMux.Handle("POST /v1/missions/{id}/release", a.launchGuard(http.HandlerFunc(a.dispatch.HandleRelease)))
	a.webMux.Handle("PUT /v1/world", a.launchGuard(http.HandlerFunc(a.worldHandler.HandlePut)))
	a.webMux.Handle("PUT /v1/projects/{slug}/village", a.launchGuard(http.HandlerFunc(a.village.HandlePut)))
	a.webMux.Handle("DELETE /v1/projects/{slug}/village", a.launchGuard(http.HandlerFunc(a.village.HandleDelete)))
	a.webMux.Handle("POST /v1/projects/{slug}/village/generate", a.launchGuard(http.HandlerFunc(a.village.HandleGenerate)))
	a.webMux.Handle("POST /v1/questions/{id}/retry-delivery", a.launchGuard(http.HandlerFunc(a.handleRetryDelivery)))
	a.webMux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass", a.launchGuard(http.HandlerFunc(a.recordCheck.HandlePass)))
	a.registerWorkflowWriteRoutes(a.webMux, true)
	a.registerScoutWriteRoutes(a.webMux, true)
	a.registerStewardRoutes(a.webMux, true)
	a.registerDecisionAnalyticsRoutes(a.webMux, true)
	a.registerKnowledgeRoutes(a.webMux, true)
	a.registerOrdersRoutes(a.webMux, true)
	a.registerPlanWriteRoutes(a.webMux, true)
	a.activityRoutes()
	a.workspaceFileRoutes()
	a.missionChangesRoutes()
	a.reviewRoutes()
	a.worktreeRoutes()
	a.moduleRoutes()
	a.hostRoutes()
	a.branchRoutes()

	if a.cfg.WebDir != "" {
		a.webMux.Handle("/", web.NewWithAssets(os.DirFS(a.cfg.WebDir), pagesfonts.FS))
	} else {
		a.webMux.Handle("/", web.New(pagesfonts.FS))
	}
}

func (a *App) registerWorkflowWriteRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return a.launchGuard(h)
		}

		return h
	}

	mux.Handle("PUT /v1/workflow-presets/{id}", wrap(a.workflowHandler.HandleSavePreset))
	mux.Handle("DELETE /v1/workflow-presets/{id}", wrap(a.workflowHandler.HandleDeletePreset))
	mux.Handle("PUT /v1/projects/{slug}/workflow", wrap(a.workflowHandler.HandleSaveProjectWorkflow))
	mux.Handle("POST /v1/projects/{slug}/workflow/sync-skills", wrap(a.handleSyncProjectWorkflowSkills))
}

func (a *App) registerScoutWriteRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return a.launchGuard(h)
		}

		return h
	}

	mux.Handle("PUT /v1/scout/equipment/{id}", wrap(a.scoutHandler.HandleUpsertEquipment))
	mux.Handle("DELETE /v1/scout/equipment/{id}", wrap(a.scoutHandler.HandleDeleteEquipment))
	mux.Handle("POST /v1/scout/expeditions", wrap(a.scoutHandler.HandleCreateExpedition))
	mux.Handle("PUT /v1/scout/expeditions/{id}/plan", wrap(a.scoutHandler.HandleUpdatePlan))
	mux.Handle("POST /v1/scout/expeditions/{id}/launch", wrap(a.scoutHandler.HandleLaunchExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/waypoints/{wpId}", wrap(a.scoutHandler.HandleUpdateWaypoint))
	mux.Handle("POST /v1/scout/expeditions/{id}/notes", wrap(a.scoutHandler.HandleAppendNote))
	mux.Handle("POST /v1/scout/expeditions/{id}/report", wrap(a.scoutHandler.HandleSaveReport))
	mux.Handle("POST /v1/scout/expeditions/{id}/export", wrap(a.scoutHandler.HandleExportReport))
	mux.Handle("POST /v1/scout/expeditions/{id}/focus", wrap(a.scoutHandler.HandleFocusExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/input", wrap(a.scoutHandler.HandleSendInputExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/stop", wrap(a.scoutHandler.HandleStopExpedition))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/init", wrap(a.scoutHandler.HandleInitSandbox))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/start", wrap(a.scoutHandler.HandleStartSandbox))
	mux.Handle("POST /v1/scout/expeditions/{id}/sandbox/stop", wrap(a.scoutHandler.HandleStopSandbox))
	mux.Handle("PUT /v1/scout/expeditions/{id}/sandbox/file", wrap(a.scoutHandler.HandleSaveSandboxFile))
}

func (a *App) registerStewardRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return a.launchGuard(h)
		}

		return h
	}

	mux.Handle("GET /v1/steward/config", http.HandlerFunc(a.stewardHandler.HandleGetConfig))
	mux.Handle("PUT /v1/steward/config", wrap(a.stewardHandler.HandleUpdateConfig))
	mux.Handle("PUT /v1/steward/providers/{id}", wrap(a.stewardHandler.HandleUpsertProvider))
	mux.Handle("DELETE /v1/steward/providers/{id}", wrap(a.stewardHandler.HandleDeleteProvider))
	mux.Handle("POST /v1/steward/test", wrap(a.stewardHandler.HandleTestProvider))
	mux.Handle("POST /v1/steward/chat", wrap(a.stewardHandler.HandleChat))
	mux.Handle("POST /v1/steward/sessions/{id}/close", wrap(a.stewardHandler.HandleCloseSession))
}

func (a *App) registerSharedRoutes(mux *http.ServeMux) {
	inboxHandler := listinbox.New(a.inbox,
		listinbox.WithQuestions(a.questions),
		listinbox.WithPlanLookup(a.specstore.PlanIDForSpec),
		listinbox.WithRetryCheck(a.canRetryDelivery),
		listinbox.WithQuery(func(ctx context.Context, f inboxdomain.InboxFilter) ([]api.InboxRow, error) {
			rows, err := a.duck.QueryInbox(ctx, duckindex.InboxQuery{
				Project: f.Project, Status: f.Status, SpecID: f.SpecID, MissionID: f.MissionID, RoundID: f.RoundID,
				PlanID: f.PlanID, Area: f.Area, Tag: f.Tag,
			})
			if err != nil {
				a.logger.Warn("duckindex inbox query failed, falling back to memory", "err", err)
			}

			return rows, err
		}),
	)

	mux.Handle("GET /healthz/live", http.HandlerFunc(a.health.HandleLive))
	mux.Handle("GET /healthz/ready", http.HandlerFunc(a.health.HandleReady))
	mux.Handle("GET /v1/status", http.HandlerFunc(a.status))
	mux.Handle("GET /v1/projects", listprojects.New(a.registry))
	mux.Handle("POST /v1/projects", registerproject.New(a.bus, a.registry, nil))
	mux.Handle("GET /v1/villages", http.HandlerFunc(a.village.HandleList))
	mux.Handle("GET /v1/world", http.HandlerFunc(a.worldHandler.HandleGet))
	mux.Handle("GET /v1/village-styles", http.HandlerFunc(a.village.HandleStyles))
	mux.Handle("GET /v1/projects/{slug}/village", http.HandlerFunc(a.village.HandleGet))
	mux.Handle("POST /v1/questions", a.ask)
	mux.Handle("GET /v1/inbox", inboxHandler)
	mux.Handle("GET /v1/questions/{id}", getquestion.New(a.questions, getquestion.WithPlanLookup(a.specstore.PlanIDForSpec), getquestion.WithRetryCheck(a.canRetryDelivery)))
	mux.Handle("POST /v1/questions/{id}/answer", a.confirm)
	mux.Handle("POST /v1/questions/confirm-batch", http.HandlerFunc(a.confirm.HandleBatch))
	mux.Handle("POST /v1/questions/{id}/withdraw", a.withdraw)
	mux.Handle("GET /v1/events", a.sse)
	qAdapter := specQuestionsAdapter{qs: a.questions, store: a.specstore}
	mux.Handle("GET /v1/workflows", http.HandlerFunc(a.scanner.HandleListWorkflows))
	mux.Handle("GET /v1/workflow-presets", http.HandlerFunc(a.workflowHandler.HandleListPresets))
	mux.Handle("GET /v1/projects/{slug}/workflow", http.HandlerFunc(a.workflowHandler.HandleGetProjectWorkflow))
	mux.Handle("POST /v1/workflows/transform-prompt", http.HandlerFunc(a.workflowHandler.HandleTransformPrompt))
	mux.Handle("GET /v1/specs", http.HandlerFunc(a.scanner.HandleListSpecs))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}", http.HandlerFunc(a.scanner.HandleGetSpec))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/move", movespec.New(a.bus, a.registry, a.specstore, a.duck, nil, movespec.WithCriticalQuestions(qAdapter), movespec.WithChecks(a.checks)))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/log", logspec.New(a.bus, a.registry, a.specstore, a.duck, nil))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/level", setlevel.New(a.bus, a.registry, a.specstore, a.duck, nil))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}/checks", http.HandlerFunc(a.recordCheck.HandleRead))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/results", a.recordCheck)
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver", http.HandlerFunc(a.recordCheck.HandleWaive))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/plan", a.acceptPlan)
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/ready", http.HandlerFunc(a.acceptPlan.ServeReady))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/review-rounds", a.recordReview)
	mux.Handle("GET /v1/projects/{slug}/specs/{id}/review-report", http.HandlerFunc(a.recordReview.ServeReport))
	mux.Handle("POST /v1/projects/{slug}/specs", registerspec.New(a.bus, a.registry, a.scanner, nil))
	mux.Handle("GET /v1/plans", http.HandlerFunc(a.scanner.HandleListPlans))
	mux.Handle("POST /v1/workspace/refresh", http.HandlerFunc(a.scanner.HandleRefresh))
	mux.Handle("GET /v1/missions", http.HandlerFunc(a.dispatch.HandleList))
	a.registerSessionResumeRoutes(mux)
	mux.Handle("GET /v1/scout/equipment", http.HandlerFunc(a.scoutHandler.HandleListEquipment))
	mux.Handle("GET /v1/scout/expeditions", http.HandlerFunc(a.scoutHandler.HandleListExpeditions))
	mux.Handle("GET /v1/scout/expeditions/{id}", http.HandlerFunc(a.scoutHandler.HandleGetExpedition))
	mux.Handle("GET /v1/scout/expeditions/{id}/preview", http.HandlerFunc(a.scoutHandler.HandlePreviewExpedition))
	mux.Handle("GET /v1/scout/expeditions/{id}/sandbox", http.HandlerFunc(a.scoutHandler.HandleGetSandbox))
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

// WebHandler is the hardened loopback TCP handler (browser panel + shared API,
// excluding /v1/devices* and guarded against DNS rebinding and CSRF).
func (a *App) WebHandler() http.Handler {
	return httpapi.HostGuard(a.cfg.HTTPAllowedHosts, httpapi.RecoverPanic(a.logger, httpapi.LogAccess(a.logger, a.webRoutes())))
}

// launchGuard protects the TCP endpoints that start missions or read host files
// (ADR 0013). With HTTPTrustProxy the operator vouches for an authenticating
// reverse proxy in front of the listener (ADR 0027), so the loopback-only
// refusals are lifted; Host and Origin checks in WebHandler stay in force.
func (a *App) launchGuard(next http.Handler) http.Handler {
	if a.cfg.HTTPTrustProxy {
		return next
	}

	return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, next)
}

// Bus is the daemon's event bus: the seam the end-to-end skeleton uses to
// stand in for the slices later phases add, and that those slices subscribe
// to when they land.
func (a *App) Bus() *bus.Bus { return a.bus }

// DataDir is where the daemon keeps its logs and pages.
func (a *App) DataDir() string { return a.cfg.DataDir }

// Close drains background workers, stops live event streams, and releases DuckDB
// and the store. Close is idempotent via sync.Once and returns all errors joined.
func (a *App) Close() error {
	a.closeOnce.Do(func() {
		a.markHub(api.ActivityHubStopped)
		a.closeRuntimeNotify()
		a.sse.Close()
		a.closeWorkers()

		var errs []error

		if a.stewardHandler != nil {
			if err := a.stewardHandler.Close(); err != nil {
				errs = append(errs, err)
			}
		}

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

func (a *App) closeWorkers() {
	if a.activityLive != nil {
		a.activityLive.Close()
	}

	if a.obsBackup != nil {
		a.obsBackup.Close()
	}

	if a.deliver != nil {
		a.deliver.Close()
	}

	// Before the dispatcher: it types into and reopens sessions through it.
	if a.reviewChanges != nil {
		a.reviewChanges.Close()
	}

	if a.watchMissions != nil {
		a.watchMissions.Close()
	}

	if a.dispatch != nil {
		a.dispatch.Close()
	}

	// After what ends missions: it looks at their folders once more.
	if a.recordChanges != nil {
		a.recordChanges.Close()
	}

	if a.branches != nil {
		a.branches.Close()
	}

	if a.scoutHandler != nil {
		a.scoutHandler.Close()
	}

	if a.knowledgeAuto != nil {
		a.knowledgeAuto.Close()
	}

	if a.improveHandler != nil {
		a.improveHandler.Close()
	}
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
