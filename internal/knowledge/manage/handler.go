// Package manage is the vertical HTTP slice of the isolated Knowledge Base
// context (internal/knowledge/): serves the DuckPGQ decision graph, batch
// semantic tagging, DuckPGQ community extension setup, and Business Reports.
package manage

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// ProjectInfo is the minimal project metadata needed by Knowledge Base slices
// without importing internal/projects/domain (ADR 0001).
type ProjectInfo struct {
	Slug string
	Name string
	Path string
}

// Options wires the Knowledge Base HTTP slice.
type Options struct {
	Store       *domain.Store
	ReportStore *domain.ReportStore
	Duck        *duckindex.Index
	Completer   domain.Completer
	GetProject  func(slug string) (ProjectInfo, bool)
	ListProject func() []ProjectInfo
	ListSpecs   func(project string) []api.SpecSummary
	GetMission  func(id string) (api.MissionView, bool)
}

// Handler serves /v1/knowledge/*.
type Handler struct {
	store       *domain.Store
	reportStore *domain.ReportStore
	duck        *duckindex.Index
	tagger      *domain.BatchTagger
	completer   domain.Completer
	getProject  func(string) (ProjectInfo, bool)
	listProject func() []ProjectInfo
	listSpecs   func(string) []api.SpecSummary
	getMission  func(string) (api.MissionView, bool)
}

// New constructs a Knowledge Base HTTP handler and syncs durable enrichments
// into DuckDB.
func New(opts Options) *Handler {
	return &Handler{
		store:       opts.Store,
		reportStore: opts.ReportStore,
		duck:        opts.Duck,
		tagger:      domain.NewBatchTagger(opts.Store, opts.Completer, nil),
		completer:   opts.Completer,
		getProject:  opts.GetProject,
		listProject: opts.ListProject,
		listSpecs:   opts.ListSpecs,
		getMission:  opts.GetMission,
	}
}

// SyncToDuckDB pushes all persisted decision-graph enrichments into hub.duckdb.
func (h *Handler) SyncToDuckDB(ctx context.Context) error {
	if h.store == nil || h.duck == nil {
		return nil
	}

	return h.duck.SyncEnrichments(ctx, h.store.All())
}

// HandleGetGraph serves GET /v1/knowledge/graph.
func (h *Handler) HandleGetGraph(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))

	projSlug := strings.TrimSpace(q.Get("project"))
	specID := strings.TrimSpace(q.Get("spec_id"))

	resp, err := h.duck.QueryKnowledgeGraph(r.Context(), duckindex.GraphQuery{
		Project:   projSlug,
		Domain:    strings.TrimSpace(q.Get("domain")),
		Impact:    strings.TrimSpace(q.Get("impact")),
		Kind:      strings.TrimSpace(q.Get("kind")),
		Component: strings.TrimSpace(q.Get("component")),
		Cluster:   strings.TrimSpace(q.Get("cluster")),
		Tag:       strings.TrimSpace(q.Get("tag")),
		MissionID: strings.TrimSpace(q.Get("mission_id")),
		SpecID:    specID,
		Since:     strings.TrimSpace(q.Get("since")),
		Limit:     limit,
	})
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	if specID != "" {
		if specSummary, ok := h.findSpec(projSlug, specID); ok {
			resp.Summary.SpecTitle = specSummary.Title
		}
	}

	resp.Taxonomy = domain.DefaultTaxonomy(h.discoverComponents(projSlug))
	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleEnrich serves POST /v1/knowledge/enrich.
func (h *Handler) HandleEnrich(w http.ResponseWriter, r *http.Request) {
	var req api.KnowledgeEnrichRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	projSlug := strings.TrimSpace(req.Project)
	specID := strings.TrimSpace(req.SpecID)
	projInfo := h.resolveProject(projSlug)
	if projSlug == "" && projInfo.Slug != "" {
		projSlug = projInfo.Slug
		req.Project = projSlug
	}

	candidates, err := h.duck.QueryEnrichmentCandidates(r.Context(), projSlug, specID, 200)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	var specCtx *domain.SpecContext
	if specID != "" {
		if specSummary, ok := h.findSpec(projSlug, specID); ok {
			sc := domain.ExtractSpecContext(projInfo.Path, specSummary)
			specCtx = &sc
			candidates = domain.MergeSpecCandidates(candidates, specCtx)
		}
	}

	knownComps := h.discoverComponents(projSlug)

	res, _, err := h.tagger.EnrichWithSpec(r.Context(), candidates, knownComps, req, specCtx)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if err := h.SyncToDuckDB(r.Context()); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	pgqOK, _ := h.duck.DuckPGQStatus()
	res.DuckPGQAvailable = pgqOK

	httpapi.WriteJSON(w, http.StatusOK, res)
}

