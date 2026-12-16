package duckindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Sentinel errors for read-only DuckDB analytical SQL queries.
var (
	ErrEmptySQL     = errors.New("duckindex: sql query must not be empty")
	ErrReadOnlySQL  = errors.New("duckindex: only single read-only SELECT or WITH queries are allowed")
	ErrForbiddenSQL = errors.New("duckindex: forbidden SQL keyword or function in read-only query")
)

const (
	defaultAnalyticsLimit = 15
	maxAnalyticsLimit     = 50
	defaultSQLRowLimit    = 50
	maxSQLRowLimit        = 100
	sqlQueryTimeout       = 3 * time.Second
	clusterJaccardCutoff  = 0.28
)

const decisionWhereClause = `
WHERE (
	(? = 'confirmed' AND status IN ('confirmed', 'delivered'))
	OR (? = 'pending' AND status IN ('asked', 'rendered', 'published', 'received', 'confirming'))
	OR (? = 'all' AND status <> 'withdrawn')
)
AND (? = '' OR project = ?)
AND (? = '' OR area = ?)`

// Bilingual Polish + English stopwords filtered out during DuckDB term/bigram analytics.
//
//nolint:gosec // static Polish/English stopword list, not credentials
const decisionStopwordsSQL = `('i','w','z','na','do','o','od','po','za','ze','to','je','si','sie','nie','tak','czy','lub','oraz','albo','jak','jaki','jakie','jakich','jest','sa','byc','byl','byla','bylo','bedzie','dla','przez','przy','bez','nad','pod','przed','poza','ten','ta','te','tym','tej','tych','tego','ktory','ktora','ktore','ktorych','co','kto','gdzie','kiedy','tylko','juz','jeszcze','tez','wiec','ale','lecz','bo','gdy','jesli','moze','mozna','mam','masz','mamy','ma','maja','mial','miec','np','itp','itd','etc','ok','the','and','for','with','that','this','from','are','was','were','been','have','has','had','not','but','you','your','our','can','will','would','should','could','into','over','under','only','also','use','using','used','via','per','all','any','one','two','new','add','run','set','get','mode','option','options','choice','decision','question')`

