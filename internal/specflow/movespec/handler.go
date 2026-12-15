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

// Handler moves specs across Kanban columns.
type Handler struct {
	bus      Publisher
	projects Projects
	store    *domain.Store
	index    IndexUpdater
	now      func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, store *domain.Store, index IndexUpdater, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, store: store, index: index, now: now}
}

// Handle validates the move, checks CAS & symlink safety, atomically rewrites
// the spec file, updates projections, and emits SpecChanged.
func (h *Handler) Handle(ctx context.Context, project, specID string, req api.MoveSpecRequest) (api.SpecDetail, error) {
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

	nextStep, nextStatus, nextCol, err := domain.TransitionFor(req.Column, req.Step, req.Status, sp.Summary.Step)
	if err != nil {
		return api.SpecDetail{}, err
	}

	now := h.now().UTC()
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

	fresh, ok := domain.ParseSpecFile(project, sp.Summary.Path, updated, sp.Summary.Archived)
	if !ok {
		return api.SpecDetail{}, fmt.Errorf("movespec: reparse failed for %s", specID)
	}

	fresh = h.store.UpsertSpec(project, fresh)
	if h.index != nil {
		_ = h.index.UpsertSpec(ctx, domain.ToDuckSpec(fresh))

		plans := h.store.ListPlans(project)
		dPlans := make([]duckindex.PlanRecord, 0, len(plans))

		for _, pl := range plans {
			dPlans = append(dPlans, domain.ToDuckPlan(pl))
		}

		_ = h.index.ReplaceProjectPlans(ctx, project, dPlans)
	}

	if err := h.publishMoved(ctx, project, fresh, nextStep, nextStatus, nextCol, today, noteLine, now); err != nil {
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

func (h *Handler) publishMoved(ctx context.Context, project string, fresh domain.ParsedSpec, step, status, col, today, noteLine string, now time.Time) error {
	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID:   fresh.Summary.ID,
		Title:    fresh.Summary.Title,
		Path:     fresh.Summary.Path,
		Vault:    fresh.AgentContext.Vault,
		Step:     step,
		Status:   status,
		Column:   col,
		Branch:   fresh.Summary.Branch,
		Updated:  today,
		SpecHash: fresh.Summary.SpecHash,
		Note:     noteLine,
		Action:   "move",
	})
	if err != nil {
		return fmt.Errorf("movespec: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return h.bus.Publish(ctx, eventlog.Envelope{
		ID:            id,
		Type:          domain.EventSpecChanged,
		At:            now,
		Project:       project,
		Subject:       "spec/" + fresh.Summary.ID,
		Rev:           1,
		CorrelationID: id,
		Data:          payload,
	})
}
