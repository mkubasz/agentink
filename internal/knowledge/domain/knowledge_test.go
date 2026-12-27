package domain_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgeenrich "github.com/mkubasz/agentink/internal/knowledge/domain/enrich"
	knowledgereport "github.com/mkubasz/agentink/internal/knowledge/domain/report"
	knowledgescope "github.com/mkubasz/agentink/internal/knowledge/domain/scope"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

const (
	testProject   = "agentink"
	testSpecID    = "INK-1"
	compDuckindex = "duckindex"
	// compKnowledge is both a component slug and a module name in the fixtures.
	compKnowledge = "knowledge"
	modeLLM       = "llm"
	modeHeuristic = "heuristic"
)

type fakeCompleter struct {
	reply      string
	err        error
	calls      int
	lastSystem string
	lastUser   string
}

func (f *fakeCompleter) Complete(_ context.Context, _, _, sys, user string) (string, string, string, error) {
	f.calls++
	f.lastSystem = sys

	f.lastUser = user
	if f.err != nil {
		return "", "fake", "cheap-v1", f.err
	}

	return f.reply, "fake-cheap", "haiku-test", nil
}

func TestNormalizeEnrichment_EnforcesFourAxisTaxonomy(t *testing.T) {
	t.Parallel()

	raw := api.DecisionEnrichment{
		QuestionID:   "Q1",
		Project:      testProject,
		Domain:       "DuckDB",
		Impact:       "critical",
		DecisionKind: "flow",
		Components:   []string{"component:duckindex", "web", compDuckindex},
		TopicTags:    []string{"topic:DuckPGQ", "Graf Wiedzy", "third-dropped"},
		Edges: []api.DecisionEdgeInput{
			{TargetID: "Q1", Relation: "relates_to"}, // self-loop dropped
			{TargetID: "Q2", Relation: "supersedes", Reason: "replaces old schema"},
			{TargetID: "Q2", Relation: "supersedes", Reason: "duplicate dropped"},
		},
	}

	got := domain.NormalizeEnrichment(raw, []string{compDuckindex, "web", compKnowledge})

	if got.Domain != "data" {
		t.Errorf("Domain = %q, want data", got.Domain)
	}

	if got.Impact != "strategic" {
		t.Errorf("Impact = %q, want strategic", got.Impact)
	}

	if got.DecisionKind != "ux-flow" {
		t.Errorf("DecisionKind = %q, want ux-flow", got.DecisionKind)
	}

	if len(got.TopicTags) != 2 {
		t.Fatalf("TopicTags = %v, want max 2", got.TopicTags)
	}

	if len(got.Edges) != 1 || got.Edges[0].TargetID != "Q2" || got.Edges[0].Relation != "supersedes" {
		t.Fatalf("Edges = %+v, want single Q2 supersedes edge", got.Edges)
	}

	if len(got.GroupTags) < 5 {
		t.Fatalf("GroupTags = %v, expected canonical 4-axis + topic tags", got.GroupTags)
	}
}

func TestStoreAndBatchTagger_LLMAndHeuristicFallback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	storePath := filepath.Join(dir, "decision-graph.jsonl")

	store, err := domain.OpenStore(storePath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	fixedNow := func() time.Time { return time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC) }
	cands := batchTaggerCandidates()
	tagger := knowledgeenrich.NewBatchTagger(store, &fakeCompleter{reply: batchTaggerLLMReply}, fixedNow)

	assertLLMEnrichment(t, tagger, cands)
	assertSecondRunSkipsUnchanged(t, tagger, cands)
	assertStorePersisted(t, storePath)
	assertHeuristicEnrichment(t, tagger, cands)
}

