package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	agentsmodule "github.com/mkubasz/agentink/internal/agents/module"
	"github.com/mkubasz/agentink/internal/app/installer"
	"github.com/mkubasz/agentink/internal/app/specbridge"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	inboxmodule "github.com/mkubasz/agentink/internal/inbox/module"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	projectsmodule "github.com/mkubasz/agentink/internal/projects/module"
	specflowmodule "github.com/mkubasz/agentink/internal/specflow/module"
	"github.com/mkubasz/agentink/internal/specflow/obsidianbackup"
	"github.com/mkubasz/agentink/internal/specflow/watchspecs"
)

// composed is the part of a ProfileRuntime that only a composed profile needs: its own route
// tables and the way it shuts itself down (ADR 0072). The default profile is shut down by
// App.Close, so its fields stay empty.
type composed struct {
	pmux, pwebMux *http.ServeMux
	teardown      func() error
}

// isDefault says whether this shell composes the default profile: the one that also owns the
// instance's share, machines and backup.
func (p *ProfileRuntime) isDefault() bool { return p.scope == tenancy.DefaultScope() }

// profileBackup is the Obsidian backup setup of the default profile; other profiles have none.
func (a *App) profileBackup() *obsidianbackup.Options {
	if !a.isDefault() {
		return nil
	}

	return a.obsidianBackup()
}

// composeModules builds the profile's modules on the shell: projects, inbox, agents, scout,
// worlds, ink and spec flow. The default shell and every composed profile run it.
func (a *App) composeModules(cfg config.Config, logger *slog.Logger) {
	a.missions.UseProfiles(a.agentProfiles)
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
	a.newScoutWorldsInk(cfg, logger)
	a.specflowModule = specflowmodule.New(specflowmodule.Deps{
		Bus: a.bus, Projects: a.registry, Index: a.duck,
		Questions:         specbridge.Questions{Qs: a.questions, Store: a.specstore},
		MissionsOverlay:   specbridge.Missions{Missions: a.missions, Qs: a.questions},
		Ask:               a.inboxModule.Ask(),
		Store:             a.specstore,
		WorkflowDir:       a.profilePaths.Workflows(),
		OnChanged:         a.notifySpecsRescanned,
		SyncSkills:        a.installer.HandleSyncProjectWorkflowSkills,
		ProjectRegistered: projdomain.EventRegistered,
		Backup:            a.profileBackup(),
		Logger:            logger,
	})
	a.scanner, a.workflowLib = a.specflowModule.Scanner(), a.specflowModule.Library()
	a.installer.Attach(installer.Deps{
		Registry: a.registry, Scanner: a.scanner, Library: a.workflowLib, InkBin: a.inkBin, Logger: a.logger,
	})
}

// composeProfile is the opener's hook for a profile that is not the default one: it builds a shell
// over the shared host and the opened stores, wires and replays it, and mounts its routes on a mux of
// its own (ADR 0072). On error the half-built shell is closed.
func (h *HostRuntime) composeProfile(p *ProfileRuntime) error {
	a := &App{HostRuntime: h, ProfileRuntime: p}

	a.composeModules(h.cfg, h.logger)

	if err := a.wire(); err != nil {
		_ = a.teardownProfile()

		return err
	}

	if err := a.knowledgeHandler.SyncToDuckDB(context.Background()); err != nil {
		a.logger.Warn("knowledge sync to duckdb failed", "profile", p.scope.Profile, "err", err)
	}

	if a.watchMissions != nil {
		a.watchMissions.ReconcileOnce(context.Background())
	}

	a.hydrateRunningMissionTelemetry()
	_ = a.scanner.ScanAll(context.Background())

	p.pmux, p.pwebMux = http.NewServeMux(), http.NewServeMux()
	a.registerProfileRoutes(p.pmux, p.pwebMux)
	a.dispatch.Restore()

	ctx, cancel := context.WithCancel(context.Background())

	var wg sync.WaitGroup

	wg.Go(func() {
		watchspecs.New(a.registry, a.scanner, a.specstore, a.notifySpecsRescanned, 0, a.logger).Run(ctx)
	})

	var once sync.Once

	p.teardown = func() error {
		var err error

		once.Do(func() {
			cancel()
			wg.Wait()

			err = a.teardownProfile()
		})

		return err
	}

	return nil
}

// teardownProfile stops a composed profile's streams, workers and modules, in the order App.Close
// uses for the default one. The runtime then closes its index and store.
func (a *App) teardownProfile() error {
	a.quiesce()

	errs := []error{a.closeWorkers()}
	errs = append(errs, a.closeModules()...)

	return errors.Join(errs...)
}

// composeError names the profile in a failed compose.
func composeError(scope tenancy.Scope, err error) error {
	return fmt.Errorf("app: compose profile %s/%s: %w", scope.User, scope.Profile, err)
}