var (
	sqlLineCommentRe  = regexp.MustCompile(`--[^\n]*`)
	sqlBlockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	sqlForbiddenRe    = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|create|replace|truncate|merge|grant|revoke|attach|detach|copy|export|import|pragma|install|load|set|reset|call|checkpoint|vacuum|force|duckdb_settings|duckdb_secrets|read_csv|read_csv_auto|read_parquet|read_json|read_json_auto|read_text|read_blob|glob|httpfs|s3|getenv|current_setting)\b`)
)

// AnalyzeDecisions runs lightweight DuckDB text analytics (inspired by
// duckdb.org/2025/06/13/text-analytics): frequency breakdowns, Polish+English
// term/bigram extraction, Jaccard similarity clustering, and BM25/lexical search.
func (idx *Index) AnalyzeDecisions(ctx context.Context, req api.DecisionAnalyticsRequest) (api.DecisionAnalyticsResponse, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.DecisionAnalyticsResponse{}, ErrClosed
	}

	status := normalizeAnalyticsStatus(req.Status)
	limit := clampInt(req.Limit, defaultAnalyticsLimit, 1, maxAnalyticsLimit)
	args := []any{status, status, status, req.Project, req.Project, req.Area, req.Area}

	engine := "duckdb-sql-lexical"
	if idx.ensureFTSIndexLocked(ctx) {
		engine = "duckdb-fts-bm25"
	}

	totals, err := idx.queryDecisionTotalsLocked(ctx, args)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	topAreas, err := idx.queryCountBucketsLocked(ctx,
		`SELECT COALESCE(NULLIF(area, ''), 'general') AS k, COUNT(*) AS cnt FROM questions`+decisionWhereClause+` GROUP BY 1 ORDER BY cnt DESC, k ASC LIMIT ?`,
		args, limit, totals.Total,
	)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	topTags, err := idx.queryTopTagsLocked(ctx, args, limit, totals.Total)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	choices, err := idx.queryCountBucketsLocked(ctx,
		`SELECT COALESCE(NULLIF(answer_choice, ''), 'free-text/pending') AS k, COUNT(*) AS cnt FROM questions`+decisionWhereClause+` GROUP BY 1 ORDER BY cnt DESC, k ASC LIMIT ?`,
		args, limit, totals.Total,
	)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	topTerms, err := idx.queryTopTermsLocked(ctx, args, limit)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	topBigrams, err := idx.queryTopBigramsLocked(ctx, args, limit)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	clusters, err := idx.queryRecurringClustersLocked(ctx, args, min(limit, 10))
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	matches, err := idx.queryDecisionMatchesLocked(ctx, args, strings.TrimSpace(req.Query), engine == "duckdb-fts-bm25", limit)
	if err != nil {
		return api.DecisionAnalyticsResponse{}, err
	}

	return api.DecisionAnalyticsResponse{
		Engine:             engine,
		Totals:             totals,
		TopAreas:           topAreas,
		TopTags:            topTags,
		ChoiceDistribution: choices,
		TopTerms:           topTerms,
		TopBigrams:         topBigrams,
		RecurringClusters:  clusters,
		Matches:            matches,
	}, nil
}

func (idx *Index) ensureFTSIndexLocked(ctx context.Context) bool {
	if !idx.ftsAvailable {
		return false
	}

	if !idx.ftsDirty {
		return true
	}

	_, err := idx.db.ExecContext(ctx,
		`PRAGMA create_fts_index('questions', 'question_id', 'title', 'body', 'answer_label', 'answer_words', 'area', 'tags_json', stemmer = 'porter', stopwords = 'none', strip_accents = 1, lower = 1, overwrite = 1)`,
	)
	if err != nil {
		idx.ftsAvailable = false

		return false
	}

	idx.ftsDirty = false

	return true
}

func (idx *Index) queryDecisionTotalsLocked(ctx context.Context, args []any) (api.DecisionTotals, error) {
	var t api.DecisionTotals

	err := idx.db.QueryRowContext(ctx,
		`SELECT
			COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN status IN ('confirmed', 'delivered') THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status IN ('asked', 'rendered', 'published', 'received', 'confirming') THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN critical THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN answer_choice <> '' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN answer_recommended THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN answer_words <> '' THEN 1 ELSE 0 END), 0)
		 FROM questions`+decisionWhereClause,
		args...,
	).Scan(&t.Total, &t.Confirmed, &t.Pending, &t.Critical, &t.WithChoice, &t.RecommendedChosen, &t.WithOwnerNote)
	if err != nil {
		return api.DecisionTotals{}, fmt.Errorf("duckindex: decision totals: %w", err)
	}

	if t.WithChoice > 0 {
		t.RecommendedRatePct = round1(float64(t.RecommendedChosen) * 100 / float64(t.WithChoice))
	}

	return t, nil
}

func (idx *Index) queryCountBucketsLocked(ctx context.Context, query string, baseArgs []any, limit, total int) ([]api.DecisionCountItem, error) {
	allArgs := append(append([]any(nil), baseArgs...), limit)

	rows, err := idx.db.QueryContext(ctx, query, allArgs...)
	if err != nil {
		return nil, fmt.Errorf("duckindex: count buckets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]api.DecisionCountItem, 0)

	for rows.Next() {
		var it api.DecisionCountItem
		if err := rows.Scan(&it.Key, &it.Count); err != nil {
			return nil, err
		}

		if total > 0 {
			it.Share = round1(float64(it.Count) * 100 / float64(total))
		}

		out = append(out, it)
	}

	return out, rows.Err()
}

func (idx *Index) queryTopTagsLocked(ctx context.Context, baseArgs []any, limit, total int) ([]api.DecisionCountItem, error) {
	const q = `
