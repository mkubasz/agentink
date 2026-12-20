package api

import "time"

// MissionResumeQuestion summarizes one question linked to a mission/session for
// quick session continuity ("which questions were already answered vs open").
type MissionResumeQuestion struct {
	QuestionID        string     `json:"question_id"`
	Project           string     `json:"project"`
	Kind              string     `json:"kind"`
	Title             string     `json:"title"`
	Status            string     `json:"status"`
	Critical          bool       `json:"critical,omitempty"`
	SpecID            string     `json:"spec_id,omitempty"`
	MissionID         string     `json:"mission_id,omitempty"`
	RoundID           string     `json:"round_id,omitempty"`
	Area              string     `json:"area,omitempty"`
	Tags              []string   `json:"tags,omitempty"`
	GroupTags         []string   `json:"group_tags,omitempty"`
	Domain            string     `json:"domain,omitempty"`
	Impact            string     `json:"impact,omitempty"`
	DecisionKind      string     `json:"decision_kind,omitempty"`
	BusinessSummary   string     `json:"business_summary,omitempty"`
	AnswerChoice      string     `json:"answer_choice,omitempty"`
	AnswerLabel       string     `json:"answer_label,omitempty"`
	AnswerWords       string     `json:"answer_words,omitempty"`
	AnswerRecommended bool       `json:"answer_recommended,omitempty"`
	MatchReason       string     `json:"match_reason,omitempty"` // "mission_id" | "rex_block" | "spec_id"
	AskedAt           time.Time  `json:"asked_at"`
	AnsweredAt        *time.Time `json:"answered_at,omitempty"`
	DeliveryError     string     `json:"delivery_error,omitempty"`
	DeliveryFailedAt  *time.Time `json:"delivery_failed_at,omitempty"`
	CanRetryDelivery  bool       `json:"can_retry_delivery,omitempty"`
}

// MissionResumeState summarizes where an agent mission left off based on its
// activity timeline.
type MissionResumeState struct {
	TotalRecords     int        `json:"total_records"`
	ToolCalls        int        `json:"tool_calls"`
	ToolFailures     int        `json:"tool_failures"`
	Turns            int        `json:"turns"`
	LastKind         string     `json:"last_kind,omitempty"`
	LastTool         string     `json:"last_tool,omitempty"`
	LastAt           *time.Time `json:"last_at,omitempty"`
	LastPrompt       string     `json:"last_prompt,omitempty"`
	LastAgentReply   string     `json:"last_agent_reply,omitempty"`
	LastNotification string     `json:"last_notification,omitempty"`
	WaitingForOwner  bool       `json:"waiting_for_owner,omitempty"`
	WaitingReason    string     `json:"waiting_reason,omitempty"`
	ResumeHeadline   string     `json:"resume_headline"`
}

// MissionResume is returned by GET /v1/missions/{id}/resume.
type MissionResume struct {
	Mission           MissionView             `json:"mission"`
	Spec              *SpecSummary            `json:"spec,omitempty"`
	WhereLeftOff      MissionResumeState      `json:"where_left_off"`
	PendingQuestions  []MissionResumeQuestion `json:"pending_questions"`
	AnsweredQuestions []MissionResumeQuestion `json:"answered_questions"`
}

// DecisionEdgeInput is one semantic edge emitted by batch tagging or heuristics.
type DecisionEdgeInput struct {
	TargetID string  `json:"target_id"`
	Relation string  `json:"relation"` // supersedes | depends_on | relates_to | conflicts_with
	Weight   float64 `json:"weight,omitempty"`
	Reason   string  `json:"reason,omitempty"`
}

