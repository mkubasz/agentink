// Package manageplan serves project-scoped Base Plan creation and YAML
// frontmatter health updates under docs/plans/*.md with EvalSymlinks
// containment, store.LockWrite serialization, and plan_hash CAS (ADR 0020).
package manageplan

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

const (
	plansDirRel     = "docs/plans"
	planDirPerm     = 0o755
	planFilePerm    = 0o644
	bodyTooLargeMsg = "request body too large"
)

// Projects resolves a registered repository by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// IndexUpdater syncs updated project plans into DuckDB.
type IndexUpdater interface {
	ReplaceProjectPlans(ctx context.Context, project string, plans []duckindex.PlanRecord) error
}

// Option customizes a manageplan Handler.
type Option func(*Handler)

// WithOnChanged registers a callback invoked after a plan is created or
// updated so the hub can broadcast a SpecsRescanned SSE notification.
func WithOnChanged(fn func(project string)) Option {
	return func(h *Handler) { h.onChanged = fn }
}

// Handler creates and updates repository base plan files under docs/plans/.
type Handler struct {
	projects  Projects
	store     *domain.Store
	index     IndexUpdater
	onChanged func(project string)
}

// New constructs a base plan write handler.
func New(projects Projects, store *domain.Store, index IndexUpdater, opts ...Option) *Handler {
	h := &Handler{
		projects: projects,
		store:    store,
		index:    index,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}

	return h
}

// HandleCreate serves POST /v1/projects/{slug}/plans.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	var req api.CreatePlanRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	pl, err := h.Create(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writePlanError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusCreated, api.PlanResponse{Plan: pl})
}

// HandleUpdate serves PATCH /v1/projects/{slug}/plans/{id}.
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	var req api.UpdatePlanRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	pl, err := h.Update(r.Context(), r.PathValue("slug"), r.PathValue("id"), req)
	if err != nil {
		writePlanError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, api.PlanResponse{Plan: pl})
}

// Create validates req, creates <project>/docs/plans/<id>.md atomically inside
// verified symlink containment, refreshes store & DuckDB, and notifies onChanged.
func (h *Handler) Create(ctx context.Context, project string, req api.CreatePlanRequest) (api.PlanView, error) {
	if err := domain.ValidatePlanID(req.ID); err != nil {
		return api.PlanView{}, err
	}

	content, err := domain.RenderNewPlanMarkdown(req.Title, req.Health, req.Summary)
	if err != nil {
		return api.PlanView{}, err
	}

	pl, err := h.createLocked(ctx, project, req.ID, content)
	if err != nil {
		return api.PlanView{}, err
	}

	if h.onChanged != nil {
		h.onChanged(project)
	}

	return pl, nil
}

func (h *Handler) createLocked(ctx context.Context, project, planID string, content []byte) (api.PlanView, error) {
	h.store.LockWrite()
	defer h.store.UnlockWrite()

	proj, err := h.projects.Get(project)
	if err != nil {
		return api.PlanView{}, domain.ErrNotFound
	}

	relPath := path.Join(plansDirRel, planID+".md")

	absPath, err := domain.SafeNewFilePath(proj.Path, relPath)
	if err != nil {
		return api.PlanView{}, err
	}

	parentDir := filepath.Dir(absPath)
	if err := os.MkdirAll(parentDir, planDirPerm); err != nil { //nolint:gosec // plan files live in the owner's repository, where 0755 directories are the convention
		return api.PlanView{}, fmt.Errorf("manageplan: mkdir %s: %w", plansDirRel, err)
	}

	// Re-verify containment after directory creation before touching disk.
	absPath, err = domain.SafeNewFilePath(proj.Path, relPath)
	if err != nil {
		return api.PlanView{}, err
	}

	if _, statErr := os.Lstat(absPath); statErr == nil {
		return api.PlanView{}, domain.ErrPlanExists
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return api.PlanView{}, fmt.Errorf("manageplan: stat target: %w", statErr)
	}

	if err := domain.AtomicWriteFile(absPath, content, planFilePerm); err != nil {
		return api.PlanView{}, err
	}

	return h.commitPlanLocked(ctx, project, relPath, content)
}

