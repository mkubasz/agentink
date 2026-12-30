// Package module wires the specflow context: the workspace scanner, the spec,
// workflow, plan, check and review routes and the Obsidian backup reaction
// (ADR 0052, ADR 0074, ADR 0076). It is the only package of the context that
// knows which slices exist.
package module

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/acceptplan"
	"github.com/mkubasz/agentink/internal/specflow/domain"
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
)

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves the registered projects.
type Projects interface {
	Get(slug string) (api.Project, error)
	List() []api.Project
}

// Questions is what the specs read of the inbox: open and critical counts.
type Questions interface {
	RowsBySpec(project, specID string) []api.InboxRow
	OpenCountsBySpec() map[string]int
	OpenCriticalCountsBySpec() map[string]int
}

// Deps is what specflow needs from the rest of the hub. Each field is the
// narrowest thing the module uses, so tests pass fakes.
type Deps struct {
	Bus             Publisher
	Projects        Projects
	Index           syncworkspace.IndexSink
	Questions       Questions
	MissionsOverlay syncworkspace.MissionsOverlay
	// Ask puts waiver questions into the owner's inbox (ADR 0074).
	Ask recordcheck.Questions
	// Store is the spec and plan read model. The hub owns it because the inbox
	// and the branch relay read it too; nil makes the module create one.
	Store *domain.Store
	// Checks is the event-sourced check/waiver/review projection; nil makes the
	// module create one.
	Checks *domain.Checks
	// WorkflowDir is where the owner's workflow presets are kept.
	WorkflowDir string
	// OnChanged is told after a plan changes, so the panel can refresh.
	OnChanged func(project string)
	// SyncSkills serves POST /v1/projects/{slug}/workflow/sync-skills, which
	// installs skills into the project and so stays with the hub.
	SyncSkills http.HandlerFunc
	// ProjectRegistered is the type of the projects context's registration event,
	// after which the project's workspace is scanned. Empty scans nothing.
	ProjectRegistered string
	// Backup configures the Obsidian backup reaction; nil leaves it off.
	Backup *obsidianbackup.Options
	Logger *slog.Logger
}

// Module is the specflow context.
type Module struct {
	store        *domain.Store
	checks       *domain.Checks
	library      *workflowkit.WorkflowLibrary
	scanner      *syncworkspace.Scanner
	workflow     *manageworkflow.Handler
	plans        *manageplan.Handler
	move         http.Handler
	logSpec      http.Handler
	level        http.Handler
	register     http.Handler
	recordCheck  *recordcheck.Handler
	acceptPlan   *acceptplan.Handler
	recordReview *recordreview.Handler
	editSpec     *editspec.Handler
	syncSkil     http.HandlerFunc
	projects     Projects
	onNew        string
	backup       *obsidianbackup.Worker
}

// New builds the scanner, the checks projection, and the slices.
func New(d Deps) *Module {
	m := &Module{store: d.Store, checks: d.Checks, projects: d.Projects, onNew: d.ProjectRegistered, syncSkil: d.SyncSkills}
	if m.store == nil {
		m.store = domain.NewStore()
	}

	if m.checks == nil {
		m.checks = domain.NewChecks()
	}

	m.library = workflowkit.NewWorkflowLibrary(d.WorkflowDir)
	m.scanner = syncworkspace.New(d.Projects, m.store, d.Index, d.Questions).WithLogger(d.Logger).WithMissionsOverlay(d.MissionsOverlay)
	m.workflow = manageworkflow.New(d.Projects, m.library, m.scanner, d.Bus, nil)
	m.plans = manageplan.New(d.Projects, m.store, d.Index, manageplan.WithOnChanged(d.OnChanged))
	m.move = movespec.New(d.Bus, d.Projects, m.store, d.Index, nil, movespec.WithCriticalQuestions(d.Questions), movespec.WithChecks(m.checks))
	m.logSpec = logspec.New(d.Bus, d.Projects, m.store, d.Index, nil)
	m.level = setlevel.New(d.Bus, d.Projects, m.store, d.Index, nil)
	m.register = registerspec.New(d.Bus, d.Projects, m.scanner, nil)
	m.recordCheck = recordcheck.New(d.Bus, d.Projects, m.checks, d.Ask, nil)
	m.acceptPlan = acceptplan.New(d.Bus, d.Projects, m.checks, nil)
	m.recordReview = recordreview.New(d.Bus, d.Projects, m.checks, nil)
	m.editSpec = editspec.New(d.Bus, d.Projects, m.checks, m.store, d.Index, nil)

	if d.Backup != nil {
		m.backup = obsidianbackup.New(*d.Backup)
	}

	return m
}

// Store is the read model of every spec and plan.
func (m *Module) Store() *domain.Store { return m.store }