// DecisionEnrichment is one durable semantic record stored in
// <data>/decision-graph.jsonl and projected into DuckDB/DuckPGQ.
type DecisionEnrichment struct {
	QuestionID      string              `json:"question_id"`
	Project         string              `json:"project"`
	PlanID          string              `json:"plan_id,omitempty"`
	SpecID          string              `json:"spec_id,omitempty"`
	MissionID       string              `json:"mission_id,omitempty"`
	ScoutID         string              `json:"scout_id,omitempty"`
	SourceKind      string              `json:"source_kind,omitempty"` // "question" | "spec_doc" | "mission_log" | "scout_doc"
	SourceTitle     string              `json:"source_title,omitempty"`
	AnswerChoice    string              `json:"answer_choice,omitempty"`
	AnswerLabel     string              `json:"answer_label,omitempty"`
	AnswerWords     string              `json:"answer_words,omitempty"`
	Status          string              `json:"status,omitempty"`
	ContentHash     string              `json:"content_hash,omitempty"`
	Domain          string              `json:"domain"`
	Impact          string              `json:"impact"`
	DecisionKind    string              `json:"decision_kind"`
	ClusterID       string              `json:"cluster_id,omitempty"`
	ClusterLabel    string              `json:"cluster_label,omitempty"`
	ClusterSummary  string              `json:"cluster_summary,omitempty"`
	Components      []string            `json:"components,omitempty"`
	TopicTags       []string            `json:"topic_tags,omitempty"`
	GroupTags       []string            `json:"group_tags,omitempty"`
	BusinessSummary string              `json:"business_summary,omitempty"`
	Edges           []DecisionEdgeInput `json:"edges,omitempty"`
	Mode            string              `json:"mode"` // "llm" | "heuristic"
	ProviderID      string              `json:"provider_id,omitempty"`
	Model           string              `json:"model,omitempty"`
	EnrichedAt      time.Time           `json:"enriched_at"`
}

// KnowledgeCluster groups semantically related decisions inside a scope.
type KnowledgeCluster struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Summary     string   `json:"summary,omitempty"`
	ScopeKind   string   `json:"scope_kind,omitempty"`
	ScopeID     string   `json:"scope_id,omitempty"`
	SpecID      string   `json:"spec_id,omitempty"`
	DecisionIDs []string `json:"decision_ids"`
	Count       int      `json:"count"`
}

// TaxonomyDefinition describes the canonical 4-axis group tag taxonomy.
type TaxonomyDefinition struct {
	Domains    []string `json:"domains"`
	Impacts    []string `json:"impacts"`
	Kinds      []string `json:"kinds"`
	Relations  []string `json:"relations"`
	MaxTopics  int      `json:"max_topics"`
	Components []string `json:"components,omitempty"`
}

// KnowledgeNode is one vertex in the Decision Knowledge Graph.
type KnowledgeNode struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"` // "decision" | "cluster" | "group_tag" | "component" | "spec" | "mission"
	Label           string   `json:"label"`
	Project         string   `json:"project,omitempty"`
	Domain          string   `json:"domain,omitempty"`
	Impact          string   `json:"impact,omitempty"`
	DecisionKind    string   `json:"decision_kind,omitempty"`
	ClusterID       string   `json:"cluster_id,omitempty"`
	ClusterLabel    string   `json:"cluster_label,omitempty"`
	SourceKind      string   `json:"source_kind,omitempty"` // "question" | "spec_doc" | "mission_log" | "scout_doc"
	Status          string   `json:"status,omitempty"`
	PlanID          string   `json:"plan_id,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	MissionID       string   `json:"mission_id,omitempty"`
	ScoutID         string   `json:"scout_id,omitempty"`
	AnswerChoice    string   `json:"answer_choice,omitempty"`
	AnswerLabel     string   `json:"answer_label,omitempty"`
	AnswerWords     string   `json:"answer_words,omitempty"`
	BusinessSummary string   `json:"business_summary,omitempty"`
	GroupTags       []string `json:"group_tags,omitempty"`
	Degree          int      `json:"degree,omitempty"`
	Enriched        bool     `json:"enriched,omitempty"`
	AskedAt         string   `json:"asked_at,omitempty"`
	AnsweredAt      string   `json:"answered_at,omitempty"`
}

// KnowledgeEdge is one directed edge in the Decision Knowledge Graph.
type KnowledgeEdge struct {
	ID       string  `json:"id"`
	Source   string  `json:"source"`
	Target   string  `json:"target"`
	Relation string  `json:"relation"` // IN_CLUSTER | HAS_TAG | AFFECTS | SUPERSEDES | DEPENDS_ON | RELATES_TO | CONFLICTS_WITH | DECIDED_IN_SPEC | DECIDED_IN_MISSION
	Weight   float64 `json:"weight,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Origin   string  `json:"origin,omitempty"` // "llm" | "heuristic" | "structural"
}