// HandleInstallDuckPGQ serves POST /v1/knowledge/duckpgq/install.
func (h *Handler) HandleInstallDuckPGQ(w http.ResponseWriter, r *http.Request) {
	res, err := h.duck.InstallDuckPGQ(r.Context())
	if err != nil {
		httpapi.WriteJSON(w, http.StatusBadGateway, res)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}

// HandleGenerateReport serves POST /v1/knowledge/report.
func (h *Handler) HandleGenerateReport(w http.ResponseWriter, r *http.Request) {
	var req api.BusinessReportRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	projSlug := strings.TrimSpace(req.Project)

	var missionView *api.MissionView
	if strings.TrimSpace(req.MissionID) != "" && h.getMission != nil {
		if mv, ok := h.getMission(strings.TrimSpace(req.MissionID)); ok {
			missionView = &mv
			if projSlug == "" && mv.Project != "" {
				projSlug = mv.Project
			}
		}
	}

	projInfo := h.resolveProject(projSlug)
	if projSlug == "" && projInfo.Slug != "" {
		projSlug = projInfo.Slug
	}

	specID := strings.TrimSpace(req.SpecID)

	decisions, openQs, err := h.duck.QueryReportData(r.Context(), duckindex.GraphQuery{
		Project:   projSlug,
		MissionID: strings.TrimSpace(req.MissionID),
		SpecID:    specID,
		Since:     strings.TrimSpace(req.Since),
	})
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	var specs []api.SpecSummary
	if h.listSpecs != nil {
		specs = h.listSpecs(projSlug)
	}

	var specCtx *domain.SpecContext
	if specID != "" {
		if specSummary, ok := h.findSpec(projSlug, specID); ok {
			sc := domain.ExtractSpecContext(projInfo.Path, specSummary)
			specCtx = &sc
		}
	}

	var clusters []api.KnowledgeCluster
	if graphRes, gErr := h.duck.QueryKnowledgeGraph(r.Context(), duckindex.GraphQuery{
		Project:   projSlug,
		MissionID: strings.TrimSpace(req.MissionID),
		SpecID:    specID,
		Since:     strings.TrimSpace(req.Since),
	}); gErr == nil {
		clusters = graphRes.Clusters
	}

	pgqOK, _ := h.duck.DuckPGQStatus()

	engine := "duckdb-sql-cte"
	if pgqOK {
		engine = "duckpgq"
	}

	report, err := domain.BuildBusinessReport(r.Context(), req, domain.ReportInputs{
		ProjectSlug:   projSlug,
		ProjectName:   projInfo.Name,
		RepoPath:      projInfo.Path,
		Engine:        engine,
		SpecContext:   specCtx,
		Clusters:      clusters,
		Specs:         specs,
		Mission:       missionView,
		Decisions:     decisions,
		OpenQuestions: openQs,
	}, h.completer)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if h.reportStore != nil {
		_ = h.reportStore.Save(report)
	}

	httpapi.WriteJSON(w, http.StatusOK, report)
}

// HandleListReports serves GET /v1/knowledge/reports.
func (h *Handler) HandleListReports(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	reports := h.reportStore.List(strings.TrimSpace(q.Get("project")), strings.TrimSpace(q.Get("spec_id")))
	httpapi.WriteJSON(w, http.StatusOK, api.BusinessReportListResponse{Reports: reports})
}

func (h *Handler) findSpec(project, specID string) (api.SpecSummary, bool) {
	if h.listSpecs == nil || specID == "" {
		return api.SpecSummary{}, false
	}

	for _, s := range h.listSpecs(project) {
		if strings.EqualFold(s.ID, specID) {
			return s, true
		}
	}

	if project != "" {
		for _, s := range h.listSpecs("") {
			if strings.EqualFold(s.ID, specID) {
				return s, true
			}
		}
	}

	return api.SpecSummary{}, false
}

func (h *Handler) resolveProject(slug string) ProjectInfo {
	if slug != "" && h.getProject != nil {
		if p, ok := h.getProject(slug); ok {
			return p
		}
	}

	if slug == "" && h.listProject != nil {
		all := h.listProject()
		if len(all) == 1 {
			return all[0]
		}
	}

	return ProjectInfo{Slug: slug}
}

func (h *Handler) discoverComponents(slug string) []string {
	p := h.resolveProject(slug)
	if p.Path != "" {
		return domain.DiscoverRepoComponents(p.Path)
	}

	if h.listProject != nil {
		seen := make(map[string]struct{})
		out := make([]string, 0)

		for _, proj := range h.listProject() {
			for _, c := range domain.DiscoverRepoComponents(proj.Path) {
				if _, ok := seen[c]; !ok {
					seen[c] = struct{}{}
					out = append(out, c)
				}
			}
		}

		return out
	}

	return nil
}
