// Package setlevel is the slice behind POST /v1/projects/{slug}/specs/{id}/level
// (INK-8 R16): verify spec_hash, write the spec's level: and one log line in
// flow.sh's shape, and emit SpecChanged{action: level}. The floor rules (only
// the owner lowers a level) stay in flow.sh; the hub only writes.
package setlevel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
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

// Handler sets spec levels.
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

// Handle writes the level and its log line `level <level> — <note>`, in
// the hub's clock like every line flow.sh writes (D7).
func (h *Handler) Handle(ctx context.Context, project, specID string, cmd Command) (api.SpecDetail, error) {
	if err := domain.ValidateOrigin(cmd.Origin); err != nil {
		return api.SpecDetail{}, err
	}

	if err := domain.ValidateLevel(cmd.Level); err != nil {
		return api.SpecDetail{}, err
	}

	note, err := domain.ValidateSingleLineLog(cmd.Note)
	if err != nil {
		return api.SpecDetail{}, err
	}

	h.store.LockWrite()
	defer h.store.UnlockWrite()

	proj, sp, absPath, perm, disk, err := h.load(project, specID, cmd.SpecHash)
	if err != nil {
		return api.SpecDetail{}, err
	}

	updated, err := domain.SetLevelField(disk, cmd.Level)
	if err != nil {
		return api.SpecDetail{}, err
	}

	now := h.now()
	entry := fmt.Sprintf("%s — level %s — %s", now.Format("2006-01-02 15:04"), cmd.Level, note)
	updated = domain.AppendLogLine(updated, entry)

	if err := domain.AtomicWriteFile(absPath, updated, perm); err != nil {
		return api.SpecDetail{}, err
	}

	wf := h.store.Workflow(project).Definition

	fresh, ok := domain.ParseSpecFileWithWorkflow(project, sp.Summary.Path, updated, sp.Summary.Archived, wf)
	if !ok {
		return api.SpecDetail{}, fmt.Errorf("setlevel: reparse failed for %s", specID)
	}

	fresh = h.store.UpsertSpec(project, fresh)
	if h.index != nil {
		_ = h.index.UpsertSpec(ctx, domain.ToDuckSpec(fresh))
	}

	if err := h.publish(ctx, project, fresh, wf, entry, cmd.Origin, now); err != nil {
		return api.SpecDetail{}, err
	}

	detail := api.SpecDetail{SpecSummary: fresh.Summary, Tasks: append([]api.SpecTask(nil), fresh.Tasks...), AgentContext: fresh.AgentContext}
	detail.AgentContext.ProjectType = proj.Type
	detail.AgentContext.ProjectTags = append([]string(nil), proj.Tags...)

	return detail, nil
}

func (h *Handler) load(project, specID, wantHash string) (api.Project, domain.ParsedSpec, string, os.FileMode, []byte, error) {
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
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("setlevel: stat: %w", err)
	}

	disk, err := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, fmt.Errorf("setlevel: read: %w", err)
	}

	if wantHash == "" || domain.SpecHash(disk) != wantHash {
		return api.Project{}, domain.ParsedSpec{}, "", 0, nil, domain.ErrConflict
	}

	return proj, sp, absPath, info.Mode().Perm(), disk, nil
}

func (h *Handler) publish(ctx context.Context, project string, fresh domain.ParsedSpec, wf api.WorkflowDefinition, entry, origin string, now time.Time) error {
	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID:     fresh.Summary.ID,
		Title:      fresh.Summary.Title,
		Path:       fresh.Summary.Path,
		Vault:      fresh.AgentContext.Vault,
		Step:       fresh.Summary.Step,
		Status:     fresh.Summary.Status,
		Column:     fresh.Summary.Column,
		WorkflowID: wf.ID,
		Terminal:   domain.IsTerminal(wf, fresh.Summary.Column, fresh.Summary.Status),
		Branch:     fresh.Summary.Branch,
		Updated:    fresh.Summary.Updated,
		SpecHash:   fresh.Summary.SpecHash,
		Note:       entry,
		Action:     ActionLevel,
		Origin:     origin,
	})
	if err != nil {
		return fmt.Errorf("setlevel: marshal event: %w", err)
	}

	id := eventlog.NewID(now)

	return h.bus.Publish(ctx, eventlog.Envelope{ //nolint:wrapcheck // the bus's own error
		ID: id, SchemaVersion: domain.SpecChangedSchemaVersion, Type: domain.EventSpecChanged, At: now.UTC(), Project: project,
		Subject: "spec/" + fresh.Summary.ID, Rev: 1, CorrelationID: id, Data: payload,
	})
}

// ServeHTTP handles POST /v1/projects/{slug}/specs/{id}/level.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var cmd Command
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	detail, err := h.Handle(r.Context(), r.PathValue("slug"), r.PathValue("id"), cmd)

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, detail)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrBadLevel), errors.Is(err, domain.ErrBadOrigin), errors.Is(err, domain.ErrMultilineLog),
		errors.Is(err, domain.ErrEmptyLogMessage), errors.Is(err, domain.ErrPathEscape):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
