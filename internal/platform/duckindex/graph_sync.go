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

// SyncEnrichments replaces the materialized enrichment, group tag, component,
// and semantic edge tables in hub.duckdb from the durable decision-graph store.
func (idx *Index) SyncEnrichments(ctx context.Context, items []api.DecisionEnrichment) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("duckindex: sync enrichments begin: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, stmt := range graphResetStatements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("duckindex: clear graph tables: %w", err)
		}
	}

	if err := insertEnrichmentsTx(ctx, tx, items); err != nil {
		return err
	}

	if err := refreshGraphDecisionsTx(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("duckindex: sync enrichments commit: %w", err)
	}

	idx.graphDecisionsDirty = false

	if idx.duckpgqAvailable {
		_ = idx.ensurePropertyGraphLocked(ctx)
	}

	return nil
}

// ensureGraphDecisionsFreshLocked refreshes the materialized graph_decisions
// table only when question or enrichment mutations have dirtied it.
func (idx *Index) ensureGraphDecisionsFreshLocked(ctx context.Context) error {
	if !idx.graphDecisionsDirty {
		return nil
	}

	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := refreshGraphDecisionsTx(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	idx.graphDecisionsDirty = false

	return nil
}

func refreshGraphDecisionsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM graph_decisions"); err != nil {
		return fmt.Errorf("duckindex: clear graph_decisions: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO graph_decisions
	(question_id, project, plan_id, spec_id, mission_id, scout_id, source_kind, title, status,
	 answer_choice, answer_label, answer_words, asked_at, answered_at)
SELECT
	q.question_id, q.project,
	COALESCE(NULLIF(q.plan_id, ''), NULLIF(e.plan_id, ''), pi.derived_plan, ''),
	q.spec_id,
	COALESCE(NULLIF(q.mission_id, ''), e.mission_id, ''),
	COALESCE(e.scout_id, ''),
	'question', q.title, q.status,
	q.answer_choice, q.answer_label, q.answer_words, q.asked_at, q.answered_at
FROM questions q
LEFT JOIN (
	SELECT project, spec_id, MIN(plan_id) AS derived_plan
	FROM plan_items
	GROUP BY project, spec_id
) pi ON pi.project = q.project AND pi.spec_id = q.spec_id
LEFT JOIN decision_enrichments e ON e.question_id = q.question_id
WHERE q.status <> 'withdrawn'`); err != nil {
		return fmt.Errorf("duckindex: populate graph_decisions from questions: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO graph_decisions
	(question_id, project, plan_id, spec_id, mission_id, scout_id, source_kind, title, status,
	 answer_choice, answer_label, answer_words, asked_at, answered_at)
SELECT
	e.question_id, e.project,
	COALESCE(NULLIF(e.plan_id, ''), pi.derived_plan, ''),
	e.spec_id, e.mission_id, e.scout_id,
	COALESCE(NULLIF(e.source_kind, ''), 'spec_doc'),
	COALESCE(NULLIF(e.source_title, ''), e.question_id),
	COALESCE(NULLIF(e.status, ''), 'confirmed'),
	e.answer_choice, e.answer_label, e.answer_words,
	e.enriched_at, e.enriched_at
FROM decision_enrichments e
LEFT JOIN (
	SELECT project, spec_id, MIN(plan_id) AS derived_plan
	FROM plan_items
	GROUP BY project, spec_id
) pi ON pi.project = e.project AND pi.spec_id = e.spec_id
WHERE e.source_kind IN ('spec_doc', 'mission_log', 'scout_doc')
  AND NOT EXISTS (
    SELECT 1 FROM graph_decisions gd WHERE gd.question_id = e.question_id
  )`); err != nil {
		return fmt.Errorf("duckindex: populate graph_decisions from extracted sources: %w", err)
	}

	return nil
}

