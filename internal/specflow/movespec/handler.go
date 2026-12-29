// Package movespec is the slice behind POST /v1/projects/{slug}/specs/{id}/move:
// validate column/step transition, verify spec_hash CAS and symlink containment,
// atomically rewrite frontmatter preserving flow.sh tags, update projections,
// and emit SpecChanged (ADR 0001, ADR 0012).
package movespec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

var errNoChecks = errors.New("movespec: the workflow asks for checks and this hub keeps none")

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// IndexUpdater updates DuckDB after a successful write.
type IndexUpdater interface {
	UpsertSpec(ctx context.Context, s duckindex.SpecRecord) error
	ReplaceProjectPlans(ctx context.Context, project string, plans []duckindex.PlanRecord) error
}

// CriticalQuestionsReader reports pending critical question counts keyed by "project/specID".
type CriticalQuestionsReader interface {
	OpenCriticalCountsBySpec() map[string]int
}

// Option customizes a movespec Handler.
type Option func(*Handler)

// WithCriticalQuestions enables the require_no_open_critical_questions guard.
func WithCriticalQuestions(r CriticalQuestionsReader) Option {
	return func(h *Handler) { h.critReader = r }
}

// WithChecks enables the guards that ask for an accepted plan and for checks
// that hold (ADR 0074). Without it they refuse.
func WithChecks(c *domain.Checks) Option {
	return func(h *Handler) { h.checks = c }
}

// Handler moves specs across Kanban columns.
type Handler struct {
	bus        Publisher
	projects   Projects
	store      *domain.Store
	index      IndexUpdater
	critReader CriticalQuestionsReader
	checks     *domain.Checks
	now        func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, store *domain.Store, index IndexUpdater, now func() time.Time, opts ...Option) *Handler {
	if now == nil {
		now = time.Now
	}

	h := &Handler{bus: bus, projects: projects, store: store, index: index, now: now}

	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}

	return h
}

// Handle validates the move, checks CAS & symlink safety, atomically rewrites
// the spec file, updates projections, and emits SpecChanged.
func (h *Handler) Handle(ctx context.Context, project, specID string, req api.MoveSpecRequest) (api.SpecDetail, error) {
	if err := domain.ValidateOrigin(req.Origin); err != nil {
		return api.SpecDetail{}, err
	}

	if req.Note != "" {
		if _, err := domain.ValidateSingleLineLog(req.Note); err != nil {
			return api.SpecDetail{}, err
		}
	}

	// Git may take seconds, so what the checks ask is settled before the lock,
	// and under it the move has to be the same one still.
	planned, err := h.plan(project, specID, req)
	if err != nil {
		return api.SpecDetail{}, err
	}

	rests, err := h.decide(ctx, planned, req.Folder)
	if err != nil {
		return api.SpecDetail{}, err
	}

	h.store.LockWrite()
	defer h.store.UnlockWrite()

	m, err := h.plan(project, specID, req)
	if err != nil {
		return api.SpecDetail{}, err
	}

	if m.crossing != planned.crossing {
		return api.SpecDetail{}, domain.ErrConflict
	}

	return h.move(ctx, m, req, rests)
}

// planned is a move that the workflow has, before anything is written.
type planned struct {
	proj     api.Project
	spec     domain.ParsedSpec
	path     string
	perm     os.FileMode
	disk     []byte
	wf       api.WorkflowDefinition
	crossing workflowkit.Crossing

	step, status, col string
	terminal          bool
}

func (h *Handler) plan(project, specID string, req api.MoveSpecRequest) (planned, error) {
	proj, sp, absPath, perm, disk, err := h.loadCheckedSpec(project, specID, req.SpecHash)
	if err != nil {
		return planned{}, err
	}

	wf, err := h.resolveWorkflow(proj)
	if err != nil {
		return planned{}, err
	}

	openCritical := 0
	if h.critReader != nil {
		openCritical = h.critReader.OpenCriticalCountsBySpec()[project+"/"+sp.Summary.ID]
	}

	m := planned{proj: proj, spec: sp, path: absPath, perm: perm, disk: disk, wf: wf}

	m.step, m.status, m.col, m.terminal, err = domain.ValidateWorkflowTransition(
		wf, sp.Summary.Step, sp.Summary.Column, req.Column, req.Step, req.Status, req.Note, openCritical,
	)
	if err != nil {
		return planned{}, err
	}

	m.crossing, err = workflowkit.CrossingOf(wf, sp.Summary.Step, sp.Summary.Status, m.col, m.status)
	if err != nil {
		return planned{}, fmt.Errorf("%w: %w", domain.ErrDisallowedTransition, err)
	}

	return m, nil
}

// decide asks a guarded move for its plan and its checks in the checkout in folder.
func (h *Handler) decide(ctx context.Context, m planned, folder string) (domain.Acceptance, error) {
	if m.crossing.Guard == "" {
		return domain.Acceptance{}, nil
	}

	if h.checks == nil {
		return domain.Acceptance{}, errNoChecks
	}

	at, err := h.checks.Open(ctx, m.proj, folder, m.spec.Summary.ID)
	if err != nil {
		return domain.Acceptance{}, err
	}

	return h.checks.Decide(ctx, at, m.crossing)
}