// KnowledgeGraphSummary summarizes graph coverage and engine capabilities.
type KnowledgeGraphSummary struct {
	Engine            string `json:"engine"` // "duckpgq" | "duckdb-sql-cte"
	DuckPGQAvailable  bool   `json:"duckpgq_available"`
	DuckPGQError      string `json:"duckpgq_error,omitempty"`
	ScopeKind         string `json:"scope_kind,omitempty"` // "project" | "plan" | "spec" | "mission" | "scout"
	ScopeID           string `json:"scope_id,omitempty"`
	ScopeLabel        string `json:"scope_label,omitempty"`
	SourceFilter      string `json:"source_filter,omitempty"` // "" / "all" | "missions" | "questions" | "spec_docs" | "scout"
	PlanID            string `json:"plan_id,omitempty"`
	SpecID            string `json:"spec_id,omitempty"`
	SpecTitle         string `json:"spec_title,omitempty"`
	MissionID         string `json:"mission_id,omitempty"`
	ScoutID           string `json:"scout_id,omitempty"`
	TotalDecisions    int    `json:"total_decisions"`
	EnrichedDecisions int    `json:"enriched_decisions"`
	PendingDecisions  int    `json:"pending_decisions"`
	ClusterCount      int    `json:"cluster_count"`
	NodeCount         int    `json:"node_count"`
	EdgeCount         int    `json:"edge_count"`
	PropertyGraphName string `json:"property_graph_name"`
}

// KnowledgeGraphResponse is returned by GET /v1/knowledge/graph.
type KnowledgeGraphResponse struct {
	Summary      KnowledgeGraphSummary `json:"summary"`
	Taxonomy     TaxonomyDefinition    `json:"taxonomy"`
	Clusters     []KnowledgeCluster    `json:"clusters"`
	Nodes        []KnowledgeNode       `json:"nodes"`
	Edges        []KnowledgeEdge       `json:"edges"`
	DomainCounts []DecisionCountItem   `json:"domain_counts"`
	ImpactCounts []DecisionCountItem   `json:"impact_counts"`
	KindCounts   []DecisionCountItem   `json:"kind_counts"`
	TagCounts    []DecisionCountItem   `json:"tag_counts"`
	Components   []DecisionCountItem   `json:"components"`
	SamplePGQ    []string              `json:"sample_pgq"`
}

