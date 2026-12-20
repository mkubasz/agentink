package duckindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	graphScopeProject = "project"
	graphScopePlan    = "plan"
	graphScopeSpec    = "spec"
	graphScopeMission = "mission"
	graphScopeScout   = "scout"

	graphSourceMissions  = "missions"
	graphSourceQuestions = "questions"
	graphSourceSpecDocs  = "spec_docs"
	graphSourceScout     = "scout"
)

// GraphQuery filters Decision Knowledge Graph and Business Report queries.
type GraphQuery struct {
	Project      string
	ScopeKind    string // "project" | "plan" | "spec" | "mission" | "scout"
	PlanID       string
	Domain       string
	Impact       string
	Kind         string
	Component    string
	Cluster      string
	Tag          string
	MissionID    string
	RexBlock     string
	ScoutID      string
	SpecID       string
	SourceFilter string // "" / "all" | "missions" | "questions" | "spec_docs" | "scout"
	Since        string
	Limit        int
}

// CandidateFilter narrows Inbox question candidates loaded for batch tagging.
type CandidateFilter struct {
	Project      string
	ScopeKind    string
	PlanID       string
	SpecID       string
	MissionID    string
	RexBlock     string
	ScoutID      string
	SourceFilter string
	Limit        int
}

// EnrichmentCandidate is one question/decision row ready for batch semantic
// tagging by internal/knowledge/domain.
type EnrichmentCandidate struct {
	QuestionID        string
	Project           string
	SourceKind        string // "question" (default) | "spec_doc" | "mission_log" | "scout_doc"
	Kind              string
	Title             string
	Body              string
	Area              string
	PlanID            string
	SpecID            string
	MissionID         string
	ScoutID           string
	RoundID           string
	Tags              []string
	Status            string
	Critical          bool
	AnswerChoice      string
	AnswerLabel       string
	AnswerWords       string
	AnswerRecommended bool
	AskedAt           string
	AnsweredAt        string
}

