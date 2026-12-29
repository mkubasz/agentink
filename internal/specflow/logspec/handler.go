// Package logspec is the slice behind POST /v1/projects/{slug}/specs/{id}/log:
// reject multiline input, verify spec_hash CAS and symlink containment, append
// a timestamped line under ## Log without mutating step/status/tags, and emit
// SpecChanged (ADR 0001, ADR 0012).
package logspec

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
}

// Handler appends log lines to specs.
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

// Handle appends a single-line timestamped entry under ## Log without touching
// frontmatter step, status or tags.
func (h *Handler) Handle(ctx context.Context, project, specID string, req api.LogSpecRequest) (api.SpecDetail, error) {
	msg, err := domain.ValidateSingleLineLog(req.Message)
	if err != nil {
		return api.SpecDetail{}, err
	}

	h.store.LockWrite()
	defer h.store.UnlockWrite()

	proj, sp, absPath, perm, disk, err := h.loadCheckedSpec(project, specID, req.SpecHash)
	if err != nil {
		return api.SpecDetail{}, err
	}

	now := h.now() // the line keeps the hub's clock (D7); the envelope is UTC
	entry := fmt.Sprintf("%s — %s", now.Format("2006-01-02 15:04"), msg)
	updated := domain.AppendLogLine(disk, entry)

	if err := domain.AtomicWriteFile(absPath, updated, perm); err != nil {
		return api.SpecDetail{}, err
	}

	pw := h.store.Workflow(project)
	wf := pw.Definition

	fresh, ok := domain.ParseSpecFileWithWorkflow(project, sp.Summary.Path, updated, sp.Summary.Archived, wf)
	if !ok {
		return api.SpecDetail{}, fmt.Errorf("logspec: reparse failed for %s", specID)
	}

	fresh = h.store.UpsertSpec(project, fresh)
	if h.index != nil {
		_ = h.index.UpsertSpec(ctx, domain.ToDuckSpec(fresh))
	}

	terminal := domain.IsTerminal(wf, fresh.Summary.Column, fresh.Summary.Status)
	if err := h.publishLogged(ctx, project, fresh, wf.ID, terminal, entry, now); err != nil {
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
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("logspec: stat: %w", err)
	}

	disk, err := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("logspec: read: %w", err)
	}

	if wantHash == "" || domain.SpecHash(disk) != wantHash {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, domain.ErrConflict
	}

	return proj, sp, absPath, info.Mode().Perm(), disk, nil
}

func (h *Handler) publishLogged(ctx context.Context, project string, fresh domain.ParsedSpec, workflowID string, terminal bool, entry string, now time.Time) error {
	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID:     fresh.Summary.ID,
		Title:      fresh.Summary.Title,
		Path:       fresh.Summary.Path,
		Vault:      fresh.AgentContext.Vault,
		Step:       fresh.Summary.Step,
		Status:     fresh.Summary.Status,
		Column:     fresh.Summary.Column,
		WorkflowID: workflowID,
		Terminal:   terminal,
		Branch:     fresh.Summary.Branch,
		Updated:    fresh.Summary.Updated,
		SpecHash:   fresh.Summary.SpecHash,
		Note:       entry,
		Action:     "log",
	})
	if err != nil {
		return fmt.Errorf("logspec: marshal event: %w", err)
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
