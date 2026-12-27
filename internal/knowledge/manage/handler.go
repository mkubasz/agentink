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
	knowledgeenrich "github.com/mkubasz/agentink/internal/knowledge/domain/enrich"
	knowledgereport "github.com/mkubasz/agentink/internal/knowledge/domain/report"
	knowledgescope "github.com/mkubasz/agentink/internal/knowledge/domain/scope"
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
	Store              *domain.Store
	ReportStore        *knowledgereport.Store
	Duck               *duckindex.Index
	Completer          domain.Completer
	GetProject         func(slug string) (ProjectInfo, bool)
	ListProject        func() []ProjectInfo
	ListPlans          func(project string) []api.PlanView
	ListSpecs          func(project string) []api.SpecSummary
	GetMission         func(id string) (api.MissionView, bool)
	ListMissions       func(project string) []api.MissionView
	GetMissionActivity func(missionID string) []api.MissionActivity
	GetScout           func(id string) (api.ScoutExpedition, string, bool)
	ListScouts         func(project string) []api.ScoutExpedition
}

// Handler serves /v1/knowledge/*.
type Handler struct {
	store              *domain.Store
	reportStore        *knowledgereport.Store
	duck               *duckindex.Index
	tagger             *knowledgeenrich.BatchTagger
	completer          domain.Completer
	getProject         func(string) (ProjectInfo, bool)
	listProject        func() []ProjectInfo
	listPlans          func(string) []api.PlanView
	listSpecs          func(string) []api.SpecSummary
	getMission         func(string) (api.MissionView, bool)
	listMissions       func(string) []api.MissionView
	getMissionActivity func(string) []api.MissionActivity
	getScout           func(string) (api.ScoutExpedition, string, bool)
	listScouts         func(string) []api.ScoutExpedition
}

