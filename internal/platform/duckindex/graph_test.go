package duckindex_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestIndex_KnowledgeGraphAndMissionQuestions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx, err := duckindex.Open(ctx, filepath.Join(t.TempDir(), "hub.duckdb"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = idx.Close() }()

	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)

	askPayload1, _ := json.Marshal(map[string]any{
		"question": map[string]any{
			"kind":       "decision",
			"title":      "Use DuckPGQ for decision graph?",
			"mission_id": "01MIS1",
			"spec_id":    "INK-10",
			"area":       "data",
			"tags":       []string{"duckpgq"},
			"options": []map[string]any{
				{"key": "A", "label": "Yes, DuckPGQ with CTE fallback", "recommended": true},
				{"key": "B", "label": "No graph"},
			},
		},
	})
	askPayload2, _ := json.Marshal(map[string]any{
		"question": map[string]any{
			"kind":  "decision",
			"title": "Historical question matched by rex block",
			"agent": map[string]any{
				"orchestrator": "rex",
				"rex":          map[string]any{"block": "block:abc-123"},
			},
			"options": []map[string]any{
				{"key": "A", "label": "Option A", "recommended": true},
				{"key": "B", "label": "Option B"},
			},
		},
	})
	confirmPayload1, _ := json.Marshal(map[string]any{
		"words":        "A — add dedicated knowledge module",
		"confirmed_at": now.Add(time.Minute).Format(time.RFC3339Nano),
		"source":       map[string]any{"kind": "browser", "actor": "owner"},
		"fields": map[string]any{
			"choice": map[string]any{"kind": "choice", "value": "A"},
		},
	})

	for _, env := range []eventlog.Envelope{
		{ID: "E1", Type: "QuestionAsked", At: now, Project: "agentink", Subject: "question/Q1", Rev: 1, Data: askPayload1},
		{ID: "E2", Type: "AnswerConfirmed", At: now.Add(time.Minute), Project: "agentink", Subject: "question/Q1", Rev: 1, Data: confirmPayload1},
		{ID: "E3", Type: "QuestionAsked", At: now.Add(2 * time.Minute), Project: "agentink", Subject: "question/Q2", Rev: 1, Data: askPayload2},
	} {
		if err := idx.ApplyEvent(ctx, env); err != nil {
			t.Fatalf("ApplyEvent %s: %v", env.ID, err)
		}
	}

	// Sync enrichments twice so DROP PROPERTY GRAPH IF EXISTS + CREATE PROPERTY GRAPH
	// is exercised both on a fresh database and when decision_graph already exists.
	// Includes both an Inbox question (Q1) and a spec-markdown decision (spec:INK-1:D0)
	// with explicit cluster metadata.
	enrichments := []api.DecisionEnrichment{
		{
			QuestionID:      "Q1",
			Project:         "agentink",
			SpecID:          "INK-10",
			SourceKind:      "question",
			Domain:          "data",
			Impact:          "strategic",
			DecisionKind:    "tradeoff",
			ClusterID:       "ink-10-graph-engine",
			ClusterLabel:    "DuckPGQ Graph Engine",
			ClusterSummary:  "Selects DuckPGQ SQL/PGQ with offline CTE fallback.",
			Components:      []string{"duckindex", "knowledge"},
			GroupTags:       []string{"domain:data", "impact:strategic", "kind:tradeoff", "component:duckindex"},
			BusinessSummary: "Uses DuckPGQ with safe offline SQL CTE fallback.",
			Edges:           []api.DecisionEdgeInput{{TargetID: "Q2", Relation: "relates_to", Weight: 0.8, Reason: "same session"}},
			Mode:            "heuristic",
			EnrichedAt:      now.Add(3 * time.Minute),
		},
		{
			QuestionID:      "spec:INK-1:D0",
			Project:         "agentink",
			SpecID:          "INK-1",
			SourceKind:      "spec_doc",
			SourceTitle:     "D0: Fork or clean room?",
			AnswerChoice:    "A",
			AnswerLabel:     "Clean room monorepo",
			Status:          "confirmed",
			Domain:          "architecture",
			Impact:          "strategic",
			DecisionKind:    "invariant",
			ClusterID:       "ink-1-clean-room",
			ClusterLabel:    "Clean-Room Foundation",
			ClusterSummary:  "Core clean-room architecture decisions for INK-1.",
			Components:      []string{"knowledge"},
			GroupTags:       []string{"domain:architecture", "impact:strategic", "kind:invariant"},
			BusinessSummary: "Starts from a clean-room monorepo.",
			Mode:            "llm",
			EnrichedAt:      now.Add(4 * time.Minute),
		},
	}

	for attempt := 1; attempt <= 2; attempt++ {
		if err := idx.SyncEnrichments(ctx, enrichments); err != nil {
			t.Fatalf("SyncEnrichments attempt %d: %v", attempt, err)
		}
	}

	pgqOK, pgqErr := idx.DuckPGQStatus()
	t.Logf("DuckPGQStatus: available=%v err=%q", pgqOK, pgqErr)

	// Query mission questions matching mission_id AND historical rex_block.
	qs, err := idx.QueryMissionQuestions(ctx, "agentink", "01MIS1", "block:abc-123", "")
	if err != nil {
		t.Fatalf("QueryMissionQuestions: %v", err)
	}

	if len(qs) != 2 {
		t.Fatalf("got %d mission questions, want 2: %+v", len(qs), qs)
	}

	// Verify per-spec graph query for INK-1 returns its spec_doc decision + cluster cleanly.
	ink1Graph, err := idx.QueryKnowledgeGraph(ctx, duckindex.GraphQuery{Project: "agentink", SpecID: "INK-1"})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph(INK-1): %v", err)
	}

	if ink1Graph.Summary.TotalDecisions != 1 || ink1Graph.Summary.ClusterCount != 1 || len(ink1Graph.Clusters) != 1 {
		t.Fatalf("unexpected INK-1 per-spec graph: summary=%+v clusters=%+v", ink1Graph.Summary, ink1Graph.Clusters)
	}

	// Verify global graph query returns Inbox + spec_doc decisions, clusters, tags, components, and edges.
	graph, err := idx.QueryKnowledgeGraph(ctx, duckindex.GraphQuery{Project: "agentink"})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph: %v", err)
	}

	if pgqOK && graph.Summary.Engine != "duckpgq" {
		t.Fatalf("DuckPGQ is available but engine=%q, want duckpgq", graph.Summary.Engine)
	}

	if graph.Summary.TotalDecisions != 3 || graph.Summary.EnrichedDecisions != 2 || graph.Summary.PendingDecisions != 1 || graph.Summary.ClusterCount != 2 {
		t.Fatalf("unexpected graph summary: %+v", graph.Summary)
	}

	if len(graph.Edges) == 0 || len(graph.Components) != 2 {
		t.Fatalf("expected graph edges and 2 components, got edges=%d comps=%+v", len(graph.Edges), graph.Components)
	}

	// Verify ValidateReadOnlySQL accepts FROM GRAPH_TABLE read-only queries.
	if _, err := duckindex.ValidateReadOnlySQL(`FROM GRAPH_TABLE (decision_graph MATCH (d:Decision)-[:IN_CLUSTER]->(c:Cluster) COLUMNS (d.title, c.label))`); err != nil {
		t.Errorf("ValidateReadOnlySQL rejected FROM GRAPH_TABLE: %v", err)
	}
}

