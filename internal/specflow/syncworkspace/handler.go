// Package syncworkspace scans registered repositories' docs/specs and docs/plans
// into the specflow projection and DuckDB index, and serves read queries
// (GET /v1/specs, GET /v1/projects/{slug}/specs/{id}, GET /v1/plans) (ADR 0012).
package syncworkspace

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// Projects resolves registered repositories.
type Projects interface {
	Get(slug string) (api.Project, error)
	List() []api.Project
}

// QuestionsReader attaches live open-question counts and spec-scoped question lists.
type QuestionsReader interface {
	RowsBySpec(project, specID string) []api.InboxRow
	OpenCountsBySpec() map[string]int
}

// MissionsOverlay attaches active linked-mission overlays to spec cards and detail views (ADR 0077).
type MissionsOverlay interface {
	Overlays() map[string]api.SpecMissionOverlay
	OverlayFor(project, specID string) *api.SpecMissionOverlay
}

// IndexSink persists and queries scanned workspace records in DuckDB.
type IndexSink interface {
	ReplaceWorkspace(ctx context.Context, project string, specs []duckindex.SpecRecord, plans []duckindex.PlanRecord) error
	ReplaceProjectPlans(ctx context.Context, project string, plans []duckindex.PlanRecord) error
	UpsertSpec(ctx context.Context, s duckindex.SpecRecord) error
	QuerySpecs(ctx context.Context, q duckindex.SpecQuery) ([]duckindex.SpecRecord, error)
	QueryPlans(ctx context.Context, project string) ([]duckindex.PlanRecord, error)
}

// Scanner scans repo workspaces and serves spec/plan read endpoints.
type Scanner struct {
	projects Projects
	store    *domain.Store
	index    IndexSink
	qreader  QuestionsReader
	overlays MissionsOverlay
	logger   *slog.Logger
}

// New wires the workspace scanner.
func New(projects Projects, store *domain.Store, index IndexSink, qreader QuestionsReader) *Scanner {
	return &Scanner{
		projects: projects,
		store:    store,
		index:    index,
		qreader:  qreader,
		logger:   slog.New(slog.DiscardHandler),
	}
}

// WithLogger sets a logger for non-fatal scan or index warnings.
func (s *Scanner) WithLogger(logger *slog.Logger) *Scanner {
	if logger != nil {
		s.logger = logger
	}

	return s
}

// WithMissionsOverlay attaches the active linked-mission overlay reader (ADR 0077).
func (s *Scanner) WithMissionsOverlay(o MissionsOverlay) *Scanner {
	s.overlays = o

	return s
}

// ScanAll scans every registered project, continuing past unreadable repos.
func (s *Scanner) ScanAll(ctx context.Context) error {
	for _, proj := range s.projects.List() {
		if err := s.ScanProject(ctx, proj); err != nil {
			s.logger.Warn("syncworkspace: scan skipped", "project", proj.Slug, "err", err)
		}
	}

	return nil
}

// ScanProject scans one registered project's specs (including archive/) and
// base plans (docs/plans/*.md), updating the in-memory store and DuckDB index.
func (s *Scanner) ScanProject(ctx context.Context, proj api.Project) error {
	specsDir := proj.SpecsDir
	if specsDir == "" {
		specsDir = "docs/specs"
	}

	wfDef, wfErr := loadAndStoreWorkflow(s.store, proj)
	if wfErr != nil {
		s.logger.Warn("syncworkspace: invalid project workflow", "project", proj.Slug, "err", wfErr)
	}

	specs := scanSpecsDir(proj.Slug, proj.Path, specsDir, false, wfDef)
	archived := scanSpecsDir(proj.Slug, proj.Path, path.Join(specsDir, "archive"), true, wfDef)
	specs = append(specs, archived...)

	plans := scanPlansDir(proj.Slug, proj.Path, "docs/plans")

	linkedSpecs, linkedPlans := s.store.ReplaceProject(proj.Slug, specs, plans)

	if s.index != nil {
		dSpecs := make([]duckindex.SpecRecord, 0, len(linkedSpecs))
		for _, sp := range linkedSpecs {
			dSpecs = append(dSpecs, domain.ToDuckSpec(sp))
		}

		dPlans := make([]duckindex.PlanRecord, 0, len(linkedPlans))
		for _, pl := range linkedPlans {
			dPlans = append(dPlans, domain.ToDuckPlan(pl))
		}

		if err := s.index.ReplaceWorkspace(ctx, proj.Slug, dSpecs, dPlans); err != nil {
			s.logger.Warn("syncworkspace: duckindex replace failed", "project", proj.Slug, "err", err)
		}
	}

	return nil
}