WITH filtered AS (
	SELECT tags_json FROM questions` + decisionWhereClause + `
),
expanded AS (
	SELECT lower(trim(unnest(CAST(from_json(tags_json, '["VARCHAR"]') AS VARCHAR[])))) AS tag
	FROM filtered
	WHERE tags_json <> '' AND tags_json <> '[]'
)
SELECT tag, COUNT(*) AS cnt
FROM expanded
WHERE tag <> ''
GROUP BY tag
ORDER BY cnt DESC, tag ASC
LIMIT ?`

	return idx.queryCountBucketsLocked(ctx, q, baseArgs, limit, total)
}

func (idx *Index) queryTopTermsLocked(ctx context.Context, baseArgs []any, limit int) ([]api.DecisionCountItem, error) {
	const q = `
WITH filtered AS (
	SELECT question_id, title || ' ' || answer_label || ' ' || answer_words || ' ' || area AS doc
	FROM questions` + decisionWhereClause + `
),
tokens AS (
	SELECT
		question_id,
		unnest(regexp_split_to_array(lower(strip_accents(doc)), '[^a-z0-9]+')) AS tok
	FROM filtered
)
SELECT tok, COUNT(DISTINCT question_id) AS doc_freq
FROM tokens
WHERE length(tok) >= 3
  AND NOT regexp_matches(tok, '^[0-9]+$')
  AND tok NOT IN ` + decisionStopwordsSQL + `
GROUP BY tok
ORDER BY doc_freq DESC, tok ASC
LIMIT ?`

	return idx.queryCountBucketsLocked(ctx, q, baseArgs, limit, 0)
}

func (idx *Index) queryTopBigramsLocked(ctx context.Context, baseArgs []any, limit int) ([]api.DecisionCountItem, error) {
	const q = `
WITH filtered AS (
	SELECT question_id,
		list_filter(
			regexp_split_to_array(lower(strip_accents(title || ' ' || answer_label || ' ' || answer_words)), '[^a-z0-9]+'),
			lambda x: length(x) >= 3 AND NOT regexp_matches(x, '^[0-9]+$') AND x NOT IN ` + decisionStopwordsSQL + `
		) AS toks
	FROM questions` + decisionWhereClause + `
),
pairs AS (
	SELECT
		question_id,
		toks[i] || ' ' || toks[i + 1] AS bigram
	FROM filtered,
		LATERAL generate_series(1, GREATEST(len(toks) - 1, 0)) AS g(i)
	WHERE len(toks) >= 2 AND toks[i] <> toks[i + 1]
)
SELECT bigram, COUNT(DISTINCT question_id) AS cnt
FROM pairs
GROUP BY bigram
HAVING COUNT(DISTINCT question_id) >= 2
ORDER BY cnt DESC, bigram ASC
LIMIT ?`

	return idx.queryCountBucketsLocked(ctx, q, baseArgs, limit, 0)
}

func (idx *Index) queryRecurringClustersLocked(ctx context.Context, baseArgs []any, limit int) ([]api.DecisionCluster, error) {
	const q = `