// KnowledgeEnrichRequest is POST /v1/knowledge/enrich.
type KnowledgeEnrichRequest struct {
	Project      string `json:"project,omitempty"`
	ScopeKind    string `json:"scope_kind,omitempty"` // "project" | "plan" | "spec" | "mission" | "scout"
	PlanID       string `json:"plan_id,omitempty"`
	SpecID       string `json:"spec_id,omitempty"`
	MissionID    string `json:"mission_id,omitempty"`
	ScoutID      string `json:"scout_id,omitempty"`
	SourceFilter string `json:"source_filter,omitempty"` // "" / "all" | "missions" | "questions" | "spec_docs" | "scout"
	ProviderID   string `json:"provider_id,omitempty"`
	Model        string `json:"model,omitempty"`
	Mode         string `json:"mode,omitempty"` // "auto" (default) | "llm" | "heuristic"
	Force        bool   `json:"force,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	BatchSize    int    `json:"batch_size,omitempty"`
}

// KnowledgeEnrichResponse is returned by POST /v1/knowledge/enrich.
type KnowledgeEnrichResponse struct {
	Mode             string   `json:"mode"`
	ScopeKind        string   `json:"scope_kind,omitempty"`
	ScopeID          string   `json:"scope_id,omitempty"`
	PlanID           string   `json:"plan_id,omitempty"`
	SpecID           string   `json:"spec_id,omitempty"`
	MissionID        string   `json:"mission_id,omitempty"`
	ScoutID          string   `json:"scout_id,omitempty"`
	SourceFilter     string   `json:"source_filter,omitempty"`
	ProviderID       string   `json:"provider_id,omitempty"`
	Model            string   `json:"model,omitempty"`
	Processed        int      `json:"processed"`
	Skipped          int      `json:"skipped"`
	ClustersCreated  int      `json:"clusters_created"`
	EdgesAdded       int      `json:"edges_added"`
	FallbackUsed     bool     `json:"fallback_used,omitempty"`
	FallbackReason   string   `json:"fallback_reason,omitempty"`
	DuckPGQAvailable bool     `json:"duckpgq_available"`
	EnrichedIDs      []string `json:"enriched_ids,omitempty"`
}

// DuckPGQStatusResponse is returned by POST /v1/knowledge/duckpgq/install.
type DuckPGQStatusResponse struct {
	Available         bool   `json:"available"`
	Engine            string `json:"engine"`
	PropertyGraphName string `json:"property_graph_name"`
	Message           string `json:"message,omitempty"`
}

// BusinessReportRequest is POST /v1/knowledge/report.
type BusinessReportRequest struct {
	Project      string `json:"project,omitempty"`
	ScopeKind    string `json:"scope_kind,omitempty"` // "project" | "plan" | "spec" | "mission" | "scout"
	PlanID       string `json:"plan_id,omitempty"`
	MissionID    string `json:"mission_id,omitempty"`
	SpecID       string `json:"spec_id,omitempty"`
	ScoutID      string `json:"scout_id,omitempty"`
	SourceFilter string `json:"source_filter,omitempty"` // "" / "all" | "missions" | "questions" | "spec_docs" | "scout"
	FromRef      string `json:"from_ref,omitempty"`      // e.g. "HEAD~5", commit SHA, or tag
	ToRef        string `json:"to_ref,omitempty"`        // default "HEAD"
	Since        string `json:"since,omitempty"`         // optional ISO date (YYYY-MM-DD)
	UseLLM       bool   `json:"use_llm,omitempty"`
	ProviderID   string `json:"provider_id,omitempty"`
	Model        string `json:"model,omitempty"`
	Language     string `json:"language,omitempty"` // "pl" (default) | "en"
	SaveToDocs   bool   `json:"save_to_docs,omitempty"`
}

// ReportCommit is one git commit included in the Business Report.
type ReportCommit struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Author  string `json:"author,omitempty"`
	Subject string `json:"subject"`
}

// ReportSpecChange summarizes a spec active or completed in scope.
type ReportSpecChange struct {
	SpecID     string `json:"spec_id"`
	Title      string `json:"title"`
	Column     string `json:"column"`
	Status     string `json:"status"`
	TasksDone  int    `json:"tasks_done"`
	TasksTotal int    `json:"tasks_total"`
}

// ReportChangeSummary summarizes project/code/spec/ADR changes for the report.
type ReportChangeSummary struct {
	FromRef         string             `json:"from_ref,omitempty"`
	ToRef           string             `json:"to_ref,omitempty"`
	CommitCount     int                `json:"commit_count"`
	FilesAdded      int                `json:"files_added"`
	FilesModified   int                `json:"files_modified"`
	FilesDeleted    int                `json:"files_deleted"`
	AddedModules    []string           `json:"added_modules,omitempty"`
	ModifiedModules []string           `json:"modified_modules,omitempty"`
	RemovedModules  []string           `json:"removed_modules,omitempty"`
	AddedADRs       []string           `json:"added_adrs,omitempty"`
	RecentCommits   []ReportCommit     `json:"recent_commits,omitempty"`
	Specs           []ReportSpecChange `json:"specs,omitempty"`
}

// ReportDecisionItem is one business decision rendered in the report.
type ReportDecisionItem struct {
	QuestionID      string   `json:"question_id"`
	Title           string   `json:"title"`
	Domain          string   `json:"domain"`
	Impact          string   `json:"impact"`
	DecisionKind    string   `json:"decision_kind"`
	ClusterID       string   `json:"cluster_id,omitempty"`
	ClusterLabel    string   `json:"cluster_label,omitempty"`
	SourceKind      string   `json:"source_kind,omitempty"`
	Components      []string `json:"components,omitempty"`
	GroupTags       []string `json:"group_tags,omitempty"`
	Choice          string   `json:"choice,omitempty"`
	ChoiceLabel     string   `json:"choice_label,omitempty"`
	OwnerNote       string   `json:"owner_note,omitempty"`
	BusinessSummary string   `json:"business_summary,omitempty"`
	PlanID          string   `json:"plan_id,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	MissionID       string   `json:"mission_id,omitempty"`
	ScoutID         string   `json:"scout_id,omitempty"`
	AnsweredAt      string   `json:"answered_at,omitempty"`
	Relations       []string `json:"relations,omitempty"`
}