func TestIndex_KnowledgeGraphScopesAndIsolation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	idx, err := duckindex.Open(ctx, filepath.Join(t.TempDir(), "hub.duckdb"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	defer func() { _ = idx.Close() }()

	seedScopedGraphFixtures(t, idx)

	assertMissionScopeIsolation(t, idx)
	assertScoutScopeIsolation(t, idx)
	assertPlanAndProjectMissionsOnly(t, idx)
}

func seedScopedGraphFixtures(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := t.Context()

	const (
		planSlug = "core-plan"
		scoutID  = "SC1"
	)

	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	if err := idx.ReplaceProjectPlans(ctx, "agentink", []duckindex.PlanRecord{
		{
			Project: "agentink", PlanID: planSlug, Title: "Core Plan", Path: "docs/plans/core-plan.md",
			TotalCount: 1, DoneCount: 0,
			Items: []duckindex.PlanItemRecord{
				{Project: "agentink", PlanID: planSlug, Ord: 1, SpecID: "INK-10", Title: "Knowledge Graph", Status: "doing"},
			},
		},
	}); err != nil {
		t.Fatalf("ReplaceProjectPlans: %v", err)
	}

	q1, _ := json.Marshal(map[string]any{
		"question": map[string]any{
			"kind":       "decision",
			"title":      "Mission M1 decision",
			"mission_id": "M1",
			"spec_id":    "INK-10",
			"options":    []map[string]any{{"key": "A", "label": "Yes", "recommended": true}},
		},
	})
	q2, _ := json.Marshal(map[string]any{
		"question": map[string]any{
			"kind":    "decision",
			"title":   "Standalone spec question",
			"spec_id": "INK-10",
			"options": []map[string]any{{"key": "A", "label": "Yes", "recommended": true}},
		},
	})

	for _, env := range []eventlog.Envelope{
		{ID: "E1", Type: "QuestionAsked", At: now, Project: "agentink", Subject: "question/Q1", Rev: 1, Data: q1},
		{ID: "E2", Type: "QuestionAsked", At: now.Add(time.Second), Project: "agentink", Subject: "question/Q2", Rev: 1, Data: q2},
	} {
		if err := idx.ApplyEvent(ctx, env); err != nil {
			t.Fatalf("ApplyEvent %s: %v", env.ID, err)
		}
	}

	enrichments := []api.DecisionEnrichment{
		{
			QuestionID: "Q1", Project: "agentink", PlanID: planSlug, SpecID: "INK-10", MissionID: "M1",
			SourceKind: "question", Domain: "workflow", Impact: "strategic", DecisionKind: "scope",
			ClusterID: "m-m1-flow", ClusterLabel: "M1 Flow", Mode: "heuristic", EnrichedAt: now,
		},
		{
			QuestionID: "mission:M1:turn-1", Project: "agentink", PlanID: planSlug, SpecID: "INK-10", MissionID: "M1",
			SourceKind: "mission_log", SourceTitle: "T1: Implement mission graph", Status: "confirmed",
			Domain: "data", Impact: "tactical", DecisionKind: "tradeoff",
			ClusterID: "m-m1-data", ClusterLabel: "M1 Data", Mode: "heuristic", EnrichedAt: now,
		},
		{
			QuestionID: "spec:INK-10:D1", Project: "agentink", PlanID: planSlug, SpecID: "INK-10",
			SourceKind: "spec_doc", SourceTitle: "D1: Spec markdown decision", Status: "confirmed",
			Domain: "architecture", Impact: "strategic", DecisionKind: "invariant",
			ClusterID: "ink-10-arch", ClusterLabel: "INK-10 Arch", Mode: "heuristic", EnrichedAt: now,
		},
		{
			QuestionID: "scout:SC1:wp-1", Project: "agentink", ScoutID: scoutID, MissionID: scoutID,
			SourceKind: "scout_doc", SourceTitle: "WP: Benchmark DuckPGQ", Status: "confirmed",
			Domain: "data", Impact: "tactical", DecisionKind: "tradeoff",
			ClusterID: "s-sc1-bench", ClusterLabel: "SC1 Bench", Mode: "heuristic", EnrichedAt: now,
		},
	}

	if err := idx.SyncEnrichments(ctx, enrichments); err != nil {
		t.Fatalf("SyncEnrichments: %v", err)
	}
}

func assertMissionScopeIsolation(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	mGraph, err := idx.QueryKnowledgeGraph(t.Context(), duckindex.GraphQuery{
		Project: "agentink", ScopeKind: "mission", MissionID: "M1",
	})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph(mission M1): %v", err)
	}

	if mGraph.Summary.TotalDecisions != 2 || mGraph.Summary.ScopeKind != "mission" || mGraph.Summary.MissionID != "M1" {
		t.Fatalf("mission M1 graph = %+v, want 2 decisions", mGraph.Summary)
	}

	for _, n := range mGraph.Nodes {
		if n.Kind == "decision" && (n.SourceKind == "spec_doc" || n.SourceKind == "scout_doc") {
			t.Fatalf("mission graph leaked forbidden source_kind %q (%s)", n.SourceKind, n.ID)
		}
	}
}