// QueryMissionQuestions returns all non-withdrawn questions linked to a mission
// by explicit mission_id, historical Rex block handle, or (project, spec_id).
func (idx *Index) QueryMissionQuestions(ctx context.Context, project, missionID, rexBlock, specID string) ([]api.MissionResumeQuestion, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	const q = `
SELECT
	q.question_id, q.project, q.kind, q.title, q.status, q.critical,
	q.spec_id, q.mission_id, q.round_id, q.area, q.tags_json,
	q.answer_choice, q.answer_label, q.answer_words, q.answer_recommended,
	q.asked_at, q.answered_at, q.delivery_error, q.delivery_failed_at,
	COALESCE(e.domain, ''), COALESCE(e.impact, ''), COALESCE(e.decision_kind, ''),
	COALESCE(e.group_tags_json, '[]'), COALESCE(e.business_summary, ''),
	CASE
		WHEN ? <> '' AND q.mission_id = ? THEN 'mission_id'
		WHEN ? <> '' AND q.rex_block = ? THEN 'rex_block'
		ELSE 'spec_id'
	END AS match_reason
FROM questions q
LEFT JOIN decision_enrichments e ON e.question_id = q.question_id
WHERE q.status <> 'withdrawn'
  AND (
    (? <> '' AND q.mission_id = ?)
    OR (? <> '' AND q.rex_block = ?)
    OR (? <> '' AND q.spec_id = ? AND (? = '' OR q.project = ?))
  )
ORDER BY q.asked_at DESC, q.question_id DESC`

	rows, err := idx.db.QueryContext(ctx, q,
		missionID, missionID,
		rexBlock, rexBlock,
		missionID, missionID,
		rexBlock, rexBlock,
		specID, specID, project, project,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query mission questions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanMissionResumeQuestions(rows)
}

func scanMissionResumeQuestions(rows *sql.Rows) ([]api.MissionResumeQuestion, error) {
	out := make([]api.MissionResumeQuestion, 0)

	for rows.Next() {
		var (
			item          api.MissionResumeQuestion
			tagsJSON      string
			groupTagsJSON string
			askedStr      string
			answeredStr   string
			delivErrAtS   string
		)

		if err := rows.Scan(
			&item.QuestionID, &item.Project, &item.Kind, &item.Title, &item.Status, &item.Critical,
			&item.SpecID, &item.MissionID, &item.RoundID, &item.Area, &tagsJSON,
			&item.AnswerChoice, &item.AnswerLabel, &item.AnswerWords, &item.AnswerRecommended,
			&askedStr, &answeredStr, &item.DeliveryError, &delivErrAtS,
			&item.Domain, &item.Impact, &item.DecisionKind,
			&groupTagsJSON, &item.BusinessSummary,
			&item.MatchReason,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan mission question: %w", err)
		}

		_ = json.Unmarshal([]byte(tagsJSON), &item.Tags)
		_ = json.Unmarshal([]byte(groupTagsJSON), &item.GroupTags)

		if t, err := time.Parse(time.RFC3339Nano, askedStr); err == nil {
			item.AskedAt = t
		}

		if answeredStr != "" {
			if t, err := time.Parse(time.RFC3339Nano, answeredStr); err == nil {
				item.AnsweredAt = &t
			}
		}

		item.DeliveryFailedAt = parseTimePtr(delivErrAtS)

		out = append(out, item)
	}

	return out, rows.Err()
}

// QueryEnrichmentCandidates returns confirmed (and optionally pending) decisions
// for batch tagging, optionally scoped to one spec_id.
func (idx *Index) QueryEnrichmentCandidates(ctx context.Context, project, specID string, limit int) ([]EnrichmentCandidate, error) {
	return idx.QueryEnrichmentCandidatesFiltered(ctx, CandidateFilter{
		Project: project,
		SpecID:  specID,
		Limit:   limit,
	})
}

// QueryEnrichmentCandidatesFiltered returns Inbox question candidates scoped by
// project, plan, spec, mission, scout, and optional source filter.
func (idx *Index) QueryEnrichmentCandidatesFiltered(ctx context.Context, f CandidateFilter) ([]EnrichmentCandidate, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, ErrClosed
	}

	sourceFilter := normalizeSourceFilter(f.SourceFilter)
	if sourceFilter == graphSourceSpecDocs {
		return []EnrichmentCandidate{}, nil
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}

	scopeKind := normalizeScopeKind(f.ScopeKind, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	missionOnly := sourceFilter == graphSourceMissions || (scopeKind == graphScopeMission && f.MissionID == "")

	const q = `
SELECT
	q.question_id, q.project, q.kind, q.title, q.body, q.area,
	COALESCE(NULLIF(q.plan_id, ''), pi.derived_plan, '') AS eff_plan,
	q.spec_id, q.mission_id, q.round_id,
	q.tags_json, q.status, q.critical, q.answer_choice, q.answer_label, q.answer_words,
	q.answer_recommended, q.asked_at, q.answered_at
FROM questions q
LEFT JOIN (
	SELECT project, spec_id, MIN(plan_id) AS derived_plan
	FROM plan_items
	GROUP BY project, spec_id
) pi ON pi.project = q.project AND pi.spec_id = q.spec_id
WHERE q.status <> 'withdrawn'
  AND (? = '' OR q.project = ?)
  AND (? = '' OR COALESCE(NULLIF(q.plan_id, ''), pi.derived_plan, '') = ?)
  AND (? = '' OR q.spec_id = ?)
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND q.rex_block = ?))
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND q.rex_block = ?))
  AND (? = FALSE OR q.mission_id <> '')
ORDER BY CASE WHEN q.answered_at <> '' THEN q.answered_at ELSE q.asked_at END DESC, q.question_id DESC
LIMIT ?`

	rows, err := idx.db.QueryContext(ctx, q,
		f.Project, f.Project,
		f.PlanID, f.PlanID,
		f.SpecID, f.SpecID,
		f.MissionID, f.MissionID, f.RexBlock, f.RexBlock,
		f.ScoutID, f.ScoutID, f.RexBlock, f.RexBlock,
		missionOnly,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query enrichment candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]EnrichmentCandidate, 0)

	for rows.Next() {
		var (
			c        EnrichmentCandidate
			tagsJSON string
		)

		c.SourceKind = "question"

		if err := rows.Scan(
			&c.QuestionID, &c.Project, &c.Kind, &c.Title, &c.Body, &c.Area,
			&c.PlanID, &c.SpecID, &c.MissionID, &c.RoundID, &tagsJSON, &c.Status, &c.Critical,
			&c.AnswerChoice, &c.AnswerLabel, &c.AnswerWords, &c.AnswerRecommended,
			&c.AskedAt, &c.AnsweredAt,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan candidate: %w", err)
		}

		if f.ScoutID != "" && c.ScoutID == "" {
			c.ScoutID = f.ScoutID
		}

		if f.MissionID != "" && c.MissionID == "" {
			c.MissionID = f.MissionID
		}

		_ = json.Unmarshal([]byte(tagsJSON), &c.Tags)
		out = append(out, c)
	}

	return out, rows.Err()
}