// ReportDecisionGroup groups business decisions under one domain axis.
type ReportDecisionGroup struct {
	Domain    string               `json:"domain"`
	Count     int                  `json:"count"`
	Decisions []ReportDecisionItem `json:"decisions"`
}

// BusinessReport is returned by POST /v1/knowledge/report.
type BusinessReport struct {
	ReportID         string                  `json:"report_id,omitempty"`
	Title            string                  `json:"title"`
	Project          string                  `json:"project"`
	ScopeKind        string                  `json:"scope_kind,omitempty"`
	ScopeID          string                  `json:"scope_id,omitempty"`
	PlanID           string                  `json:"plan_id,omitempty"`
	SpecID           string                  `json:"spec_id,omitempty"`
	MissionID        string                  `json:"mission_id,omitempty"`
	ScoutID          string                  `json:"scout_id,omitempty"`
	SourceFilter     string                  `json:"source_filter,omitempty"`
	ScopeLabel       string                  `json:"scope_label"`
	GeneratedAt      time.Time               `json:"generated_at"`
	Language         string                  `json:"language"`
	Engine           string                  `json:"engine"`
	AuthorMode       string                  `json:"author_mode,omitempty"` // "llm" | "deterministic"
	AuthorProvider   string                  `json:"author_provider,omitempty"`
	AuthorModel      string                  `json:"author_model,omitempty"`
	FallbackReason   string                  `json:"fallback_reason,omitempty"`
	ExecutiveSummary string                  `json:"executive_summary"`
	KeyHighlights    []string                `json:"key_highlights,omitempty"`
	Clusters         []KnowledgeCluster      `json:"clusters,omitempty"`
	Changes          ReportChangeSummary     `json:"changes"`
	MermaidBefore    string                  `json:"mermaid_before"`
	MermaidAfter     string                  `json:"mermaid_after"`
	MermaidDelta     string                  `json:"mermaid_delta"`
	MermaidGraph     string                  `json:"mermaid_graph"`
	DecisionGroups   []ReportDecisionGroup   `json:"decision_groups"`
	OpenQuestions    []MissionResumeQuestion `json:"open_questions"`
	SavedPath        string                  `json:"saved_path,omitempty"`
	Markdown         string                  `json:"markdown"`
}

// BusinessReportListResponse is returned by GET /v1/knowledge/reports.
type BusinessReportListResponse struct {
	Reports []BusinessReport `json:"reports"`
}