func batchTaggerCandidates() []duckindex.EnrichmentCandidate {
	return []duckindex.EnrichmentCandidate{
		{
			QuestionID:   "01Q1",
			Project:      testProject,
			Title:        "Taksonomia tagów grupowych dla DuckPGQ",
			Area:         "data",
			Status:       "confirmed",
			AnswerChoice: "A",
			AnswerLabel:  "4 stałe osie + krawędzie grafowe",
			AnswerWords:  "A",
		},
		{
			QuestionID:   "01Q2",
			Project:      testProject,
			Title:        "Osobny moduł knowledge base dla grafu wiedzy",
			Area:         "architecture",
			Status:       "confirmed",
			Critical:     true,
			AnswerChoice: "A",
			AnswerLabel:  "W agentinkd przez Steward AIProvider",
			AnswerWords:  "zrob modul osobny knowledge base",
		},
	}
}

const batchTaggerLLMReply = "```json\n" + `[
			{
				"question_id": "01Q1",
				"domain": "data",
				"impact": "strategic",
				"decision_kind": "invariant",
				"components": ["duckindex", "knowledge"],
				"topic_tags": ["duckpgq", "taxonomy"],
				"business_summary": "Ustalono 4-osiową taksonomię tagów grupowych dla grafu DuckPGQ.",
				"edges": []
			},
			{
				"question_id": "01Q2",
				"domain": "architecture",
				"impact": "strategic",
				"decision_kind": "tradeoff",
				"components": ["knowledge", "steward"],
				"topic_tags": ["knowledge-base"],
				"business_summary": "Wydzielono osobny bounded context internal/knowledge.",
				"edges": [{"target_id": "01Q1", "relation": "depends_on", "weight": 0.9, "reason": "uses 4-axis taxonomy"}]
			}
		]` + "\n```"

func assertLLMEnrichment(t *testing.T, tagger *knowledgeenrich.BatchTagger, cands []duckindex.EnrichmentCandidate) {
	t.Helper()

	res, items, err := tagger.Enrich(context.Background(), cands, []string{compDuckindex, compKnowledge, "steward"}, api.KnowledgeEnrichRequest{
		Project: testProject,
		Mode:    modeLLM,
	})
	if err != nil {
		t.Fatalf("Enrich LLM: %v", err)
	}

	if res.Mode != modeLLM || res.Processed != 2 || res.EdgesAdded != 1 || res.Model != "haiku-test" {
		t.Fatalf("unexpected enrich result: %+v", res)
	}

	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
}

// assertSecondRunSkipsUnchanged checks that a run without Force skips unchanged items.
func assertSecondRunSkipsUnchanged(t *testing.T, tagger *knowledgeenrich.BatchTagger, cands []duckindex.EnrichmentCandidate) {
	t.Helper()

	res2, _, err := tagger.Enrich(context.Background(), cands, []string{compDuckindex, compKnowledge}, api.KnowledgeEnrichRequest{
		Project: testProject,
		Mode:    "auto",
	})
	if err != nil {
		t.Fatalf("Enrich skip: %v", err)
	}

	if res2.Processed != 0 || res2.Skipped != 2 {
		t.Fatalf("expected 0 processed / 2 skipped, got %+v", res2)
	}
}

// assertStorePersisted re-opens the store from disk and verifies 0600 mode and persistence.
func assertStorePersisted(t *testing.T, storePath string) {
	t.Helper()

	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatalf("stat store: %v", err)
	}

	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("store perm = %o, want 0600", perm)
	}

	reloaded, err := domain.OpenStore(storePath)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}

	if len(reloaded.All()) != 2 {
		t.Fatalf("reloaded count = %d, want 2", len(reloaded.All()))
	}
}

func assertHeuristicEnrichment(t *testing.T, tagger *knowledgeenrich.BatchTagger, cands []duckindex.EnrichmentCandidate) {
	t.Helper()

	resH, _, err := tagger.Enrich(context.Background(), cands, []string{compDuckindex, compKnowledge}, api.KnowledgeEnrichRequest{
		Project: testProject,
		Mode:    modeHeuristic,
		Force:   true,
	})
	if err != nil {
		t.Fatalf("Enrich heuristic: %v", err)
	}

	if resH.Mode != modeHeuristic || resH.Processed != 2 {
		t.Fatalf("unexpected heuristic result: %+v", resH)
	}
}