// QueryKnowledgeGraph queries the Decision Knowledge Graph using DuckPGQ
// GRAPH_TABLE when available and seamlessly falls back to SQL CTEs offline.
func (idx *Index) QueryKnowledgeGraph(ctx context.Context, f GraphQuery) (api.KnowledgeGraphResponse, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.KnowledgeGraphResponse{}, ErrClosed
	}

	if err := idx.ensureGraphDecisionsFreshLocked(ctx); err != nil {
		return api.KnowledgeGraphResponse{}, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 250 {
		limit = 120
	}

	pgqReady := idx.duckpgqAvailable && idx.propertyGraphReady

	engine := engineSQLCTE
	if pgqReady {
		engine = engineDuckPGQ
	}

	decisions, err := idx.queryGraphDecisionsLocked(ctx, f, limit)
	if err != nil {
		return api.KnowledgeGraphResponse{}, err
	}

	edges, err := idx.queryGraphEdgesLocked(ctx, pgqReady, f.Project)
	if err != nil {
		return api.KnowledgeGraphResponse{}, err
	}

	scopeKind := normalizeScopeKind(f.ScopeKind, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	scopeID := resolveScopeID(scopeKind, f.Project, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	sourceFilter := normalizeSourceFilter(f.SourceFilter)

	return assembleKnowledgeGraph(graphAssemblyInput{
		Engine:           engine,
		DuckPGQAvailable: pgqReady,
		DuckPGQError:     idx.duckpgqErr,
		ScopeKind:        scopeKind,
		ScopeID:          scopeID,
		SourceFilter:     sourceFilter,
		PlanID:           f.PlanID,
		SpecID:           f.SpecID,
		MissionID:        f.MissionID,
		ScoutID:          f.ScoutID,
		Decisions:        decisions,
		Edges:            edges,
		ClusterMeta:      idx.loadClusterMetaLocked(ctx, f.Project),
	}), nil
}

func (idx *Index) loadClusterMetaLocked(ctx context.Context, project string) map[string]clusterMeta {
	out := make(map[string]clusterMeta)

	rows, err := idx.db.QueryContext(ctx,
		`SELECT cluster_id, label, summary, spec_id FROM cluster_nodes WHERE ? = '' OR project = '' OR project = ?`,
		project, project,
	)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var cid, label, summary, specID string
		if rows.Scan(&cid, &label, &summary, &specID) == nil {
			out[cid] = clusterMeta{Label: label, Summary: summary, SpecID: specID}
		}
	}

	_ = rows.Err()

	return out
}

func (idx *Index) queryGraphDecisionsLocked(ctx context.Context, f GraphQuery, limit int) ([]api.KnowledgeNode, error) {
	scopeKind := normalizeScopeKind(f.ScopeKind, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	sourceFilter := normalizeSourceFilter(f.SourceFilter)
	missionScope := scopeKind == graphScopeMission || f.MissionID != ""
	scoutScope := scopeKind == graphScopeScout || f.ScoutID != ""

	const q = `
SELECT
	q.question_id, q.project, q.title, q.status, q.plan_id, q.spec_id, q.mission_id, q.scout_id, q.source_kind,
	q.answer_choice, q.answer_label, q.answer_words, q.asked_at, q.answered_at,
	COALESCE(e.domain, ''), COALESCE(e.impact, ''), COALESCE(e.decision_kind, ''),
	COALESCE(e.cluster_id, ''), COALESCE(e.cluster_label, ''),
	COALESCE(e.group_tags_json, '[]'), COALESCE(e.business_summary, ''),
	(e.question_id IS NOT NULL) AS enriched
FROM graph_decisions q
LEFT JOIN decision_enrichments e ON e.question_id = q.question_id
WHERE q.status <> 'withdrawn'
  AND (? = '' OR q.project = ?)
  AND (? = '' OR COALESCE(e.domain, '') = ?)
  AND (? = '' OR COALESCE(e.impact, '') = ?)
  AND (? = '' OR COALESCE(e.decision_kind, '') = ?)
  AND (? = '' OR COALESCE(e.cluster_id, '') = ?)
  AND (? = '' OR q.plan_id = ? OR (q.spec_id <> '' AND EXISTS (
        SELECT 1 FROM plan_items pi
        WHERE pi.project = q.project AND pi.spec_id = q.spec_id AND pi.plan_id = ?
      )))
  AND (? = '' OR q.spec_id = ?)
  AND (? = FALSE OR q.source_kind IN ('question', 'mission_log'))
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND EXISTS (
        SELECT 1 FROM questions rq
        WHERE rq.question_id = q.question_id AND rq.rex_block = ?
      )))
  AND (? = FALSE OR ? <> '' OR q.source_kind = 'mission_log' OR (q.source_kind = 'question' AND q.mission_id <> ''))
  AND (? = FALSE OR q.source_kind IN ('question', 'scout_doc'))
  AND (? = '' OR q.scout_id = ? OR q.mission_id = ? OR (? <> '' AND EXISTS (
        SELECT 1 FROM questions rq
        WHERE rq.question_id = q.question_id AND rq.rex_block = ?
      )))
  AND (? = FALSE OR ? <> '' OR q.source_kind = 'scout_doc' OR q.scout_id <> '')
  AND (
        ? = ''
        OR (? = 'missions' AND (q.source_kind = 'mission_log' OR (q.source_kind = 'question' AND q.mission_id <> '')))
        OR (? = 'questions' AND q.source_kind = 'question')
        OR (? = 'spec_docs' AND q.source_kind = 'spec_doc')
        OR (? = 'scout' AND (q.source_kind = 'scout_doc' OR q.scout_id <> ''))
      )
  AND (? = '' OR COALESCE(NULLIF(q.answered_at, ''), q.asked_at) >= ?)
  AND (? = '' OR EXISTS (
        SELECT 1 FROM decision_components dc
        WHERE dc.question_id = q.question_id AND dc.component = ?
      ))
  AND (? = '' OR EXISTS (
        SELECT 1 FROM decision_group_tags dt
        WHERE dt.question_id = q.question_id AND dt.full_tag = ?
      ))
ORDER BY CASE WHEN q.answered_at <> '' THEN q.answered_at ELSE q.asked_at END DESC, q.question_id DESC
LIMIT ?`

	rows, err := idx.db.QueryContext(ctx, q,
		f.Project, f.Project,
		f.Domain, f.Domain,
		f.Impact, f.Impact,
		f.Kind, f.Kind,
		f.Cluster, f.Cluster,
		f.PlanID, f.PlanID, f.PlanID,
		f.SpecID, f.SpecID,
		missionScope,
		f.MissionID, f.MissionID, f.RexBlock, f.RexBlock,
		missionScope, f.MissionID,
		scoutScope,
		f.ScoutID, f.ScoutID, f.ScoutID, f.RexBlock, f.RexBlock,
		scoutScope, f.ScoutID,
		sourceFilter, sourceFilter, sourceFilter, sourceFilter, sourceFilter,
		f.Since, f.Since,
		f.Component, f.Component,
		f.Tag, f.Tag,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query graph decisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]api.KnowledgeNode, 0)

	for rows.Next() {
		var (
			n             api.KnowledgeNode
			groupTagsJSON string
		)

		n.Kind = "decision"

		if err := rows.Scan(
			&n.ID, &n.Project, &n.Label, &n.Status, &n.PlanID, &n.SpecID, &n.MissionID, &n.ScoutID, &n.SourceKind,
			&n.AnswerChoice, &n.AnswerLabel, &n.AnswerWords, &n.AskedAt, &n.AnsweredAt,
			&n.Domain, &n.Impact, &n.DecisionKind, &n.ClusterID, &n.ClusterLabel,
			&groupTagsJSON, &n.BusinessSummary,
			&n.Enriched,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan graph decision: %w", err)
		}

		_ = json.Unmarshal([]byte(groupTagsJSON), &n.GroupTags)
		out = append(out, n)
	}

	return out, rows.Err()
}

// QueryReportData returns confirmed decisions (with enrichments, clusters,
// components, and edge summaries) plus open/pending questions for the requested scope.
func (idx *Index) QueryReportData(ctx context.Context, f GraphQuery) ([]api.ReportDecisionItem, []api.MissionResumeQuestion, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil, nil, ErrClosed
	}

	if err := idx.ensureGraphDecisionsFreshLocked(ctx); err != nil {
		return nil, nil, err
	}

	decisions, err := idx.queryReportDecisionsLocked(ctx, f)
	if err != nil {
		return nil, nil, err
	}

	openQs, err := idx.queryReportOpenQuestionsLocked(ctx, f)
	if err != nil {
		return nil, nil, err
	}

	return decisions, openQs, nil
}