WITH filtered AS (
	SELECT
		question_id, title, area, answer_choice, answer_label,
		lower(strip_accents(trim(title || ' ' || area || ' ' || answer_label))) AS norm_text
	FROM questions` + decisionWhereClause + `
),
pairs AS (
	SELECT
		a.question_id AS id_a,
		b.question_id AS id_b,
		a.title AS title_a,
		b.title AS title_b,
		a.area AS area_a,
		a.answer_choice AS choice_a,
		b.answer_choice AS choice_b,
		jaccard(a.norm_text, b.norm_text) AS sim
	FROM filtered a
	JOIN filtered b ON a.question_id < b.question_id
	WHERE jaccard(a.norm_text, b.norm_text) >= ?
)
SELECT id_a, id_b, title_a, title_b, area_a, choice_a, choice_b, sim
FROM pairs
ORDER BY sim DESC
LIMIT 200`

	allArgs := append(append([]any(nil), baseArgs...), clusterJaccardCutoff)

	rows, err := idx.db.QueryContext(ctx, q, allArgs...)
	if err != nil {
		return nil, fmt.Errorf("duckindex: recurring clusters: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return buildClustersFromPairs(rows, limit)
}

type similarityPair struct {
	idA, idB, titleA, titleB, area, choiceA, choiceB string
	sim                                              float64
}

type clusterGroup struct {
	ids     map[string]bool
	titles  []string
	choices map[string]int
	area    string
	simSum  float64
	simCnt  int
}

func (g *clusterGroup) addMember(id, title, choice string, idToGroup map[string]*clusterGroup) {
	if !g.ids[id] {
		g.ids[id] = true
		g.titles = append(g.titles, title)
		idToGroup[id] = g
	}

	if choice != "" {
		g.choices[choice]++
	}
}

func (g *clusterGroup) toCluster() api.DecisionCluster {
	ids := make([]string, 0, len(g.ids))
	for id := range g.ids {
		ids = append(ids, id)
	}

	sort.Strings(ids)

	samples := g.titles
	if len(samples) > 4 {
		samples = samples[:4]
	}

	choices := make([]string, 0, len(g.choices))
	for ch, cnt := range g.choices {
		choices = append(choices, fmt.Sprintf("%s (%d)", ch, cnt))
	}

	sort.Strings(choices)

	avg := 0.0
	if g.simCnt > 0 {
		avg = round2(g.simSum / float64(g.simCnt))
	}

	theme := ""
	if len(samples) > 0 {
		theme = samples[0]
	}

	return api.DecisionCluster{
		Theme:         theme,
		Area:          g.area,
		Count:         len(ids),
		SampleTitles:  samples,
		CommonChoices: choices,
		AvgSimilarity: avg,
		QuestionIDs:   ids,
	}
}

func buildClustersFromPairs(rows *sql.Rows, limit int) ([]api.DecisionCluster, error) {
	var pairs []similarityPair

	for rows.Next() {
		var p similarityPair
		if err := rows.Scan(&p.idA, &p.idB, &p.titleA, &p.titleB, &p.area, &p.choiceA, &p.choiceB, &p.sim); err != nil {
			return nil, err
		}

		pairs = append(pairs, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	groups := groupSimilarityPairs(pairs, limit)
	out := make([]api.DecisionCluster, 0, len(groups))

	for _, g := range groups {
		out = append(out, g.toCluster())
	}

	return out, nil
}

func groupSimilarityPairs(pairs []similarityPair, limit int) []*clusterGroup {
	var groups []*clusterGroup

	idToGroup := map[string]*clusterGroup{}

	for _, p := range pairs {
		target := idToGroup[p.idA]
		if target == nil {
			target = idToGroup[p.idB]
		}

		if target == nil {
			target = &clusterGroup{
				ids:     map[string]bool{},
				choices: map[string]int{},
				area:    p.area,
			}
			groups = append(groups, target)
		}

		target.addMember(p.idA, p.titleA, p.choiceA, idToGroup)
		target.addMember(p.idB, p.titleB, p.choiceB, idToGroup)

		target.simSum += p.sim
		target.simCnt++
	}

	sort.Slice(groups, func(i, j int) bool {
		if len(groups[i].ids) != len(groups[j].ids) {
			return len(groups[i].ids) > len(groups[j].ids)
		}

		return groups[i].simSum > groups[j].simSum
	})

	if len(groups) > limit {
		return groups[:limit]
	}

	return groups
}

func (idx *Index) queryDecisionMatchesLocked(
	ctx context.Context,
	baseArgs []any,
	query string,
	useFTS bool,
	limit int,
) ([]api.DecisionMatch, error) {
	if query == "" {
		return idx.queryRecentDecisionsLocked(ctx, baseArgs, limit)
	}

	if useFTS {
		matches, err := idx.queryDecisionsBM25Locked(ctx, baseArgs, query, limit)
		if err == nil && len(matches) > 0 {
			return matches, nil
		}
	}

	return idx.queryDecisionsLexicalLocked(ctx, baseArgs, query, limit)
}

func (idx *Index) queryRecentDecisionsLocked(ctx context.Context, baseArgs []any, limit int) ([]api.DecisionMatch, error) {
	const q = `