// Update validates req, checks plan_hash CAS under store.LockWrite, rewrites
// only YAML frontmatter health while preserving body bytes and file mode,
// refreshes store & DuckDB, and notifies onChanged.
func (h *Handler) Update(ctx context.Context, project, planID string, req api.UpdatePlanRequest) (api.PlanView, error) {
	if err := validatePatchInputs(planID, req); err != nil {
		return api.PlanView{}, err
	}

	pl, err := h.updateLocked(ctx, project, planID, req.PlanHash, *req.Health)
	if err != nil {
		return api.PlanView{}, err
	}

	if h.onChanged != nil {
		h.onChanged(project)
	}

	return pl, nil
}

func validatePatchInputs(planID string, req api.UpdatePlanRequest) error {
	if planID == "" || strings.ContainsAny(planID, "/\\:\x00") || planID == "." || planID == ".." || strings.Contains(planID, "..") {
		return fmt.Errorf("%w: %q", domain.ErrPathEscape, planID)
	}

	if strings.TrimSpace(req.PlanHash) == "" {
		return domain.ErrMissingPlanHash
	}

	if req.Health == nil {
		return domain.ErrMissingHealth
	}

	return domain.ValidatePlanHealth(*req.Health)
}

func (h *Handler) updateLocked(ctx context.Context, project, planID, wantHash, health string) (api.PlanView, error) {
	h.store.LockWrite()
	defer h.store.UnlockWrite()

	proj, err := h.projects.Get(project)
	if err != nil {
		return api.PlanView{}, domain.ErrNotFound
	}

	relPath := path.Join(plansDirRel, planID+".md")
	if existing, ok := h.store.GetPlan(project, planID); ok && existing.Path != "" {
		relPath = existing.Path
	}

	absPath, err := domain.SafeFilePath(proj.Path, relPath)
	if err != nil {
		return api.PlanView{}, err
	}

	info, err := os.Stat(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.PlanView{}, fmt.Errorf("manageplan: stat: %w", err)
	}

	disk, err := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return api.PlanView{}, fmt.Errorf("manageplan: read: %w", err)
	}

	fresh, ok := domain.ParsePlanFile(project, relPath, disk)
	if !ok {
		return api.PlanView{}, domain.ErrNotFound
	}

	if domain.SpecHash(disk) != wantHash {
		h.store.UpsertPlan(project, fresh)
		h.syncIndex(ctx, project)

		return api.PlanView{}, domain.ErrPlanConflict
	}

	updated, err := domain.RewritePlanHealthFrontmatter(disk, health)
	if err != nil {
		return api.PlanView{}, err
	}

	perm := info.Mode().Perm()
	if perm == 0 {
		perm = planFilePerm
	}

	if err := domain.AtomicWriteFile(absPath, updated, perm); err != nil {
		return api.PlanView{}, err
	}

	return h.commitPlanLocked(ctx, project, relPath, updated)
}

func (h *Handler) commitPlanLocked(ctx context.Context, project, relPath string, data []byte) (api.PlanView, error) {
	fresh, ok := domain.ParsePlanFile(project, relPath, data)
	if !ok {
		return api.PlanView{}, fmt.Errorf("manageplan: reparse failed for %s", relPath)
	}

	pl := h.store.UpsertPlan(project, fresh)
	h.syncIndex(ctx, project)

	return pl, nil
}

func (h *Handler) syncIndex(ctx context.Context, project string) {
	if h.index == nil {
		return
	}

	plans := h.store.ListPlans(project)
	dPlans := make([]duckindex.PlanRecord, 0, len(plans))

	for _, pl := range plans {
		dPlans = append(dPlans, domain.ToDuckPlan(pl))
	}

	_ = h.index.ReplaceProjectPlans(ctx, project, dPlans)
}

func decodeRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpapi.Decode(r, dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errors.New(bodyTooLargeMsg))

			return false
		}

		httpapi.WriteError(w, http.StatusBadRequest, err)

		return false
	}

	return true
}

func writePlanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrPlanExists), errors.Is(err, domain.ErrPlanConflict), errors.Is(err, domain.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrBadPlanID),
		errors.Is(err, domain.ErrBadPlanTitle),
		errors.Is(err, domain.ErrBadPlanHealth),
		errors.Is(err, domain.ErrBadPlanSummary),
		errors.Is(err, domain.ErrMissingPlanHash),
		errors.Is(err, domain.ErrMissingHealth),
		errors.Is(err, domain.ErrPathEscape):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