func assertScoutScopeIsolation(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	const scoutID = "SC1"

	sGraph, err := idx.QueryKnowledgeGraph(t.Context(), duckindex.GraphQuery{
		Project: "agentink", ScopeKind: "scout", ScoutID: scoutID,
	})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph(scout SC1): %v", err)
	}

	if sGraph.Summary.TotalDecisions != 1 || sGraph.Summary.ScopeKind != "scout" || sGraph.Summary.ScoutID != scoutID {
		t.Fatalf("scout SC1 graph = %+v, want 1 decision", sGraph.Summary)
	}
}

func assertPlanAndProjectMissionsOnly(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := t.Context()

	pGraph, err := idx.QueryKnowledgeGraph(ctx, duckindex.GraphQuery{
		Project: "agentink", ScopeKind: "plan", PlanID: "core-plan",
	})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph(plan): %v", err)
	}

	if pGraph.Summary.TotalDecisions != 4 {
		t.Fatalf("plan all graph total = %d, want 4", pGraph.Summary.TotalDecisions)
	}

	projMissions, err := idx.QueryKnowledgeGraph(ctx, duckindex.GraphQuery{
		Project: "agentink", ScopeKind: "project", SourceFilter: "missions",
	})
	if err != nil {
		t.Fatalf("QueryKnowledgeGraph(project missions): %v", err)
	}

	if projMissions.Summary.TotalDecisions != 2 || projMissions.Summary.SourceFilter != "missions" {
		t.Fatalf("project missions-only graph = %+v, want 2 decisions", projMissions.Summary)
	}

	for _, n := range projMissions.Nodes {
		if n.Kind == "decision" && n.SourceKind == "spec_doc" {
			t.Fatalf("project missions-only graph leaked spec_doc %s", n.ID)
		}
	}
}