SELECT question_id, project, kind, title, area, spec_id, round_id, tags_json, critical, status,
       answer_choice, answer_label, answer_words, answer_recommended, answered_at, asked_at, 0.0 AS score
FROM questions` + decisionWhereClause + `
ORDER BY CASE WHEN answered_at <> '' THEN answered_at ELSE asked_at END DESC, question_id ASC
LIMIT ?`

	return idx.scanDecisionMatchesLocked(ctx, q, append(append([]any(nil), baseArgs...), limit))
}

func (idx *Index) queryDecisionsBM25Locked(ctx context.Context, baseArgs []any, query string, limit int) ([]api.DecisionMatch, error) {
	const q = `
SELECT question_id, project, kind, title, area, spec_id, round_id, tags_json, critical, status,
       answer_choice, answer_label, answer_words, answer_recommended, answered_at, asked_at,
       COALESCE(fts_main_questions.match_bm25(question_id, ?), 0.0) AS score
FROM questions` + decisionWhereClause + `
AND fts_main_questions.match_bm25(question_id, ?) IS NOT NULL
ORDER BY score DESC, answered_at DESC
LIMIT ?`

	args := make([]any, 0, len(baseArgs)+3)
	args = append(args, query)
	args = append(args, baseArgs...)
	args = append(args, query, limit)

	return idx.scanDecisionMatchesLocked(ctx, q, args)
}

func (idx *Index) queryDecisionsLexicalLocked(ctx context.Context, baseArgs []any, query string, limit int) ([]api.DecisionMatch, error) {
	const q = `
WITH qnorm AS (
	SELECT
		lower(strip_accents(?)) AS qtext,
		list_filter(regexp_split_to_array(lower(strip_accents(?)), '[^a-z0-9]+'), lambda x: length(x) >= 2) AS qtoks
),
scored AS (
	SELECT
		q.question_id, q.project, q.kind, q.title, q.area, q.spec_id, q.round_id, q.tags_json, q.critical, q.status,
		q.answer_choice, q.answer_label, q.answer_words, q.answer_recommended, q.answered_at, q.asked_at,
		(
			CASE WHEN contains(lower(strip_accents(q.search_text)), qn.qtext) THEN 2.0 ELSE 0.0 END
			+ CAST(len(list_filter(qn.qtoks, lambda t: contains(lower(strip_accents(q.search_text)), t))) AS DOUBLE)
			+ jaro_winkler_similarity(lower(strip_accents(q.title)), qn.qtext)
			+ jaccard(lower(strip_accents(q.title || ' ' || q.answer_label)), qn.qtext)
		) AS score
	FROM questions q, qnorm qn` + decisionWhereClause + `
)
SELECT question_id, project, kind, title, area, spec_id, round_id, tags_json, critical, status,
       answer_choice, answer_label, answer_words, answer_recommended, answered_at, asked_at,
       ROUND(score, 3) AS score
