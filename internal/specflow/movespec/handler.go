// Package movespec is the slice behind POST /v1/projects/{slug}/specs/{id}/move:
// validate column/step transition, verify spec_hash CAS and symlink containment,
// atomically rewrite frontmatter preserving flow.sh tags, update projections,
// and emit SpecChanged (ADR 0001, ADR 0012).
package movespec

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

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

// Handler moves specs across Kanban columns.
type Handler struct {
	bus        Publisher
	projects   Projects
	store      *domain.Store
	index      IndexUpdater
	critReader CriticalQuestionsReader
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

	h.store.LockWrite()
	defer h.store.UnlockWrite()

	proj, sp, absPath, perm, disk, err := h.loadCheckedSpec(project, specID, req.SpecHash)
	if err != nil {
		return api.SpecDetail{}, err
	}

	wf, err := h.resolveWorkflow(proj)
	if err != nil {
		return api.SpecDetail{}, err
	}

	openCritical := 0
	if h.critReader != nil {
		openCritical = h.critReader.OpenCriticalCountsBySpec()[project+"/"+sp.Summary.ID]
	}

	nextStep, nextStatus, nextCol, terminal, err := domain.ValidateWorkflowTransition(
		wf, sp.Summary.Step, sp.Summary.Column, req.Column, req.Step, req.Status, req.Note, openCritical,
	)
	if err != nil {
		return api.SpecDetail{}, err
	}

	now := h.now() // lines a person reads keep the hub's clock (D7); the envelope is UTC
	today := now.Format("2006-01-02")

	updated, err := domain.RewriteFrontmatter(disk, sp.Summary.ID, nextStep, nextStatus, today)
	if err != nil {
		return api.SpecDetail{}, err
	}

	noteLine := ""

	if req.Note != "" {
		cleanNote, _ := domain.ValidateSingleLineLog(req.Note)
		noteLine = fmt.Sprintf("%s — %s", now.Format("2006-01-02 15:04"), cleanNote)
		updated = domain.AppendLogLine(updated, noteLine)
	}

	if err := domain.AtomicWriteFile(absPath, updated, perm); err != nil {
		return api.SpecDetail{}, err
	}

	fresh, ok := domain.ParseSpecFileWithWorkflow(project, sp.Summary.Path, updated, sp.Summary.Archived, wf)
	if !ok {
		return api.SpecDetail{}, fmt.Errorf("movespec: reparse failed for %s", specID)
	}

	fresh = h.store.UpsertSpec(project, fresh)
	h.syncIndex(ctx, project, fresh)

	if err := h.publishMoved(ctx, project, fresh, moved{
		workflowID: wf.ID, terminal: terminal, step: nextStep, status: nextStatus, col: nextCol,
		today: today, noteLine: noteLine, origin: req.Origin,
	}, now); err != nil {
		return api.SpecDetail{}, err
	}

	detail := api.SpecDetail{
		SpecSummary:  fresh.Summary,
		Tasks:        append([]api.SpecTask(nil), fresh.Tasks...),
		AgentContext: fresh.AgentContext,
	}
	detail.AgentContext.ProjectType = proj.Type
	detail.AgentContext.ProjectTags = append([]string(nil), proj.Tags...)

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
	terminal                                               bool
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
		Type:          domain.EventSpecChanged,
		At:            now.UTC(),
		Project:       project,
		Subject:       "spec/" + fresh.Summary.ID,
		Rev:           1,
		CorrelationID: id,
		Data:          payload,
	})
}
