package api

// DecisionAnalyticsRequest is POST /v1/decisions/analytics.
type DecisionAnalyticsRequest struct {
	Mode    string `json:"mode,omitempty"`   // "overview" (default) | "search" | "terms" | "clusters"
	Query   string `json:"query,omitempty"`  // Optional search query (BM25 / lexical + similarity)
	Project string `json:"project,omitempty"`
	Area    string `json:"area,omitempty"`
	Status  string `json:"status,omitempty"` // "confirmed" (default) | "all" | "pending"
	Limit   int    `json:"limit,omitempty"`
}

// DecisionTotals summarizes aggregate counts across the filtered decisions.
type DecisionTotals struct {
	Total              int     `json:"total"`
	Confirmed          int     `json:"confirmed"`
	Pending            int     `json:"pending"`
	Critical           int     `json:"critical"`
	WithChoice         int     `json:"with_choice"`
	RecommendedChosen  int     `json:"recommended_chosen"`
	RecommendedRatePct float64 `json:"recommended_rate_pct"`
	WithOwnerNote      int     `json:"with_owner_note"`
}

// DecisionCountItem is one frequency bucket (area, tag, choice, term, or bigram).
type DecisionCountItem struct {
	Key   string  `json:"key"`
	Count int     `json:"count"`
	Share float64 `json:"share_pct,omitempty"`
}

// DecisionCluster groups recurring/similar decisions discovered via DuckDB Jaccard similarity.
type DecisionCluster struct {
	Theme          string   `json:"theme"`
	Area           string   `json:"area,omitempty"`
	Count          int      `json:"count"`
	SampleTitles   []string `json:"sample_titles"`
	CommonChoices  []string `json:"common_choices,omitempty"`
	AvgSimilarity  float64  `json:"avg_similarity"`
	QuestionIDs    []string `json:"question_ids"`
}

// DecisionMatch is one ranked decision record returned by analytics or search.
type DecisionMatch struct {
	QuestionID        string   `json:"question_id"`
	Project           string   `json:"project"`
	Kind              string   `json:"kind"`
	Title             string   `json:"title"`
	Area              string   `json:"area,omitempty"`
	SpecID            string   `json:"spec_id,omitempty"`
	RoundID           string   `json:"round_id,omitempty"`
	Tags              []string `json:"tags,omitempty"`
	Critical          bool     `json:"critical"`
	Status            string   `json:"status"`
	AnswerChoice      string   `json:"answer_choice,omitempty"`
	AnswerLabel       string   `json:"answer_label,omitempty"`
	AnswerWords       string   `json:"answer_words,omitempty"`
	AnswerRecommended bool     `json:"answer_recommended,omitempty"`
	AnsweredAt        string   `json:"answered_at,omitempty"`
	AskedAt           string   `json:"asked_at,omitempty"`
	Score             float64  `json:"score,omitempty"`
}

// DecisionAnalyticsResponse is returned by POST /v1/decisions/analytics.
type DecisionAnalyticsResponse struct {
	Engine             string              `json:"engine"` // "duckdb-fts-bm25" | "duckdb-sql-lexical"
	Totals             DecisionTotals      `json:"totals"`
	TopAreas           []DecisionCountItem `json:"top_areas"`
	TopTags            []DecisionCountItem `json:"top_tags"`
	ChoiceDistribution []DecisionCountItem `json:"choice_distribution"`
	TopTerms           []DecisionCountItem `json:"top_terms"`
	TopBigrams         []DecisionCountItem `json:"top_bigrams"`
	RecurringClusters  []DecisionCluster   `json:"recurring_clusters"`
	Matches            []DecisionMatch     `json:"matches"`
}

// DecisionSQLRequest is POST /v1/decisions/query (read-only DuckDB SQL).
type DecisionSQLRequest struct {
	SQL   string `json:"sql"`
	Limit int    `json:"limit,omitempty"`
}

// DecisionSQLResponse is returned by POST /v1/decisions/query.
type DecisionSQLResponse struct {
	Columns   []string         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	RowCount  int              `json:"row_count"`
	Truncated bool             `json:"truncated,omitempty"`
}