FROM scored
WHERE score >= 0.65
ORDER BY score DESC, answered_at DESC
LIMIT ?`

	args := make([]any, 0, len(baseArgs)+3)
	args = append(args, query, query)
	args = append(args, baseArgs...)
	args = append(args, limit)

	return idx.scanDecisionMatchesLocked(ctx, q, args)
}

func (idx *Index) scanDecisionMatchesLocked(ctx context.Context, query string, args []any) ([]api.DecisionMatch, error) {
	rows, err := idx.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("duckindex: query decision matches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]api.DecisionMatch, 0)

	for rows.Next() {
		var (
			m        api.DecisionMatch
			tagsJSON string
		)

		if err := rows.Scan(
			&m.QuestionID, &m.Project, &m.Kind, &m.Title, &m.Area, &m.SpecID, &m.RoundID, &tagsJSON,
			&m.Critical, &m.Status, &m.AnswerChoice, &m.AnswerLabel, &m.AnswerWords,
			&m.AnswerRecommended, &m.AnsweredAt, &m.AskedAt, &m.Score,
		); err != nil {
			return nil, fmt.Errorf("duckindex: scan decision match: %w", err)
		}

		_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
		if len(m.Tags) == 0 {
			m.Tags = nil
		}

		m.Score = round2(m.Score)
		out = append(out, m)
	}

	return out, rows.Err()
}

// ValidateReadOnlySQL verifies that rawSQL is a single read-only SELECT/WITH
// statement without DDL, DML, filesystem/network readers, or DuckDB pragmas.
func ValidateReadOnlySQL(rawSQL string) (string, error) {
	stripped := sqlBlockCommentRe.ReplaceAllString(rawSQL, " ")
	stripped = sqlLineCommentRe.ReplaceAllString(stripped, " ")
	trimmed := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(stripped), ";"))

	if trimmed == "" {
		return "", ErrEmptySQL
	}

	if strings.ContainsRune(trimmed, ';') {
		return "", ErrReadOnlySQL
	}

	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "SELECT ") && !strings.HasPrefix(upper, "WITH ") {
		return "", ErrReadOnlySQL
	}

	if sqlForbiddenRe.MatchString(trimmed) {
		return "", ErrForbiddenSQL
	}

	return trimmed, nil
}

// QueryDecisionsSQL runs a validated, bounded read-only DuckDB analytical SQL
// query against hub.duckdb tables (questions, specs, plans, plan_items,
// missions, projects, events).
func (idx *Index) QueryDecisionsSQL(ctx context.Context, req api.DecisionSQLRequest) (api.DecisionSQLResponse, error) {
	cleanSQL, err := ValidateReadOnlySQL(req.SQL)
	if err != nil {
		return api.DecisionSQLResponse{}, err
	}

	limit := clampInt(req.Limit, defaultSQLRowLimit, 1, maxSQLRowLimit)

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.DecisionSQLResponse{}, ErrClosed
	}

	qctx, cancel := context.WithTimeout(ctx, sqlQueryTimeout)
	defer cancel()

	wrapped := fmt.Sprintf("SELECT * FROM (%s) AS _q LIMIT %d", cleanSQL, limit+1) //nolint:gosec // cleanSQL is strictly validated as single read-only SELECT/WITH by ValidateReadOnlySQL

	rows, err := idx.db.QueryContext(qctx, wrapped)
	if err != nil {
		return api.DecisionSQLResponse{}, fmt.Errorf("duckindex: sql query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return api.DecisionSQLResponse{}, fmt.Errorf("duckindex: sql columns: %w", err)
	}

	results := make([]map[string]any, 0)
	truncated := false

	for rows.Next() {
		if len(results) >= limit {
			truncated = true

			break
		}

		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))

		for i := range vals {
			ptrs[i] = &vals[i]
		}

		if err := rows.Scan(ptrs...); err != nil {
			return api.DecisionSQLResponse{}, fmt.Errorf("duckindex: scan sql row: %w", err)
		}

		rowMap := make(map[string]any, len(cols))
		for i, col := range cols {
			rowMap[col] = normalizeSQLCell(vals[i])
		}

		results = append(results, rowMap)
	}

	if err := rows.Err(); err != nil {
		return api.DecisionSQLResponse{}, fmt.Errorf("duckindex: iterate sql rows: %w", err)
	}

	return api.DecisionSQLResponse{
		Columns:   cols,
		Rows:      results,
		RowCount:  len(results),
		Truncated: truncated,
	}, nil
}

func normalizeSQLCell(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	default:
		return x
	}
}

func normalizeAnalyticsStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "all":
		return "all"
	case "pending":
		return "pending"
	default:
		return "confirmed"
	}
}

func clampInt(val, def, lo, hi int) int {
	if val <= 0 {
		return def
	}

	return max(lo, min(hi, val))
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