func (idx *Index) queryReportDecisionsLocked(ctx context.Context, f GraphQuery) ([]api.ReportDecisionItem, error) {
	scopeKind := normalizeScopeKind(f.ScopeKind, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	sourceFilter := normalizeSourceFilter(f.SourceFilter)
	missionScope := scopeKind == graphScopeMission || f.MissionID != ""
	scoutScope := scopeKind == graphScopeScout || f.ScoutID != ""

	const decQ = `
SELECT
	q.question_id, q.title,
	COALESCE(NULLIF(e.domain, ''), 'general') AS domain,
	COALESCE(NULLIF(e.impact, ''), 'tactical') AS impact,
	COALESCE(NULLIF(e.decision_kind, ''), 'tradeoff') AS decision_kind,
	COALESCE(e.cluster_id, ''), COALESCE(e.cluster_label, ''), q.source_kind,
	COALESCE(e.group_tags_json, '[]'),
	q.answer_choice, q.answer_label, q.answer_words,
	COALESCE(e.business_summary, ''),
	q.plan_id, q.spec_id, q.mission_id, q.scout_id, q.answered_at
FROM graph_decisions q
LEFT JOIN decision_enrichments e ON e.question_id = q.question_id
WHERE q.status IN ` + sqlConfirmedStatuses + `
  AND (? = '' OR q.project = ?)
  AND (? = '' OR q.plan_id = ? OR (q.spec_id <> '' AND EXISTS (
        SELECT 1 FROM plan_items pi
        WHERE pi.project = q.project AND pi.spec_id = q.spec_id AND pi.plan_id = ?
      )))
  AND (? = '' OR q.spec_id = ?)
  AND (? = FALSE OR q.source_kind IN ('question', 'mission_log'))
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND EXISTS (
        SELECT 1 FROM questions rq
        WHERE rq.question_id = q.question_id AND rq.rex_block = ?
      )))
  AND (? = FALSE OR ? <> '' OR q.source_kind = 'mission_log' OR (q.source_kind = 'question' AND q.mission_id <> ''))
  AND (? = FALSE OR q.source_kind IN ('question', 'scout_doc'))
  AND (? = '' OR q.scout_id = ? OR q.mission_id = ? OR (? <> '' AND EXISTS (
        SELECT 1 FROM questions rq
        WHERE rq.question_id = q.question_id AND rq.rex_block = ?
      )))
  AND (? = FALSE OR ? <> '' OR q.source_kind = 'scout_doc' OR q.scout_id <> '')
  AND (
        ? = ''
        OR (? = 'missions' AND (q.source_kind = 'mission_log' OR (q.source_kind = 'question' AND q.mission_id <> '')))
        OR (? = 'questions' AND q.source_kind = 'question')
        OR (? = 'spec_docs' AND q.source_kind = 'spec_doc')
        OR (? = 'scout' AND (q.source_kind = 'scout_doc' OR q.scout_id <> ''))
      )
  AND (? = '' OR COALESCE(NULLIF(q.answered_at, ''), q.asked_at) >= ?)
ORDER BY
	CASE COALESCE(e.impact, '') WHEN 'strategic' THEN 0 WHEN 'tactical' THEN 1 ELSE 2 END ASC,
	q.answered_at DESC, q.question_id DESC
LIMIT 100`

	rows, err := idx.db.QueryContext(ctx, decQ,
		f.Project, f.Project,
		f.PlanID, f.PlanID, f.PlanID,
		f.SpecID, f.SpecID,
		missionScope,
		f.MissionID, f.MissionID, f.RexBlock, f.RexBlock,
		missionScope, f.MissionID,
		scoutScope,
		f.ScoutID, f.ScoutID, f.ScoutID, f.RexBlock, f.RexBlock,
		scoutScope, f.ScoutID,
		sourceFilter, sourceFilter, sourceFilter, sourceFilter, sourceFilter,
		f.Since, f.Since,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query report decisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	decisions := make([]api.ReportDecisionItem, 0)

	for rows.Next() {
		var (
			item          api.ReportDecisionItem
			groupTagsJSON string
		)

		if err := rows.Scan(
			&item.QuestionID, &item.Title, &item.Domain, &item.Impact, &item.DecisionKind,
			&item.ClusterID, &item.ClusterLabel, &item.SourceKind,
			&groupTagsJSON, &item.Choice, &item.ChoiceLabel, &item.OwnerNote,
			&item.BusinessSummary, &item.PlanID, &item.SpecID, &item.MissionID, &item.ScoutID, &item.AnsweredAt,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan report decision: %w", err)
		}

		_ = json.Unmarshal([]byte(groupTagsJSON), &item.GroupTags)
		decisions = append(decisions, item)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	compMap := idx.loadComponentsMapLocked(ctx, f.Project)
	relMap := idx.loadRelationsMapLocked(ctx, f.Project)

	for i := range decisions {
		decisions[i].Components = compMap[decisions[i].QuestionID]
		decisions[i].Relations = relMap[decisions[i].QuestionID]
	}

	return decisions, nil
}

func (idx *Index) queryReportOpenQuestionsLocked(ctx context.Context, f GraphQuery) ([]api.MissionResumeQuestion, error) {
	sourceFilter := normalizeSourceFilter(f.SourceFilter)
	if sourceFilter == graphSourceSpecDocs {
		return []api.MissionResumeQuestion{}, nil
	}

	scopeKind := normalizeScopeKind(f.ScopeKind, f.PlanID, f.SpecID, f.MissionID, f.ScoutID)
	missionOnly := sourceFilter == graphSourceMissions || (scopeKind == graphScopeMission && f.MissionID == "")

	const openQ = `
SELECT
	q.question_id, q.project, q.kind, q.title, q.status, q.critical,
	q.spec_id, q.mission_id, q.round_id, q.area, q.tags_json,
	q.answer_choice, q.answer_label, q.answer_words, q.answer_recommended,
	q.asked_at, q.answered_at, q.delivery_error, q.delivery_failed_at,
	COALESCE(e.domain, ''), COALESCE(e.impact, ''), COALESCE(e.decision_kind, ''),
	COALESCE(e.group_tags_json, '[]'), COALESCE(e.business_summary, ''),
	'scope' AS match_reason
FROM questions q
LEFT JOIN (
	SELECT project, spec_id, MIN(plan_id) AS derived_plan
	FROM plan_items
	GROUP BY project, spec_id
) pi ON pi.project = q.project AND pi.spec_id = q.spec_id
LEFT JOIN decision_enrichments e ON e.question_id = q.question_id
WHERE q.status IN ` + sqlPendingStatuses + `
  AND (? = '' OR q.project = ?)
  AND (? = '' OR COALESCE(NULLIF(q.plan_id, ''), pi.derived_plan, '') = ?)
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND q.rex_block = ?))
  AND (? = '' OR q.mission_id = ? OR (? <> '' AND q.rex_block = ?))
  AND (? = '' OR q.spec_id = ?)
  AND (? = FALSE OR q.mission_id <> '')
ORDER BY q.critical DESC, q.asked_at DESC
LIMIT 50`

	openRows, err := idx.db.QueryContext(ctx, openQ,
		f.Project, f.Project,
		f.PlanID, f.PlanID,
		f.MissionID, f.MissionID, f.RexBlock, f.RexBlock,
		f.ScoutID, f.ScoutID, f.RexBlock, f.RexBlock,
		f.SpecID, f.SpecID,
		missionOnly,
	)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query report open questions: %w", err)
	}
	defer func() { _ = openRows.Close() }()

	return scanMissionResumeQuestions(openRows)
}

func normalizeScopeKind(raw, planID, specID, missionID, scoutID string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case graphScopeProject, graphScopePlan, graphScopeSpec, graphScopeMission, graphScopeScout:
		return strings.ToLower(strings.TrimSpace(raw))
	}

	switch {
	case strings.TrimSpace(scoutID) != "":
		return graphScopeScout
	case strings.TrimSpace(missionID) != "":
		return graphScopeMission
	case strings.TrimSpace(specID) != "":
		return graphScopeSpec
	case strings.TrimSpace(planID) != "":
		return graphScopePlan
	default:
		return graphScopeProject
	}
}

func resolveScopeID(scopeKind, project, planID, specID, missionID, scoutID string) string {
	switch scopeKind {
	case graphScopePlan:
		return planID
	case graphScopeSpec:
		return specID
	case graphScopeMission:
		return missionID
	case graphScopeScout:
		return scoutID
	default:
		return project
	}
}

func normalizeSourceFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case graphSourceMissions, graphScopeMission, "missions_only":
		return graphSourceMissions
	case graphSourceQuestions, "inbox", "questions_only":
		return graphSourceQuestions
	case graphSourceSpecDocs, graphScopeSpec, "specs":
		return graphSourceSpecDocs
	case graphSourceScout, "scouts", "scout_docs":
		return graphSourceScout
	default:
		return ""
	}
}

func (idx *Index) loadComponentsMapLocked(ctx context.Context, project string) map[string][]string {
	out := make(map[string][]string)

	rows, err := idx.db.QueryContext(ctx,
		`SELECT question_id, component FROM decision_components WHERE ? = '' OR project = ? ORDER BY component ASC`,
		project, project,
	)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var qid, comp string
		if rows.Scan(&qid, &comp) == nil {
			out[qid] = append(out[qid], comp)
		}
	}

	_ = rows.Err()

	return out
}

func (idx *Index) loadRelationsMapLocked(ctx context.Context, project string) map[string][]string {
	out := make(map[string][]string)

	rows, err := idx.db.QueryContext(ctx,
		`SELECT e.src_id, e.relation, e.dst_id, COALESCE(q.title, e.dst_id)
		 FROM decision_edges e
		 LEFT JOIN graph_decisions q ON q.question_id = e.dst_id
		 WHERE ? = '' OR e.project = ?`,
		project, project,
	)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var src, rel, dst, title string
		if rows.Scan(&src, &rel, &dst, &title) == nil {
			out[src] = append(out[src], fmt.Sprintf("%s → %s (%s)", rel, title, dst))
		}
	}

	_ = rows.Err()

	return out
}