// RefreshSpec re-reads one spec file from disk so external agent edits are
// reflected immediately (fresh spec_hash, step, status, checklist) without
// requiring a manual refresh.
func (s *Scanner) RefreshSpec(ctx context.Context, project, specID string) (api.SpecDetail, error) {
	proj, err := s.projects.Get(project)
	if err != nil {
		return api.SpecDetail{}, domain.ErrNotFound
	}

	sp, ok := s.store.GetSpec(project, specID)
	if !ok {
		// Re-scan project once in case a brand-new spec file was created on disk.
		_ = s.ScanProject(ctx, proj)

		sp, ok = s.store.GetSpec(project, specID)
		if !ok {
			return api.SpecDetail{}, domain.ErrNotFound
		}
	}

	sp, err = s.refreshFromDisk(ctx, proj, sp)
	if err != nil {
		return api.SpecDetail{}, err
	}

	return s.buildDetail(proj, sp), nil
}

func (s *Scanner) refreshFromDisk(ctx context.Context, proj api.Project, sp domain.ParsedSpec) (domain.ParsedSpec, error) {
	s.store.LockWrite()
	defer s.store.UnlockWrite()

	absPath, err := domain.SafeFilePath(proj.Path, sp.Summary.Path)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// File may have been archived or deleted on disk: rescan project once.
			_ = s.ScanProject(ctx, proj)

			rescanned, ok := s.store.GetSpec(proj.Slug, sp.Summary.ID)
			if !ok {
				return domain.ParsedSpec{}, domain.ErrNotFound
			}

			return rescanned, nil
		}

		return sp, nil
	}

	data, readErr := os.ReadFile(absPath) //nolint:gosec // verified by SafeFilePath
	if readErr != nil {
		return sp, nil
	}

	wfDef, _ := loadAndStoreWorkflow(s.store, proj)

	fresh, parsed := domain.ParseSpecFileWithWorkflow(proj.Slug, sp.Summary.Path, data, sp.Summary.Archived, wfDef)
	if !parsed {
		return sp, nil
	}

	sp = s.store.UpsertSpec(proj.Slug, fresh)
	s.syncSpecAndPlansToIndex(ctx, proj.Slug, sp)

	return sp, nil
}

func (s *Scanner) syncSpecAndPlansToIndex(ctx context.Context, project string, sp domain.ParsedSpec) {
	if s.index == nil {
		return
	}

	if err := s.index.UpsertSpec(ctx, domain.ToDuckSpec(sp)); err != nil {
		s.logger.Warn("syncworkspace: duckindex upsert failed", "project", project, "spec", sp.Summary.ID, "err", err)
	}

	plans := s.store.ListPlans(project)
	dPlans := make([]duckindex.PlanRecord, 0, len(plans))

	for _, pl := range plans {
		dPlans = append(dPlans, domain.ToDuckPlan(pl))
	}

	if err := s.index.ReplaceProjectPlans(ctx, project, dPlans); err != nil {
		s.logger.Warn("syncworkspace: duckindex plans sync failed", "project", project, "err", err)
	}
}

