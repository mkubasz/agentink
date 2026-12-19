package duckindex_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const eventQuestionAsked = "QuestionAsked"

func seedDecisionAnalyticsIndex(t *testing.T) *duckindex.Index {
	t.Helper()

	ctx := context.Background()

	idx, err := duckindex.Open(ctx, filepath.Join(t.TempDir(), "hub.duckdb"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t.Cleanup(func() { _ = idx.Close() })

	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	decisions := []struct {
		id       string
		title    string
		area     string
		tags     string
		choice   string
		words    string
		recA     bool
		critical bool
	}{
		{
			id:     "01DECISION0000000000000001",
			title:  "Jak wdrożyć podejście shadcn w panelu AgentInk?",
			area:   "ui",
			tags:   `["shadcn","panel"]`,
			choice: "A",
			words:  "A — Zero-build prymitywy shadcn w panelu",
			recA:   true,
		},
		{
			id:     "01DECISION0000000000000002",
			title:  "Jak wdrożyć panel ustawień shadcn w profilu AgentInk?",
			area:   "ui",
			tags:   `["shadcn","profile"]`,
			choice: "A",
			words:  "A — Przycisk Profile i prymitywy shadcn w panelu",
			recA:   true,
		},
		{
			id:     "01DECISION0000000000000003",
			title:  "Provider i tani model LLM dla Zarządcy Włości",
			area:   "ui",
			tags:   `["llm","steward"]`,
			choice: "A",
			words:  "A — Agnostyczni AI providers z tanim CLI haiku oraz OpenRouter i Cloudflare",
			recA:   true,
		},
		{
			id:       "01DECISION0000000000000004",
			title:    "Bind panel to loopback only?",
			area:     "security",
			tags:     `["csp","loopback"]`,
			choice:   "B",
			words:    "B — Loopback 127.0.0.1 z twardym CSP",
			recA:     true,
			critical: true,
		},
	}

	for i, d := range decisions {
		at := base.Add(time.Duration(i*10) * time.Minute)

		recFlag := "false"
		if d.recA {
			recFlag = "true"
		}

		critFlag := "false"
		if d.critical {
			critFlag = "true"
		}

		askedData := json.RawMessage(`{"question":{"kind":"decision","title":"` + d.title + `","body":"Szczegóły decyzji dla ` + d.area + `","critical":` + critFlag + `,"area":"` + d.area + `","tags":` + d.tags + `,"options":[{"key":"A","label":"Opcja rekomendowana shadcn","recommended":` + recFlag + `},{"key":"B","label":"Alternatywa loopback"}]},"content_hash":"h"}`)
		ansData := json.RawMessage(`{"question_id":"` + d.id + `","question_rev":1,"status":"confirmed","source":{"kind":"browser","actor":"owner"},"fields":{"choice":{"kind":"choice","value":"` + d.choice + `","confidence":1,"confirmed":true}},"words":"` + d.words + `","confirmed_at":"` + at.Add(time.Minute).Format(time.RFC3339Nano) + `"}`)

		if err := idx.ApplyEvent(ctx, eventlog.Envelope{
			ID: eventlog.NewID(at), Type: eventQuestionAsked, At: at,
			Project: testProject, Subject: "question/" + d.id, Rev: 1, Data: askedData,
		}); err != nil {
			t.Fatalf("ApplyEvent asked %s: %v", d.id, err)
		}

		if err := idx.ApplyEvent(ctx, eventlog.Envelope{
			ID: eventlog.NewID(at.Add(time.Minute)), Type: "AnswerConfirmed", At: at.Add(time.Minute),
			Project: testProject, Subject: "question/" + d.id, Rev: 1, Data: ansData,
		}); err != nil {
			t.Fatalf("ApplyEvent confirmed %s: %v", d.id, err)
		}
	}

	return idx
}

func TestIndex_AnalyzeDecisionsTextAnalyticsAndSearch(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx := seedDecisionAnalyticsIndex(t)

	res, err := idx.AnalyzeDecisions(ctx, api.DecisionAnalyticsRequest{
		Status: statusConfirmed,
		Limit:  10,
	})
	if err != nil {
		t.Fatalf("AnalyzeDecisions: %v", err)
	}

	assertDecisionOverviewMetrics(t, res)

	searchRes, err := idx.AnalyzeDecisions(ctx, api.DecisionAnalyticsRequest{
		Query:  "shadcn panel",
		Status: statusConfirmed,
		Limit:  5,
	})
	if err != nil {
		t.Fatalf("AnalyzeDecisions search: %v", err)
	}

	if len(searchRes.Matches) < 2 {
		t.Fatalf("expected >= 2 matches for 'shadcn panel', got %+v", searchRes.Matches)
	}
}

func assertDecisionOverviewMetrics(t *testing.T, res api.DecisionAnalyticsResponse) {
	t.Helper()

	if res.Totals.Confirmed != 4 || res.Totals.RecommendedChosen != 3 || res.Totals.RecommendedRatePct != 75 {
		t.Fatalf("unexpected totals: %+v", res.Totals)
	}

	if len(res.TopAreas) == 0 || res.TopAreas[0].Key != "ui" || res.TopAreas[0].Count != 3 {
		t.Fatalf("expected top area ui=3, got %+v", res.TopAreas)
	}

	if len(res.TopTags) == 0 || res.TopTags[0].Key != "shadcn" || res.TopTags[0].Count != 2 {
		t.Fatalf("expected top tag shadcn=2, got %+v", res.TopTags)
	}

	if len(res.TopTerms) == 0 {
		t.Fatalf("expected non-empty top_terms from DuckDB text tokenization")
	}

	if len(res.RecurringClusters) == 0 || res.RecurringClusters[0].Count < 2 {
		t.Fatalf("expected Jaccard recurring cluster for similar shadcn UI decisions, got %+v", res.RecurringClusters)
	}
}

func TestIndex_QueryDecisionsSQLAndReadOnlyGuard(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	idx := seedDecisionAnalyticsIndex(t)

	res, err := idx.QueryDecisionsSQL(ctx, api.DecisionSQLRequest{
		SQL: `SELECT area, COUNT(*) AS cnt FROM questions WHERE status = 'confirmed' GROUP BY area ORDER BY cnt DESC`,
	})
	if err != nil {
		t.Fatalf("QueryDecisionsSQL: %v", err)
	}

	if res.RowCount != 2 || len(res.Columns) != 2 {
		t.Fatalf("unexpected sql result: %+v", res)
	}

	badQueries := []string{
		"",
		"DROP TABLE questions",
		"DELETE FROM questions",
		"SELECT * FROM questions; DROP TABLE questions",
		"SELECT * FROM read_csv_auto('/etc/passwd')",
		"PRAGMA show_tables",
		"COPY questions TO '/tmp/out.csv'",
	}

	for _, q := range badQueries {
		_, err := idx.QueryDecisionsSQL(ctx, api.DecisionSQLRequest{SQL: q})
		if !errors.Is(err, duckindex.ErrEmptySQL) &&
			!errors.Is(err, duckindex.ErrReadOnlySQL) &&
			!errors.Is(err, duckindex.ErrForbiddenSQL) {
			t.Errorf("QueryDecisionsSQL(%q) = %v, want read-only guard error", q, err)
		}
	}
}