// New constructs a Knowledge Base HTTP handler and syncs durable enrichments
// into DuckDB.
func New(opts Options) *Handler {
	return &Handler{
		store:              opts.Store,
		reportStore:        opts.ReportStore,
		duck:               opts.Duck,
		tagger:             knowledgeenrich.NewBatchTagger(opts.Store, opts.Completer, nil),
		completer:          opts.Completer,
		getProject:         opts.GetProject,
		listProject:        opts.ListProject,
		listPlans:          opts.ListPlans,
		listSpecs:          opts.ListSpecs,
		getMission:         opts.GetMission,
		listMissions:       opts.ListMissions,
		getMissionActivity: opts.GetMissionActivity,
		getScout:           opts.GetScout,
		listScouts:         opts.ListScouts,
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
	planID := strings.TrimSpace(q.Get("plan_id"))
	specID := strings.TrimSpace(q.Get("spec_id"))
	missionID := strings.TrimSpace(q.Get("mission_id"))
	scoutID := strings.TrimSpace(q.Get("scout_id"))
	scopeKind := knowledgescope.NormalizeScopeKind(q.Get("scope_kind"), planID, specID, missionID, scoutID)
	sourceFilter := knowledgescope.NormalizeSourceFilter(q.Get("source_filter"))

	rexBlock, projSlug, _ := h.resolveActorContext(projSlug, missionID, scoutID)

	resp, err := h.duck.QueryKnowledgeGraph(r.Context(), duckindex.GraphQuery{
		Project:      projSlug,
		ScopeKind:    scopeKind,
		PlanID:       planID,
		Domain:       strings.TrimSpace(q.Get("domain")),
		Impact:       strings.TrimSpace(q.Get("impact")),
		Kind:         strings.TrimSpace(q.Get("kind")),
		Component:    strings.TrimSpace(q.Get("component")),
		Cluster:      strings.TrimSpace(q.Get("cluster")),
		Tag:          strings.TrimSpace(q.Get("tag")),
		MissionID:    missionID,
		RexBlock:     rexBlock,
		ScoutID:      scoutID,
		SpecID:       specID,
		SourceFilter: sourceFilter,
		Since:        strings.TrimSpace(q.Get("since")),
		Limit:        limit,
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

	resp.Summary.ScopeLabel = h.describeScopeLabel(scopeKind, projSlug, planID, specID, missionID, scoutID)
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

	res, status, err := h.enrichWithStatus(r.Context(), req)
	if err != nil {
		httpapi.WriteError(w, status, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, res)
}

// Enrich runs scoped batch enrichment and syncs updated nodes/edges into DuckDB.
func (h *Handler) Enrich(ctx context.Context, req api.KnowledgeEnrichRequest) (api.KnowledgeEnrichResponse, error) {
	res, _, err := h.enrichWithStatus(ctx, req)

	return res, err
}

func (h *Handler) enrichWithStatus(ctx context.Context, req api.KnowledgeEnrichRequest) (api.KnowledgeEnrichResponse, int, error) {
	projSlug := strings.TrimSpace(req.Project)
	planID := strings.TrimSpace(req.PlanID)
	specID := strings.TrimSpace(req.SpecID)
	missionID := strings.TrimSpace(req.MissionID)
	scoutID := strings.TrimSpace(req.ScoutID)
	scopeKind := knowledgescope.NormalizeScopeKind(req.ScopeKind, planID, specID, missionID, scoutID)
	sourceFilter := knowledgescope.NormalizeSourceFilter(req.SourceFilter)

	req.ScopeKind = scopeKind
	req.SourceFilter = sourceFilter

	// Enforce scope isolation: mission and scout scopes never pull spec_id filters or spec docs.
	switch scopeKind {
	case knowledgescope.ScopeMission:
		specID, planID, scoutID = "", "", ""
		req.SpecID, req.PlanID, req.ScoutID = "", "", ""
	case knowledgescope.ScopeScout:
		specID, planID, missionID = "", "", ""
		req.SpecID, req.PlanID, req.MissionID = "", "", ""
	}

	rexBlock, projSlug, _ := h.resolveActorContext(projSlug, missionID, scoutID)

	projInfo := h.resolveProject(projSlug)
	if projSlug == "" && projInfo.Slug != "" {
		projSlug = projInfo.Slug
		req.Project = projSlug
	}

	candidates, err := h.duck.QueryEnrichmentCandidatesFiltered(ctx, duckindex.CandidateFilter{
		Project:      projSlug,
		ScopeKind:    scopeKind,
		PlanID:       planID,
		SpecID:       specID,
		MissionID:    missionID,
		RexBlock:     rexBlock,
		ScoutID:      scoutID,
		SourceFilter: sourceFilter,
		Limit:        200,
	})
	if err != nil {
		return api.KnowledgeEnrichResponse{}, http.StatusInternalServerError, err
	}

	scopeCtx := h.buildScopeContext(scopeKind, projInfo, planID, specID, missionID, scoutID, sourceFilter)
	if scopeCtx != nil && len(scopeCtx.ExtraCands) > 0 {
		candidates = knowledgescope.MergeScopeCandidates(candidates, scopeCtx.ExtraCands)
	}

	knownComps := h.discoverComponents(projSlug)

	res, _, err := h.tagger.EnrichWithScope(ctx, candidates, knownComps, req, scopeCtx)
	if err != nil {
		return api.KnowledgeEnrichResponse{}, http.StatusBadRequest, err
	}

	if err := h.SyncToDuckDB(ctx); err != nil {
		return api.KnowledgeEnrichResponse{}, http.StatusInternalServerError, err
	}

	pgqOK, _ := h.duck.DuckPGQStatus()
	res.DuckPGQAvailable = pgqOK

	return res, http.StatusOK, nil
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
	planID := strings.TrimSpace(req.PlanID)
	specID := strings.TrimSpace(req.SpecID)
	missionID := strings.TrimSpace(req.MissionID)
	scoutID := strings.TrimSpace(req.ScoutID)
	scopeKind := knowledgescope.NormalizeScopeKind(req.ScopeKind, planID, specID, missionID, scoutID)
	sourceFilter := knowledgescope.NormalizeSourceFilter(req.SourceFilter)

	req.ScopeKind = scopeKind
	req.SourceFilter = sourceFilter

	rexBlock, projSlug, missionView := h.resolveActorContext(projSlug, missionID, scoutID)

	projInfo := h.resolveProject(projSlug)
	if projSlug == "" && projInfo.Slug != "" {
		projSlug = projInfo.Slug
	}

	graphFilter := duckindex.GraphQuery{
		Project:      projSlug,
		ScopeKind:    scopeKind,
		PlanID:       planID,
		MissionID:    missionID,
		RexBlock:     rexBlock,
		ScoutID:      scoutID,
		SpecID:       specID,
		SourceFilter: sourceFilter,
		Since:        strings.TrimSpace(req.Since),
	}

	decisions, openQs, err := h.duck.QueryReportData(r.Context(), graphFilter)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	var specs []api.SpecSummary
	if h.listSpecs != nil {
		specs = h.listSpecs(projSlug)
	}

	scopeCtx := h.buildScopeContext(scopeKind, projInfo, planID, specID, missionID, scoutID, sourceFilter)

	var specCtx *knowledgescope.SpecContext
	if scopeCtx != nil && scopeCtx.SpecCtx != nil {
		specCtx = scopeCtx.SpecCtx
	}

	var clusters []api.KnowledgeCluster
	if graphRes, gErr := h.duck.QueryKnowledgeGraph(r.Context(), graphFilter); gErr == nil {
		clusters = graphRes.Clusters
	}

	pgqOK, _ := h.duck.DuckPGQStatus()

	engine := "duckdb-sql-cte"
	if pgqOK {
		engine = "duckpgq"
	}

	report, err := knowledgereport.BuildBusinessReport(r.Context(), req, knowledgereport.Inputs{
		ProjectSlug:   projSlug,
		ProjectName:   projInfo.Name,
		RepoPath:      projInfo.Path,
		Engine:        engine,
		ScopeContext:  scopeCtx,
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

func (h *Handler) resolveActorContext(projSlug, missionID, scoutID string) (rexBlock, resolvedProject string, missionView *api.MissionView) {
	resolvedProject = projSlug

	if mv, ok := h.lookupMission(missionID); ok {
		missionView = &mv
		rexBlock = missionRexBlock(mv)

		if resolvedProject == "" && mv.Project != "" {
			resolvedProject = mv.Project
		}
	}

	if exp, _, ok := h.lookupScout(scoutID); ok {
		if rexBlock == "" {
			rexBlock = scoutRexBlock(exp)
		}

		if resolvedProject == "" && exp.Project != "" {
			resolvedProject = exp.Project
		}
	}

	return rexBlock, resolvedProject, missionView
}

func (h *Handler) buildScopeContext(
	scopeKind string,
	projInfo ProjectInfo,
	planID, specID, missionID, scoutID, sourceFilter string,
) *knowledgescope.Context {
	sf := knowledgescope.NormalizeSourceFilter(sourceFilter)

	switch scopeKind {
	case knowledgescope.ScopeMission:
		return h.buildMissionScopeContext(projInfo, missionID)
	case knowledgescope.ScopeScout:
		return h.buildScoutScopeContext(projInfo, scoutID)
	case knowledgescope.ScopeSpec:
		return h.buildSpecScopeContext(projInfo, specID, sf)
	case knowledgescope.ScopePlan:
		return h.buildPlanScopeContext(projInfo, planID, sf)
	default:
		if sf == knowledgescope.SourceMissions {
			sc := knowledgescope.ExtractProjectContext(projInfo.Slug, projInfo.Name, h.projectMissions(projInfo.Slug), h.getMissionActivity, sf)

			return &sc
		}

		return nil
	}
}

func (h *Handler) buildMissionScopeContext(projInfo ProjectInfo, missionID string) *knowledgescope.Context {
	if missionID != "" {
		mv, ok := h.lookupMission(missionID)
		if !ok {
			return nil
		}

		var acts []api.MissionActivity
		if h.getMissionActivity != nil {
			acts = h.getMissionActivity(missionID)
		}

		sc := knowledgescope.ExtractMissionContext(mv, acts, "")

		return &sc
	}

	// "All missions" across the project: strictly missions only, never spec_doc.
	sc := knowledgescope.ExtractProjectContext(projInfo.Slug, projInfo.Name, h.projectMissions(projInfo.Slug), h.getMissionActivity, knowledgescope.SourceMissions)
	sc.Kind = knowledgescope.ScopeMission

	return &sc
}

func (h *Handler) buildScoutScopeContext(projInfo ProjectInfo, scoutID string) *knowledgescope.Context {
	if scoutID != "" {
		exp, repMD, ok := h.lookupScout(scoutID)
		if !ok {
			return nil
		}

		sc := knowledgescope.ExtractScoutContext(exp, repMD)

		return &sc
	}

	scouts := h.projectScouts(projInfo.Slug)
	if len(scouts) == 0 {
		return nil
	}

	extra := make([]duckindex.EnrichmentCandidate, 0)

	for _, exp := range scouts {
		_, repMD, _ := h.lookupScout(exp.ID)
		sub := knowledgescope.ExtractScoutContext(exp, repMD)
		extra = append(extra, sub.ExtraCands...)

		if len(extra) >= 24 {
			extra = extra[:24]

			break
		}
	}

	return &knowledgescope.Context{
		Kind:       knowledgescope.ScopeScout,
		Project:    projInfo.Slug,
		Title:      "All Scout expeditions",
		Summary:    "Combined findings from Scout expeditions",
		Details:    "Scope: All Scout expeditions (strictly excludes spec markdown files)",
		ExtraCands: extra,
	}
}

func (h *Handler) buildSpecScopeContext(projInfo ProjectInfo, specID, sourceFilter string) *knowledgescope.Context {
	if specID == "" {
		return nil
	}

	specSummary, ok := h.findSpec(projInfo.Slug, specID)
	if !ok {
		return nil
	}

	sc := knowledgescope.ExtractSpecContext(projInfo.Path, specSummary)
	if sourceFilter == knowledgescope.SourceMissions || sourceFilter == knowledgescope.SourceQuestions {
		sc.SpecDecisions = nil
	}

	return knowledgescope.NewSpecScopeContext(&sc)
}

func (h *Handler) buildPlanScopeContext(projInfo ProjectInfo, planID, sourceFilter string) *knowledgescope.Context {
	if planID == "" {
		return nil
	}

	pl, ok := h.findPlan(projInfo.Slug, planID)
	if !ok {
		return nil
	}

	var specs []api.SpecSummary
	if h.listSpecs != nil {
		specs = h.listSpecs(projInfo.Slug)
	}

	sc := knowledgescope.ExtractPlanContext(pl, projInfo.Path, specs, h.projectMissions(projInfo.Slug), h.getMissionActivity, sourceFilter)

	return &sc
}

func (h *Handler) describeScopeLabel(scopeKind, project, planID, specID, missionID, scoutID string) string {
	switch scopeKind {
	case knowledgescope.ScopePlan:
		return h.describePlanLabel(project, planID)
	case knowledgescope.ScopeSpec:
		return h.describeSpecLabel(project, specID)
	case knowledgescope.ScopeMission:
		return h.describeMissionLabel(missionID)
	case knowledgescope.ScopeScout:
		return h.describeScoutLabel(scoutID)
	default:
		p := h.resolveProject(project)
		if p.Name != "" {
			return p.Name
		}

		if project != "" {
			return project
		}

		return "Workspace"
	}
}

func (h *Handler) describePlanLabel(project, planID string) string {
	if planID == "" {
		return "All plans"
	}

	if pl, ok := h.findPlan(project, planID); ok && pl.Title != "" {
		return pl.ID + " — " + pl.Title
	}

	return planID
}

func (h *Handler) describeSpecLabel(project, specID string) string {
	if specID == "" {
		return "All specs"
	}

	if sp, ok := h.findSpec(project, specID); ok && sp.Title != "" {
		return sp.ID + " — " + sp.Title
	}

	return specID
}

func (h *Handler) describeMissionLabel(missionID string) string {
	if missionID == "" {
		return "All missions"
	}

	if mv, ok := h.lookupMission(missionID); ok && strings.TrimSpace(mv.Prompt) != "" {
		return missionID + " — " + mv.Prompt
	}

	return missionID
}

func (h *Handler) describeScoutLabel(scoutID string) string {
	if scoutID == "" {
		return "All scout expeditions"
	}

	if exp, _, ok := h.lookupScout(scoutID); ok && exp.Topic != "" {
		return exp.Topic
	}

	return scoutID
}

func (h *Handler) findPlan(project, planID string) (api.PlanView, bool) {
	if h.listPlans == nil || planID == "" {
		return api.PlanView{}, false
	}

	for _, p := range h.listPlans(project) {
		if strings.EqualFold(p.ID, planID) {
			return p, true
		}
	}

	return api.PlanView{}, false
}

func (h *Handler) lookupMission(id string) (api.MissionView, bool) {
	if h.getMission == nil || id == "" {
		return api.MissionView{}, false
	}

	return h.getMission(id)
}

func (h *Handler) projectMissions(project string) []api.MissionView {
	if h.listMissions == nil {
		return nil
	}

	return h.listMissions(project)
}

func (h *Handler) lookupScout(id string) (api.ScoutExpedition, string, bool) {
	if h.getScout == nil || id == "" {
		return api.ScoutExpedition{}, "", false
	}

	return h.getScout(id)
}

func (h *Handler) projectScouts(project string) []api.ScoutExpedition {
	if h.listScouts == nil {
		return nil
	}

	return h.listScouts(project)
}

func missionRexBlock(mv api.MissionView) string {
	if mv.Handle == nil {
		return ""
	}

	if blk := strings.TrimSpace(mv.Handle["block"]); blk != "" {
		return blk
	}

	return strings.TrimSpace(mv.Handle["rex_block"])
}

func scoutRexBlock(exp api.ScoutExpedition) string {
	if exp.RuntimeHandle == nil {
		return ""
	}

	if blk := strings.TrimSpace(exp.RuntimeHandle["block"]); blk != "" {
		return blk
	}

	return strings.TrimSpace(exp.RuntimeHandle["rex_block"])
}
