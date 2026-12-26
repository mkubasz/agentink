// Package module wires the specflow context: the workspace scanner, the spec,
// workflow and plan routes and the Obsidian backup reaction (ADR 0052). It is
// the only package of the context that knows which slices exist.
package module

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/logspec"
	"github.com/mkubasz/agentink/internal/specflow/manageplan"
	"github.com/mkubasz/agentink/internal/specflow/manageworkflow"
	"github.com/mkubasz/agentink/internal/specflow/movespec"
	"github.com/mkubasz/agentink/internal/specflow/obsidianbackup"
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
	Bus       Publisher
	Projects  Projects
	Index     syncworkspace.IndexSink
	Questions Questions
	// Store is the spec and plan read model. The hub owns it because the inbox
	// and the branch relay read it too; nil makes the module create one.
	Store *domain.Store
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
	store    *domain.Store
	library  *workflowkit.WorkflowLibrary
	scanner  *syncworkspace.Scanner
	workflow *manageworkflow.Handler
	plans    *manageplan.Handler
	move     http.Handler
	logSpec  http.Handler
	level    http.Handler
	register http.Handler
	syncSkil http.HandlerFunc
	projects Projects
	onNew    string
	backup   *obsidianbackup.Worker
}

// New builds the scanner and the slices.
func New(d Deps) *Module {
	m := &Module{store: d.Store, projects: d.Projects, onNew: d.ProjectRegistered, syncSkil: d.SyncSkills}
	if m.store == nil {
		m.store = domain.NewStore()
	}

	m.library = workflowkit.NewWorkflowLibrary(d.WorkflowDir)
	m.scanner = syncworkspace.New(d.Projects, m.store, d.Index, d.Questions).WithLogger(d.Logger)
	m.workflow = manageworkflow.New(d.Projects, m.library, m.scanner, d.Bus, nil)
	m.plans = manageplan.New(d.Projects, m.store, d.Index, manageplan.WithOnChanged(d.OnChanged))
	m.move = movespec.New(d.Bus, d.Projects, m.store, d.Index, nil, movespec.WithCriticalQuestions(d.Questions))
	m.logSpec = logspec.New(d.Bus, d.Projects, m.store, d.Index, nil)
	m.level = setlevel.New(d.Bus, d.Projects, m.store, d.Index, nil)
	m.register = registerspec.New(d.Bus, d.Projects, m.scanner, nil)

	if d.Backup != nil {
		m.backup = obsidianbackup.New(*d.Backup)
	}

	return m
}

// Store is the read model of every spec and plan.
func (m *Module) Store() *domain.Store { return m.store }

// Scanner reads the projects' workspaces into the store.
func (m *Module) Scanner() *syncworkspace.Scanner { return m.scanner }

// Library is the owner's workflow presets.
func (m *Module) Library() *workflowkit.WorkflowLibrary { return m.library }

// RegisterProjections is empty: the scanner fills the store, not the bus.
func (m *Module) RegisterProjections(*bus.Bus) {}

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

// RegisterRoutes adds the reads and the spec writes both listeners serve alike.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/workflows", http.HandlerFunc(m.scanner.HandleListWorkflows))
	mux.Handle("GET /v1/workflow-presets", http.HandlerFunc(m.workflow.HandleListPresets))
	mux.Handle("GET /v1/projects/{slug}/workflow", http.HandlerFunc(m.workflow.HandleGetProjectWorkflow))
	mux.Handle("POST /v1/workflows/transform-prompt", http.HandlerFunc(m.workflow.HandleTransformPrompt))
	mux.Handle("GET /v1/specs", http.HandlerFunc(m.scanner.HandleListSpecs))
	mux.Handle("GET /v1/projects/{slug}/specs/{id}", http.HandlerFunc(m.scanner.HandleGetSpec))
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/move", m.move)
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/log", m.logSpec)
	mux.Handle("POST /v1/projects/{slug}/specs/{id}/level", m.level)
	mux.Handle("POST /v1/projects/{slug}/specs", m.register)
	mux.Handle("GET /v1/plans", http.HandlerFunc(m.scanner.HandleListPlans))
	mux.Handle("POST /v1/workspace/refresh", http.HandlerFunc(m.scanner.HandleRefresh))
}

// RegisterSocketRoutes adds the workflow and plan writes of the Unix socket.
func (m *Module) RegisterSocketRoutes(mux *http.ServeMux) {
	m.registerWrites(mux, func(next http.Handler) http.Handler { return next })
}

// RegisterWebRoutes adds the same writes to the loopback listener behind guard (ADR 0013).
func (m *Module) RegisterWebRoutes(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	m.registerWrites(mux, guard)
}

func (m *Module) registerWrites(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("PUT /v1/workflow-presets/{id}", wrap(http.HandlerFunc(m.workflow.HandleSavePreset)))
	mux.Handle("DELETE /v1/workflow-presets/{id}", wrap(http.HandlerFunc(m.workflow.HandleDeletePreset)))
	mux.Handle("PUT /v1/projects/{slug}/workflow", wrap(http.HandlerFunc(m.workflow.HandleSaveProjectWorkflow)))
	mux.Handle("POST /v1/projects/{slug}/workflow/sync-skills", wrap(m.syncSkil))
	mux.Handle("POST /v1/projects/{slug}/plans", wrap(http.HandlerFunc(m.plans.HandleCreate)))
	mux.Handle("PATCH /v1/projects/{slug}/plans/{id}", wrap(http.HandlerFunc(m.plans.HandleUpdate)))
}

// Close drains the Obsidian backup queue. It is idempotent.
func (m *Module) Close() error {
	if m.backup != nil {
		m.backup.Close()
	}

	return nil
}