// move stores what the move rests on, writes the spec and says so.
func (h *Handler) move(ctx context.Context, m planned, req api.MoveSpecRequest, rests domain.Acceptance) (api.SpecDetail, error) {
	project, sp := m.proj.Slug, m.spec

	now := h.now() // lines a person reads keep the hub's clock (D7); the envelope is UTC
	today := now.Format("2006-01-02")

	updated, err := domain.RewriteFrontmatter(m.disk, sp.Summary.ID, m.step, m.status, today)
	if err != nil {
		return api.SpecDetail{}, err
	}

	noteLine := ""

	if req.Note != "" {
		cleanNote, _ := domain.ValidateSingleLineLog(req.Note)
		noteLine = fmt.Sprintf("%s — %s", now.Format("2006-01-02 15:04"), cleanNote)
		updated = domain.AppendLogLine(updated, noteLine)
	}

	if rests.Stored() != "" {
		e, err := rests.Event(project, now)
		if err != nil {
			return api.SpecDetail{}, err
		}

		if err := h.bus.Publish(ctx, e); err != nil {
			return api.SpecDetail{}, err
		}
	}

	if err := domain.AtomicWriteFile(m.path, updated, m.perm); err != nil {
		return api.SpecDetail{}, err
	}

	fresh, ok := domain.ParseSpecFileWithWorkflow(project, sp.Summary.Path, updated, sp.Summary.Archived, m.wf)
	if !ok {
		return api.SpecDetail{}, fmt.Errorf("movespec: reparse failed for %s", sp.Summary.ID)
	}

	fresh = h.store.UpsertSpec(project, fresh)
	h.syncIndex(ctx, project, fresh)

	if err := h.publishMoved(ctx, project, fresh, moved{
		workflowID: m.wf.ID, terminal: m.terminal, checked: rests.Closing, wasDone: m.crossing.WasDone,
		step: m.step, status: m.status, col: m.col, today: today, noteLine: noteLine, origin: req.Origin,
	}, now); err != nil {
		return api.SpecDetail{}, err
	}

	detail := api.SpecDetail{
		SpecSummary:  fresh.Summary,
		Tasks:        append([]api.SpecTask(nil), fresh.Tasks...),
		AgentContext: fresh.AgentContext,
	}
	detail.AgentContext.ProjectType = m.proj.Type
	detail.AgentContext.ProjectTags = append([]string(nil), m.proj.Tags...)

	return detail, nil
}

func (h *Handler) syncIndex(ctx context.Context, project string, fresh domain.ParsedSpec) {
	if h.index == nil {
		return
	}

	_ = h.index.UpsertSpec(ctx, domain.ToDuckSpec(fresh))

	plans := h.store.ListPlans(project)
	dPlans := make([]duckindex.PlanRecord, 0, len(plans))

	for _, pl := range plans {
		dPlans = append(dPlans, domain.ToDuckPlan(pl))
	}

	_ = h.index.ReplaceProjectPlans(ctx, project, dPlans)
}

func (h *Handler) loadCheckedSpec(project, specID, wantHash string) (api.Project, domain.ParsedSpec, string, os.FileMode, []byte, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, domain.ErrNotFound
	}

	sp, ok := h.store.GetSpec(project, specID)
	if !ok {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, domain.ErrNotFound
	}

	absPath, err := domain.SafeFilePath(proj.Path, sp.Summary.Path)
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("movespec: stat: %w", err)
	}

	disk, err := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("movespec: read: %w", err)
	}

	if wantHash == "" || domain.SpecHash(disk) != wantHash {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, domain.ErrConflict
	}

	return proj, sp, absPath, info.Mode().Perm(), disk, nil
}

func (h *Handler) resolveWorkflow(proj api.Project) (api.WorkflowDefinition, error) {
	wf, present, err := domain.LoadProjectWorkflow(proj.Path)
	if present {
		if err != nil {
			h.store.SetWorkflow(proj.Slug, api.ProjectWorkflow{
				Project:    proj.Slug,
				Definition: domain.DefaultSpecFlowWorkflow(),
				Error:      err.Error(),
			})

			return api.WorkflowDefinition{}, err
		}

		h.store.SetWorkflow(proj.Slug, api.ProjectWorkflow{
			Project:    proj.Slug,
			Definition: wf,
		})

		return wf, nil
	}

	def := domain.DefaultSpecFlowWorkflow()
	h.store.SetWorkflow(proj.Slug, api.ProjectWorkflow{
		Project:    proj.Slug,
		Definition: def,
	})

	return def, nil
}

// moved is what one move changed, for its event.
type moved struct {
	workflowID, step, status, col, today, noteLine, origin string
	terminal, checked, wasDone                             bool
}

func (h *Handler) publishMoved(ctx context.Context, project string, fresh domain.ParsedSpec, m moved, now time.Time) error {
	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID:     fresh.Summary.ID,
		Title:      fresh.Summary.Title,
		Path:       fresh.Summary.Path,
		Vault:      fresh.AgentContext.Vault,
		Step:       m.step,
		Status:     m.status,
		Column:     m.col,
		WorkflowID: m.workflowID,
		Terminal:   m.terminal,
		Checked:    m.checked,
		WasDone:    m.wasDone,
		Branch:     fresh.Summary.Branch,
		Updated:    m.today,
		SpecHash:   fresh.Summary.SpecHash,
		Note:       m.noteLine,
		Action:     "move",
		Origin:     m.origin,
	})
	if err != nil {
		return fmt.Errorf("movespec: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return h.bus.Publish(ctx, eventlog.Envelope{
		ID:            id,
		SchemaVersion: domain.SpecChangedSchemaVersion,
		Type:          domain.EventSpecChanged,
		At:            now.UTC(),
		Project:       project,
		Subject:       "spec/" + fresh.Summary.ID,
		Rev:           1,
		CorrelationID: id,
		Data:          payload,
	})
}