func insertEnrichmentsTx(ctx context.Context, tx *sql.Tx, items []api.DecisionEnrichment) error {
	seenTags := make(map[string]struct{})
	seenComps := make(map[string]struct{})
	seenClusters := make(map[string]struct{})

	for _, it := range items {
		if strings.TrimSpace(it.QuestionID) == "" {
			continue
		}

		topicsJSON, _ := json.Marshal(nonNilSlice(it.TopicTags))
		groupTagsJSON, _ := json.Marshal(nonNilSlice(it.GroupTags))

		enrichedAt := it.EnrichedAt.UTC().Format(fixedRFC3339Nano)
		if it.EnrichedAt.IsZero() {
			enrichedAt = time.Now().UTC().Format(fixedRFC3339Nano)
		}

		sourceKind := strings.TrimSpace(it.SourceKind)
		if sourceKind == "" {
			sourceKind = "question"
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision_enrichments
			 (question_id, project, plan_id, spec_id, mission_id, scout_id, source_kind, source_title, answer_choice, answer_label, answer_words, status,
			  content_hash, domain, impact, decision_kind, cluster_id, cluster_label, cluster_summary,
			  topic_tags_json, group_tags_json, business_summary, mode, provider_id, model, enriched_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			it.QuestionID, it.Project, it.PlanID, it.SpecID, it.MissionID, it.ScoutID, sourceKind, it.SourceTitle,
			it.AnswerChoice, it.AnswerLabel, it.AnswerWords, it.Status,
			it.ContentHash, it.Domain, it.Impact, it.DecisionKind,
			it.ClusterID, it.ClusterLabel, it.ClusterSummary,
			string(topicsJSON), string(groupTagsJSON), it.BusinessSummary,
			it.Mode, it.ProviderID, it.Model, enrichedAt,
		); err != nil {
			return fmt.Errorf("duckindex: upsert enrichment %s: %w", it.QuestionID, err)
		}

		if err := insertClusterNodeTx(ctx, tx, it, seenClusters); err != nil {
			return err
		}

		if err := insertTagNodesTx(ctx, tx, it, seenTags); err != nil {
			return err
		}

		if err := insertComponentNodesTx(ctx, tx, it, seenComps); err != nil {
			return err
		}

		if err := insertEdgesTx(ctx, tx, it); err != nil {
			return err
		}
	}

	return nil
}

func insertClusterNodeTx(ctx context.Context, tx *sql.Tx, it api.DecisionEnrichment, seen map[string]struct{}) error {
	cid := strings.TrimSpace(strings.ToLower(it.ClusterID))
	if cid == "" {
		return nil
	}

	label := strings.TrimSpace(it.ClusterLabel)
	if label == "" {
		label = cid
	}

	if _, ok := seen[cid]; !ok {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO cluster_nodes (cluster_id, project, spec_id, label, summary) VALUES (?, ?, ?, ?, ?)`,
			cid, it.Project, it.SpecID, label, strings.TrimSpace(it.ClusterSummary),
		); err != nil {
			return fmt.Errorf("duckindex: upsert cluster node %s: %w", cid, err)
		}

		seen[cid] = struct{}{}
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO decision_clusters (question_id, project, spec_id, cluster_id) VALUES (?, ?, ?, ?)`,
		it.QuestionID, it.Project, it.SpecID, cid,
	); err != nil {
		return fmt.Errorf("duckindex: upsert decision cluster %s/%s: %w", it.QuestionID, cid, err)
	}

	return nil
}

func insertTagNodesTx(ctx context.Context, tx *sql.Tx, it api.DecisionEnrichment, seen map[string]struct{}) error {
	for _, fullTag := range it.GroupTags {
		fullTag = strings.TrimSpace(strings.ToLower(fullTag))
		if fullTag == "" {
			continue
		}

		axis, val := splitGroupTag(fullTag)
		if _, ok := seen[fullTag]; !ok {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR REPLACE INTO group_tag_nodes (full_tag, axis, tag_value) VALUES (?, ?, ?)`,
				fullTag, axis, val,
			); err != nil {
				return fmt.Errorf("duckindex: upsert tag node %s: %w", fullTag, err)
			}

			seen[fullTag] = struct{}{}
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision_group_tags (question_id, project, full_tag, axis, tag_value) VALUES (?, ?, ?, ?, ?)`,
			it.QuestionID, it.Project, fullTag, axis, val,
		); err != nil {
			return fmt.Errorf("duckindex: upsert decision tag %s/%s: %w", it.QuestionID, fullTag, err)
		}
	}

	return nil
}

func insertComponentNodesTx(ctx context.Context, tx *sql.Tx, it api.DecisionEnrichment, seen map[string]struct{}) error {
	for _, comp := range it.Components {
		comp = strings.TrimSpace(strings.ToLower(comp))
		if comp == "" {
			continue
		}

		if _, ok := seen[comp]; !ok {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR REPLACE INTO component_nodes (component) VALUES (?)`,
				comp,
			); err != nil {
				return fmt.Errorf("duckindex: upsert component node %s: %w", comp, err)
			}

			seen[comp] = struct{}{}
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision_components (question_id, project, component) VALUES (?, ?, ?)`,
			it.QuestionID, it.Project, comp,
		); err != nil {
			return fmt.Errorf("duckindex: upsert decision component %s/%s: %w", it.QuestionID, comp, err)
		}
	}

	return nil
}

func insertEdgesTx(ctx context.Context, tx *sql.Tx, it api.DecisionEnrichment) error {
	origin := it.Mode
	if origin == "" {
		origin = "heuristic"
	}

	for _, edge := range it.Edges {
		dst := strings.TrimSpace(edge.TargetID)

		rel := strings.TrimSpace(strings.ToLower(edge.Relation))
		if dst == "" || dst == it.QuestionID || rel == "" {
			continue
		}

		weight := edge.Weight
		if weight <= 0 {
			weight = 1.0
		}

		edgeID := it.QuestionID + ":" + rel + ":" + dst
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision_edges (edge_id, project, src_id, dst_id, relation, weight, reason, origin)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			edgeID, it.Project, it.QuestionID, dst, rel, weight, strings.TrimSpace(edge.Reason), origin,
		); err != nil {
			return fmt.Errorf("duckindex: upsert decision edge %s: %w", edgeID, err)
		}
	}

	return nil
}

func splitGroupTag(fullTag string) (string, string) {
	if i := strings.IndexByte(fullTag, ':'); i > 0 && i < len(fullTag)-1 {
		return fullTag[:i], fullTag[i+1:]
	}

	return "topic", fullTag
}