// Checks is the event-sourced projection of gate rows, waivers and review rounds.
func (m *Module) Checks() *domain.Checks { return m.checks }

// Scanner reads the projects' workspaces into the store.
func (m *Module) Scanner() *syncworkspace.Scanner { return m.scanner }

// Library is the owner's workflow presets.
func (m *Module) Library() *workflowkit.WorkflowLibrary { return m.library }

// EditSpec writes accepted improvement proposals into a spec file.
func (m *Module) EditSpec() *editspec.Handler { return m.editSpec }

// RegisterProjections replays check, plan, waiver, review and spec events into Checks.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("specflow.checks", func(_ context.Context, e eventlog.Envelope) error {
		return m.checks.Apply(e)
	})
}

// RegisterReactions scans a project when it is registered and, when configured,
// backs a changed spec up to Obsidian.
func (m *Module) RegisterReactions(b *bus.Bus) {
	if m.onNew != "" {
		b.React("specflow.syncworkspace", func(ctx context.Context, e eventlog.Envelope) error {
			if proj, err := m.projects.Get(e.Project); err == nil {
				_ = m.scanner.ScanProject(ctx, proj)
			}

			return nil
		}, m.onNew)
	}

	if m.backup != nil {
		b.React("specflow.obsidianbackup", m.backup.Handle, domain.EventSpecChanged)
	}
}

// RegisterRoutes adds the read routes both listeners serve alike (ADR 0076).
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/workflows", http.HandlerFunc(m.scanner.HandleListWorkflows))
	mux.Handle("GET /v1/workflow-presets", http.HandlerFunc(m.workflow.HandleListPresets))
	mux.Handle("GET /v1/projects/{slug}/workflow", http.HandlerFunc(m.workflow.HandleGetProjectWorkflow))
	mux.Handle("GET /v1/specs", http.HandlerFunc(m.scanner.HandleListSpecs))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}", http.HandlerFunc(m.scanner.HandleGetSpec))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}/checks", http.HandlerFunc(m.recordCheck.HandleRead))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}/review-report", http.HandlerFunc(m.recordReview.ServeReport))
	mux.Handle("GET /v1/plans", http.HandlerFunc(m.scanner.HandleListPlans))
}

// RegisterSocketRoutes adds the spec, check, workflow and plan writes of the
// local Unix socket. Owner-only routes such as checks/{row}/pass are omitted
// so agents on the socket receive 404 (ADR 0074, ADR 0076).
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	m.registerWrites(mux, func(next http.Handler) http.Handler { return next })
}

// RegisterWebRoutes adds the same writes plus owner-only check routes to the
// web listener behind guard so RemoteHandler receives 403 while local web and
// shell callers are allowed (ADR 0013, ADR 0074, ADR 0076).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	m.registerWrites(mux, guard)
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass", guard(http.HandlerFunc(m.recordCheck.HandlePass)))
}

func (m *Module) registerWrites(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("PUT /v1/workflow-presets/{id}", wrap(http.HandlerFunc(m.workflow.HandleSavePreset)))
	mux.Handle("DELETE /v1/workflow-presets/{id}", wrap(http.HandlerFunc(m.workflow.HandleDeletePreset)))
	mux.Handle("PUT /v1/projects/{slug}/workflow", wrap(http.HandlerFunc(m.workflow.HandleSaveProjectWorkflow)))
	mux.Handle("POST /v1/projects/{slug}/workflow/sync-skills", wrap(m.syncSkil))
	mux.Handle("POST /v1/workflows/transform-prompt", wrap(http.HandlerFunc(m.workflow.HandleTransformPrompt)))
	mux.Handle("POST /v1/projects/{slug}/specs", wrap(m.register))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/move", wrap(m.move))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/log", wrap(m.logSpec))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/level", wrap(m.level))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/results", wrap(m.recordCheck))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver", wrap(http.HandlerFunc(m.recordCheck.HandleWaive)))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/plan", wrap(m.acceptPlan))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/checks/ready", wrap(http.HandlerFunc(m.acceptPlan.ServeReady)))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/review-rounds", wrap(m.recordReview))
	mux.Handle("POST /v1/projects/{slug}/plans", wrap(http.HandlerFunc(m.plans.HandleCreate)))
	mux.Handle("PATCH /v1/projects/{slug}/plans/{id}", wrap(http.HandlerFunc(m.plans.HandleUpdate)))
	mux.Handle("POST /v1/workspace/refresh", wrap(http.HandlerFunc(m.scanner.HandleRefresh)))
}

// Close drains the Obsidian backup queue. It is idempotent.
func (m *Module) Close() error {
	if m.backup != nil {
		m.backup.Close()
	}

	return nil
}