func TestBuildBusinessReport_GeneratesMermaidAndSavesToDocs(t *testing.T) {
	t.Parallel()

	repoDir := t.TempDir()
	for _, d := range []string{"internal/inbox", "internal/knowledge", "internal/platform/duckindex", "cmd/agentink-cli"} {
		if err := os.MkdirAll(filepath.Join(repoDir, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	report, err := knowledgereport.BuildBusinessReport(context.Background(), api.BusinessReportRequest{
		Project:    testProject,
		Language:   "pl",
		SaveToDocs: true,
	}, knowledgereport.Inputs{
		ProjectSlug: testProject,
		ProjectName: "AgentInk",
		RepoPath:    repoDir,
		Engine:      "duckdb-sql-cte",
		Decisions: []api.ReportDecisionItem{
			{
				QuestionID:      "01Q1",
				Title:           "Wydzielenie modułu Knowledge Base",
				Domain:          "architecture",
				Impact:          "strategic",
				DecisionKind:    "tradeoff",
				Components:      []string{compKnowledge, compDuckindex},
				GroupTags:       []string{"domain:architecture", "impact:strategic"},
				Choice:          "A",
				ChoiceLabel:     "Osobny moduł internal/knowledge + DuckPGQ",
				BusinessSummary: "Umożliwia niezależny rozwój grafu wiedzy i raportów biznesowych.",
			},
		},
		OpenQuestions: []api.MissionResumeQuestion{
			{QuestionID: "01QOPEN", Title: "Czy eksportować PDF raportu?", Status: "asked"},
		},
		Now: func() time.Time { return time.Date(2026, 12, 16, 21, 30, 0, 0, time.UTC) },
	}, nil)
	if err != nil {
		t.Fatalf("BuildBusinessReport: %v", err)
	}

	for name, content := range map[string]string{
		"MermaidBefore": report.MermaidBefore,
		"MermaidAfter":  report.MermaidAfter,
		"MermaidDelta":  report.MermaidDelta,
		"MermaidGraph":  report.MermaidGraph,
	} {
		if !strings.HasPrefix(content, "flowchart LR") {
			t.Errorf("%s does not start with flowchart LR: %q", name, content)
		}
	}

	if !strings.Contains(report.Markdown, "## 3. Architektura — Co było vs Co jest (Mermaid)") {
		t.Errorf("Markdown missing architecture comparison heading")
	}

	if !strings.Contains(report.Markdown, "Wydzielenie modułu Knowledge Base") {
		t.Errorf("Markdown missing business decision title")
	}

	if report.SavedPath == "" {
		t.Fatalf("expected SavedPath to be set when SaveToDocs=true")
	}

	if _, err := os.Stat(filepath.Join(repoDir, report.SavedPath)); err != nil {
		t.Fatalf("saved report missing at %s: %v", report.SavedPath, err)
	}
}

const foundationSpecMarkdown = `---
id: INK-1
title: AgentInk foundation
step: architect
status: doing
---
<!-- spec-card -->

# INK-1 — AgentInk foundation

## Summary
Build AgentInk clean-room hub with DuckDB analytics and Python OCR worker.

## Plan
- [x] 1.1 Event log and DuckDB projection (ADR 0005)
- [ ] 4.1 Python OCR worker HTTP API (ADR 0007)

## Decisions
- D0 — Fork or clean room? → A, clean room monorepo with Python OCR — owner, 2026-11-01
- D5 — How does hub call worker? → B, local Unix socket HTTP API — owner, 2026-11-01
- D9 — Index engine? → A, DuckDB over JSONL for analytics — owner, 2026-11-01
`

const foundationSpecRel = "docs/specs/INK-1-foundation.md"

const foundationClusterReply = `{
  "clusters": [
    {"id": "clean-room-foundation", "label": "Clean-Room & Monorepo", "summary": "Establishes clean-room monorepo and worker boundary."},
    {"id": "analytics-index", "label": "Analytics & Storage", "summary": "Chooses DuckDB over JSONL for analytics."}
  ],
  "decisions": [
    {
      "question_id": "spec:INK-1:D0",
      "cluster_id": "clean-room-foundation",
      "domain": "architecture",
      "impact": "strategic",
      "decision_kind": "invariant",
      "components": ["worker"],
      "topic_tags": ["clean-room"],
      "business_summary": "Clean-room monorepo with Python OCR.",
      "edges": []
    },
    {
      "question_id": "spec:INK-1:D5",
      "cluster_id": "clean-room-foundation",
      "domain": "architecture",
      "impact": "strategic",
      "decision_kind": "tradeoff",
      "components": ["worker"],
      "topic_tags": ["ipc"],
      "business_summary": "Worker served via local Unix socket.",
      "edges": [{"target_id": "spec:INK-1:D0", "relation": "depends_on", "weight": 0.9, "reason": "uses python worker from monorepo"}]
    },
    {
      "question_id": "spec:INK-1:D9",
      "cluster_id": "analytics-index",
      "domain": "data",
      "impact": "strategic",
      "decision_kind": "tradeoff",
      "components": ["duckindex"],
      "topic_tags": ["duckdb"],
      "business_summary": "Uses DuckDB for analytics.",
      "edges": [{"target_id": "spec:INK-1:D0", "relation": "relates_to", "weight": 0.8, "reason": "analytics over eventlog"}]
    }
  ]
}`

const foundationReportReply = `{"executive_summary":"INK-1 definiuje fundamenty AgentInk w czystym monorepo z DuckDB i lokalnym workerem OCR.","key_highlights":["Clean-room monorepo bez długu licencyjnego","DuckDB do analityki nad JSONL","Lokalny Unix socket do workera OCR"]}`

// A spec path that leaves the repository through a symlink must not be read:
// its text would reach the report and the prompt sent to the AI provider.
func TestExtractSpecContext_IgnoresSpecOutsideTheRepository(t *testing.T) {
	t.Parallel()

	const body = "## Summary\nprivate text\n\n## Plan\n- [ ] 1. private task\n"

	repoDir, outside := t.TempDir(), filepath.Join(t.TempDir(), "private.md")
	if err := os.WriteFile(outside, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(repoDir, "inside.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(repoDir, "linked.md")); err != nil {
		t.Fatal(err)
	}

	if sc := knowledgescope.ExtractSpecContext(repoDir, api.SpecSummary{Path: "inside.md"}); sc.Summary != "private text" {
		t.Fatalf("a spec inside the repository was not read: %+v", sc)
	}

	escape, err := filepath.Rel(repoDir, outside)
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"linked.md", filepath.ToSlash(escape)} {
		if sc := knowledgescope.ExtractSpecContext(repoDir, api.SpecSummary{Path: path}); sc.Summary != "" || sc.PlanExcerpt != "" {
			t.Errorf("path %q read a file outside the repository: %+v", path, sc)
		}
	}
}

func TestExtractSpecContextAndPerSpecClustering(t *testing.T) {
	t.Parallel()

	repoDir := t.TempDir()
	sc := extractFoundationSpecContext(t, repoDir)

	assertPerSpecClustering(t, &sc)

	report := buildFoundationLLMReport(t, repoDir, &sc)

	assertReportStorePersists(t, report)
}

func extractFoundationSpecContext(t *testing.T, repoDir string) knowledgescope.SpecContext {
	t.Helper()

	specDir := filepath.Join(repoDir, "docs", "specs")
	if err := os.MkdirAll(specDir, 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(repoDir, foundationSpecRel), []byte(foundationSpecMarkdown), 0o600); err != nil {
		t.Fatal(err)
	}

	sc := knowledgescope.ExtractSpecContext(repoDir, api.SpecSummary{
		ID:         testSpecID,
		Project:    testProject,
		Title:      "AgentInk foundation",
		Path:       foundationSpecRel,
		Column:     "Architect",
		Status:     "doing",
		TasksDone:  1,
		TasksTotal: 2,
	})

	if len(sc.SpecDecisions) != 3 {
		t.Fatalf("SpecDecisions = %d, want 3: %+v", len(sc.SpecDecisions), sc.SpecDecisions)
	}

	if len(sc.ADRs) < 2 {
		t.Fatalf("expected referenced ADRs, got %v", sc.ADRs)
	}

	return sc
}

func assertPerSpecClustering(t *testing.T, sc *knowledgescope.SpecContext) {
	t.Helper()

	store, err := domain.OpenStore(filepath.Join(t.TempDir(), "decision-graph.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	fc := &fakeCompleter{reply: foundationClusterReply}
	tagger := knowledgeenrich.NewBatchTagger(store, fc, nil)
	cands := knowledgescope.MergeSpecCandidates(nil, sc)

	res, items, err := tagger.EnrichWithSpec(context.Background(), cands, []string{"worker", compDuckindex}, api.KnowledgeEnrichRequest{
		Project: testProject,
		SpecID:  testSpecID,
		Mode:    modeLLM,
	}, sc)
	if err != nil {
		t.Fatalf("EnrichWithSpec: %v", err)
	}

	if res.ClustersCreated != 2 || res.Processed != 3 || res.EdgesAdded != 2 || res.SpecID != testSpecID {
		t.Fatalf("unexpected enrich result: %+v", res)
	}

	if !strings.Contains(fc.lastUser, "Spec: INK-1") || !strings.Contains(fc.lastUser, "ADR-0005") {
		t.Errorf("LLM prompt missing spec context:\n%s", fc.lastUser)
	}

	if items[0].ClusterID != "ink-1-clean-room-foundation" || items[0].ClusterLabel != "Clean-Room & Monorepo" {
		t.Errorf("unexpected cluster normalization: %+v", items[0])
	}
}

// buildFoundationLLMReport verifies cheapest LLM report authoring.
func buildFoundationLLMReport(t *testing.T, repoDir string, sc *knowledgescope.SpecContext) api.BusinessReport {
	t.Helper()

	repFC := &fakeCompleter{reply: foundationReportReply}

	report, err := knowledgereport.BuildBusinessReport(context.Background(), api.BusinessReportRequest{
		Project:  testProject,
		SpecID:   testSpecID,
		Language: "pl",
		UseLLM:   true,
	}, knowledgereport.Inputs{
		ProjectSlug: testProject,
		ProjectName: "AgentInk",
		RepoPath:    repoDir,
		Engine:      "duckpgq",
		SpecContext: sc,
		Now:         func() time.Time { return time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC) },
	}, repFC)
	if err != nil {
		t.Fatalf("BuildBusinessReport with LLM: %v", err)
	}

	if report.AuthorMode != modeLLM || report.AuthorProvider != "fake-cheap" || report.AuthorModel != "haiku-test" {
		t.Fatalf("unexpected report author metadata: mode=%q prov=%q model=%q", report.AuthorMode, report.AuthorProvider, report.AuthorModel)
	}

	if len(report.KeyHighlights) != 3 || len(report.DecisionGroups) == 0 {
		t.Fatalf("expected 3 highlights and spec decisions in report, got hl=%d groups=%d", len(report.KeyHighlights), len(report.DecisionGroups))
	}

	return report
}

// assertReportStorePersists verifies ReportStore persistence.
func assertReportStorePersists(t *testing.T, report api.BusinessReport) {
	t.Helper()

	rstore, err := knowledgereport.OpenReportStore(filepath.Join(t.TempDir(), "business-reports.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	if err := rstore.Save(report); err != nil {
		t.Fatalf("ReportStore.Save: %v", err)
	}

	listed := rstore.List(testProject, testSpecID)
	if len(listed) != 1 || listed[0].ReportID != report.ReportID {
		t.Fatalf("ReportStore.List = %+v, want 1 matching report", listed)
	}
}

func TestScopeContextExtractors_MissionScoutPlanProject(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	mCtx := buildTestMissionScopeContext(t, now)
	sCtx := buildTestScoutScopeContext(t)

	store, err := domain.OpenStore(filepath.Join(t.TempDir(), "decision-graph.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	tagger := knowledgeenrich.NewBatchTagger(store, nil, func() time.Time { return now })

	assertScopedEnrichment(t, tagger, &mCtx, api.KnowledgeEnrichRequest{
		Project: testProject, ScopeKind: knowledgescope.ScopeMission, MissionID: mCtx.MissionID, Mode: modeHeuristic,
	}, 1, "m-")
	assertScopedEnrichment(t, tagger, &sCtx, api.KnowledgeEnrichRequest{
		Project: testProject, ScopeKind: knowledgescope.ScopeScout, ScoutID: sCtx.ScoutID, Mode: modeHeuristic,
	}, 3, "s-")
}

func buildTestMissionScopeContext(t *testing.T, now time.Time) knowledgescope.Context {
	t.Helper()

	mission := api.MissionView{
		MissionID: "01MISSIONABC123",
		Project:   testProject,
		Profile:   "agy",
		Status:    "running",
		Prompt:    "Add 5-level scope selector for Knowledge Base graph",
		CreatedAt: now,
		UpdatedAt: now,
	}
	acts := []api.MissionActivity{
		{At: now.Add(time.Second), MissionID: mission.MissionID, Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: "Isolate mission graph from specs"}},
		{At: now.Add(2 * time.Second), MissionID: mission.MissionID, Kind: api.ActivityTurnEnd, Text: &api.ClippedText{Text: "Implemented mission_log extractor and strict SQL isolation from spec_doc rows."}},
	}

	mCtx := knowledgescope.ExtractMissionContext(mission, acts, "")
	if mCtx.Kind != knowledgescope.ScopeMission || len(mCtx.ExtraCands) != 1 {
		t.Fatalf("ExtractMissionContext = kind=%q cands=%d, want mission / 1", mCtx.Kind, len(mCtx.ExtraCands))
	}

	if mCtx.ExtraCands[0].SourceKind != "mission_log" || mCtx.ExtraCands[0].MissionID != mission.MissionID {
		t.Fatalf("unexpected mission candidate: %+v", mCtx.ExtraCands[0])
	}

	return mCtx
}

func buildTestScoutScopeContext(t *testing.T) knowledgescope.Context {
	t.Helper()

	exp := api.ScoutExpedition{
		ID:        "01SCOUTXYZ987",
		Project:   testProject,
		Topic:     "DuckPGQ performance benchmarks",
		Objective: "Compare DuckPGQ GRAPH_TABLE against SQL CTE fallback",
		Status:    "completed",
		Waypoints: []api.ScoutWaypoint{
			{ID: "wp-1", Title: "SQL/PGQ query latency", Status: "done", Note: "Sub-5ms on 500 nodes."},
		},
	}
	reportMD := "## Findings\nDuckPGQ handles multi-hop traversals cleanly with zero external server.\n\n## Recommendation\nKeep CTE fallback for offline hosts.\n"

	sCtx := knowledgescope.ExtractScoutContext(exp, reportMD)
	if sCtx.Kind != knowledgescope.ScopeScout || len(sCtx.ExtraCands) != 3 {
		t.Fatalf("ExtractScoutContext = kind=%q cands=%d, want scout / 3", sCtx.Kind, len(sCtx.ExtraCands))
	}

	for _, c := range sCtx.ExtraCands {
		if c.SourceKind != "scout_doc" || c.ScoutID != exp.ID {
			t.Fatalf("unexpected scout candidate: %+v", c)
		}
	}

	return sCtx
}

func assertScopedEnrichment(
	t *testing.T,
	tagger *knowledgeenrich.BatchTagger,
	sc *knowledgescope.Context,
	req api.KnowledgeEnrichRequest,
	wantCount int,
	wantClusterPrefix string,
) {
	t.Helper()

	res, items, err := tagger.EnrichWithScope(context.Background(), sc.ExtraCands, []string{compKnowledge, compDuckindex}, req, sc)
	if err != nil {
		t.Fatalf("EnrichWithScope(%s): %v", req.ScopeKind, err)
	}

	if res.ScopeKind != req.ScopeKind || len(items) != wantCount {
		t.Fatalf("unexpected %s enrich result: res=%+v items=%d", req.ScopeKind, res, len(items))
	}

	if !strings.HasPrefix(items[0].ClusterID, wantClusterPrefix) {
		t.Errorf("expected cluster prefix %q, got %q", wantClusterPrefix, items[0].ClusterID)
	}
}

func TestReportCluster_DeterministicTieBreakByID(t *testing.T) {
	t.Parallel()

	const (
		sharedLabel = "Shared Label"
		dom         = "ops"
	)

	decisions := []api.ReportDecisionItem{
		{QuestionID: "Q1", Title: "First", Domain: dom, ClusterID: "cl-c", ClusterLabel: sharedLabel},
		{QuestionID: "Q2", Title: "Second", Domain: dom, ClusterID: "cl-a", ClusterLabel: sharedLabel},
		{QuestionID: "Q3", Title: "Third", Domain: dom, ClusterID: "cl-b", ClusterLabel: sharedLabel},
		{QuestionID: "Q4", Title: "Fourth", Domain: dom, ClusterID: "cl-d", ClusterLabel: sharedLabel},
		{QuestionID: "Q5", Title: "Fifth", Domain: dom, ClusterID: "cl-e", ClusterLabel: sharedLabel},
	}

	wantOrder := []string{"cl-a", "cl-b", "cl-c", "cl-d", "cl-e"}

	for iter := range 30 {
		rep, err := knowledgereport.BuildBusinessReport(context.Background(), api.BusinessReportRequest{
			Project:  testProject,
			Language: "en",
		}, knowledgereport.Inputs{
			ProjectSlug: testProject,
			Decisions:   decisions,
			Now:         func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) },
		}, nil)
		if err != nil {
			t.Fatalf("iter %d BuildBusinessReport: %v", iter, err)
		}

		if len(rep.Clusters) != len(wantOrder) {
			t.Fatalf("iter %d clusters = %d, want %d", iter, len(rep.Clusters), len(wantOrder))
		}

		for i, wantID := range wantOrder {
			if rep.Clusters[i].ID != wantID {
				t.Fatalf("iter %d cluster[%d] = %q, want %q (full=%+v)", iter, i, rep.Clusters[i].ID, wantID, rep.Clusters)
			}
		}
	}
}

func TestExtractSpecContext_AllowsIntraRepoAbsoluteSymlinkAndRejectsEscape(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	outside := t.TempDir()

	archiveDir := filepath.Join(repo, "docs", "specs", "archive")
	if err := os.MkdirAll(archiveDir, 0o750); err != nil {
		t.Fatal(err)
	}

	realSpec := filepath.Join(archiveDir, "INK-99-real.md")
	specContent := "# INK-99\n\n## Summary\nIntra-repo symlink works.\n\n## Decisions\n- D1 — Keep symlink? → A, yes\n"

	if err := os.WriteFile(realSpec, []byte(specContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Intra-repo ABSOLUTE symlink must succeed.
	intraLink := filepath.Join(repo, "docs", "specs", "INK-99-link.md")
	if err := os.Symlink(realSpec, intraLink); err != nil {
		t.Fatal(err)
	}

	sc := knowledgescope.ExtractSpecContext(repo, api.SpecSummary{
		ID:      "INK-99",
		Project: testProject,
		Path:    "docs/specs/INK-99-link.md",
	})
	if !strings.Contains(sc.Summary, "Intra-repo symlink works.") || len(sc.SpecDecisions) != 1 {
		t.Fatalf("intra-repo absolute symlink was not read: %+v", sc)
	}

	// Escaping absolute symlink must be rejected.
	secretFile := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secretFile, []byte("## Summary\nTOP_SECRET_OUTSIDE\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	escapeLink := filepath.Join(repo, "docs", "specs", "INK-99-escape.md")
	if err := os.Symlink(secretFile, escapeLink); err != nil {
		t.Fatal(err)
	}

	scEsc := knowledgescope.ExtractSpecContext(repo, api.SpecSummary{
		ID:      "INK-99",
		Project: testProject,
		Path:    "docs/specs/INK-99-escape.md",
	})
	if scEsc.Summary != "" {
		t.Fatalf("escaping symlink leaked outside content: %+v", scEsc)
	}
}