func (s *Scanner) buildDetail(proj api.Project, sp domain.ParsedSpec) api.SpecDetail {
	detail := api.SpecDetail{
		SpecSummary:  sp.Summary,
		Tasks:        append([]api.SpecTask(nil), sp.Tasks...),
		AgentContext: sp.AgentContext,
	}
	detail.AgentContext.ProjectType = proj.Type
	detail.AgentContext.ProjectTags = append([]string(nil), proj.Tags...)

	if s.qreader != nil {
		rows := s.qreader.RowsBySpec(proj.Slug, sp.Summary.ID)
		detail.Questions = rows

		open := 0

		for _, r := range rows {
			if isPendingQuestion(r.Status) {
				open++
			}
		}

		detail.OpenQuestions = open
	}

	if s.overlays != nil {
		detail.MissionOverlay = s.overlays.OverlayFor(proj.Slug, sp.Summary.ID)
	}

	return detail
}

// HandleListSpecs serves GET /v1/specs.
func (s *Scanner) HandleListSpecs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.SpecFilter{
		Project:         q.Get("project"),
		PlanID:          q.Get("plan_id"),
		Column:          q.Get("column"),
		Step:            q.Get("step"),
		Status:          q.Get("status"),
		Area:            q.Get("area"),
		Tag:             q.Get("tag"),
		IncludeArchived: q.Get("include_archived") == "true" || q.Get("include_archived") == "1",
	}

	rows := s.querySpecs(r.Context(), filter)

	if s.qreader != nil {
		counts := s.qreader.OpenCountsBySpec()
		for i := range rows {
			rows[i].OpenQuestions = counts[rows[i].Project+"/"+rows[i].ID]
		}
	}

	if s.overlays != nil {
		overlays := s.overlays.Overlays()
		for i := range rows {
			if ov, ok := overlays[rows[i].Project+"/"+rows[i].ID]; ok {
				copyOv := ov
				rows[i].MissionOverlay = &copyOv
			}
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, rows)
}

func (s *Scanner) querySpecs(ctx context.Context, f domain.SpecFilter) []api.SpecSummary {
	if s.index != nil && hasSpecFilter(f) {
		recs, err := s.index.QuerySpecs(ctx, duckindex.SpecQuery{
			Project:         f.Project,
			PlanID:          f.PlanID,
			Column:          f.Column,
			Step:            f.Step,
			Status:          f.Status,
			Area:            f.Area,
			Tag:             f.Tag,
			IncludeArchived: f.IncludeArchived,
		})
		if err == nil {
			out := make([]api.SpecSummary, 0, len(recs))
			for _, r := range recs {
				sum := domain.FromDuckSpec(r)
				sum.PlanID = s.store.PlanIDForSpec(sum.Project, sum.ID)
				out = append(out, sum)
			}

			return out
		}

		s.logger.Warn("syncworkspace: duckindex query failed, falling back to memory", "err", err)
	}

	return s.store.ListSpecs(f)
}

func hasSpecFilter(f domain.SpecFilter) bool {
	return f.Project != "" || f.PlanID != "" || f.Column != "" || f.Step != "" || f.Status != "" || f.Area != "" || f.Tag != "" || f.IncludeArchived
}

// HandleGetSpec serves GET /v1/projects/{slug}/specs/{id}.
func (s *Scanner) HandleGetSpec(w http.ResponseWriter, r *http.Request) {
	detail, err := s.RefreshSpec(r.Context(), r.PathValue("slug"), r.PathValue("id"))

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, detail)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}

