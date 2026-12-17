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