// HandleListPlans serves GET /v1/plans, querying DuckDB first with fallback to memory.
func (s *Scanner) HandleListPlans(w http.ResponseWriter, r *http.Request) {
	project := r.URL.Query().Get("project")

	if s.index != nil {
		recs, err := s.index.QueryPlans(r.Context(), project)
		if err == nil {
			out := make([]api.PlanView, 0, len(recs))
			for _, rec := range recs {
				out = append(out, domain.FromDuckPlan(rec))
			}

			httpapi.WriteJSON(w, http.StatusOK, out)

			return
		}

		s.logger.Warn("syncworkspace: duckindex plans query failed, falling back to memory", "err", err)
	}

	httpapi.WriteJSON(w, http.StatusOK, s.store.ListPlans(project))
}

// HandleListWorkflows serves GET /v1/workflows (optional ?project=<slug>).
func (s *Scanner) HandleListWorkflows(w http.ResponseWriter, r *http.Request) {
	projectFilter := r.URL.Query().Get("project")
	projects := s.projects.List()
	out := make([]api.ProjectWorkflow, 0, len(projects))

	for _, proj := range projects {
		if projectFilter != "" && proj.Slug != projectFilter {
			continue
		}

		_, _ = loadAndStoreWorkflow(s.store, proj)
		out = append(out, s.store.Workflow(proj.Slug))
	}

	httpapi.WriteJSON(w, http.StatusOK, api.WorkflowsResponse{Workflows: out})
}

// HandleRefresh serves POST /v1/workspace/refresh.
func (s *Scanner) HandleRefresh(w http.ResponseWriter, r *http.Request) {
	_ = s.ScanAll(r.Context())

	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func loadAndStoreWorkflow(store *domain.Store, proj api.Project) (api.WorkflowDefinition, error) {
	wf, source, content, contentYAML, hasCustomContent, err := workflowkit.LoadProjectWorkflowBundle(proj.Path)
	if err != nil {
		fallback := wf
		if fallback.ID == "" {
			fallback = domain.DefaultSpecFlowWorkflow()
		}

		store.SetWorkflow(proj.Slug, api.ProjectWorkflow{
			Project:          proj.Slug,
			Definition:       fallback,
			Source:           source,
			ContentYAML:      contentYAML,
			Content:          content,
			HasCustomContent: hasCustomContent,
			Error:            err.Error(),
		})

		return fallback, err
	}

	store.SetWorkflow(proj.Slug, api.ProjectWorkflow{
		Project:          proj.Slug,
		Definition:       wf,
		Source:           source,
		ContentYAML:      contentYAML,
		Content:          content,
		HasCustomContent: hasCustomContent,
	})

	return wf, nil
}

func scanSpecsDir(project, repoRoot, relDir string, archived bool, wf api.WorkflowDefinition) []domain.ParsedSpec {
	absDir := filepath.Join(repoRoot, filepath.FromSlash(relDir))

	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil
	}

	var out []domain.ParsedSpec

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}

		relPath := path.Join(relDir, e.Name())

		safePath, err := domain.SafeFilePath(repoRoot, relPath)
		if err != nil {
			continue
		}

		data, err := os.ReadFile(safePath) //nolint:gosec // verified by SafeFilePath
		if err != nil {
			continue
		}

		if sp, ok := domain.ParseSpecFileWithWorkflow(project, relPath, data, archived, wf); ok {
			out = append(out, sp)
		}
	}

	return out
}

func scanPlansDir(project, repoRoot, relDir string) []api.PlanView {
	absDir := filepath.Join(repoRoot, filepath.FromSlash(relDir))

	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil
	}

	var out []api.PlanView

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}

		relPath := path.Join(relDir, e.Name())

		safePath, err := domain.SafeFilePath(repoRoot, relPath)
		if err != nil {
			continue
		}

		data, err := os.ReadFile(safePath) //nolint:gosec // verified by SafeFilePath
		if err != nil {
			continue
		}

		if pl, ok := domain.ParsePlanFile(project, relPath, data); ok {
			out = append(out, pl)
		}
	}

	return out
}

func isPendingQuestion(status string) bool {
	switch status {
	case "asked", "rendered", "published", "received", "confirming":
		return true
	default:
		return false
	}
}
