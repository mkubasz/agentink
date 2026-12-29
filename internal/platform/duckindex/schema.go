package duckindex

import (
	"slices"
	"strings"
)

const (
	// Shared SQL status sets so operational queries, analytics, and reports
	// stay consistent without duplicating status tuples.
	sqlConfirmedStatuses     = "('confirmed', 'delivered')"
	sqlPendingStatuses       = "('asked', 'rendered', 'published', 'received', 'confirming')"
	sqlActiveMissionStatuses = "('queued', 'launching', 'running')"
	sqlTerminalMissionStates = "('finished', 'failed', 'stopped')"
)

type tableSpec struct {
	name string
	ddl  string
}

// indexTables is the single source of truth for hub.duckdb tables.
// Creation runs in declaration order; drop runs in reverse order.
var indexTables = []tableSpec{
	{
		name: "projects",
		ddl: `CREATE TABLE IF NOT EXISTS projects (
	slug TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	specs_dir TEXT NOT NULL,
	orchestrator TEXT NOT NULL,
	type TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	registered_at TEXT NOT NULL
);`,
	},
	{
		name: "plans",
		ddl: `CREATE TABLE IF NOT EXISTS plans (
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	title TEXT NOT NULL,
	path TEXT NOT NULL,
	health TEXT NOT NULL DEFAULT '',
	plan_hash TEXT NOT NULL DEFAULT '',
	total_count INTEGER NOT NULL,
	done_count INTEGER NOT NULL,
	PRIMARY KEY (project, plan_id)
);`,
	},
	{
		name: "plan_items",
		ddl: `CREATE TABLE IF NOT EXISTS plan_items (
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	ord INTEGER NOT NULL,
	spec_id TEXT NOT NULL,
	title TEXT NOT NULL,
	note TEXT NOT NULL,
	status TEXT NOT NULL,
	step TEXT NOT NULL,
	column_name TEXT NOT NULL,
	terminal BOOLEAN NOT NULL,
	tasks_total INTEGER NOT NULL,
	tasks_done INTEGER NOT NULL,
	PRIMARY KEY (project, plan_id, ord)
);`,
	},
	{
		name: "specs",
		ddl: `CREATE TABLE IF NOT EXISTS specs (
	project TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	title TEXT NOT NULL,
	path TEXT NOT NULL,
	step TEXT NOT NULL,
	status TEXT NOT NULL,
	column_name TEXT NOT NULL,
	level TEXT NOT NULL,
	mode TEXT NOT NULL,
	branch TEXT NOT NULL,
	area TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	summary TEXT NOT NULL,
	updated TEXT NOT NULL,
	spec_hash TEXT NOT NULL,
	tasks_total INTEGER NOT NULL,
	tasks_done INTEGER NOT NULL,
	archived BOOLEAN NOT NULL,
	PRIMARY KEY (project, spec_id)
);`,
	},
	{
		name: "questions",
		ddl: `CREATE TABLE IF NOT EXISTS questions (
	question_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	rev INTEGER NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	options_json TEXT NOT NULL DEFAULT '[]',
	critical BOOLEAN NOT NULL,
	status TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	mission_id TEXT NOT NULL DEFAULT '',
	rex_block TEXT NOT NULL DEFAULT '',
	round_id TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	area TEXT NOT NULL,
	tags_json TEXT NOT NULL,
	answer_choice TEXT NOT NULL DEFAULT '',
	answer_label TEXT NOT NULL DEFAULT '',
	answer_recommended BOOLEAN NOT NULL DEFAULT FALSE,
	answer_words TEXT NOT NULL DEFAULT '',
	answer_actor TEXT NOT NULL DEFAULT '',
	search_text TEXT NOT NULL DEFAULT '',
	asked_at TEXT NOT NULL,
	answered_at TEXT NOT NULL,
	delivery_error TEXT NOT NULL DEFAULT '',
	delivery_failed_at TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		name: "missions",
		ddl: `CREATE TABLE IF NOT EXISTS missions (
	mission_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	spec_id TEXT NOT NULL,
	workflow TEXT NOT NULL,
	stage TEXT NOT NULL,
	profile TEXT NOT NULL,
	model TEXT NOT NULL,
	effort TEXT NOT NULL,
	prompt TEXT NOT NULL,
	runtime_kind TEXT NOT NULL,
	status TEXT NOT NULL,
	idempotency_key TEXT NOT NULL,
	handle_json TEXT NOT NULL,
	exit_code INTEGER,
	reason TEXT NOT NULL,
	skill_items_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	finished_at TEXT NOT NULL,
	activity_state TEXT NOT NULL DEFAULT '',
	activity_tool TEXT NOT NULL DEFAULT '',
	activity_detail TEXT NOT NULL DEFAULT '',
	activity_since TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		name: "events",
		ddl: `CREATE TABLE IF NOT EXISTS events (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	occurred_at TEXT NOT NULL,
	project TEXT NOT NULL,
	subject TEXT NOT NULL,
	rev INTEGER NOT NULL,
	correlation_id TEXT NOT NULL,
	causation_id TEXT NOT NULL
);`,
	},
	{
		name: "decision_enrichments",
		ddl: `CREATE TABLE IF NOT EXISTS decision_enrichments (
	question_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL DEFAULT '',
	spec_id TEXT NOT NULL DEFAULT '',
	mission_id TEXT NOT NULL DEFAULT '',
	scout_id TEXT NOT NULL DEFAULT '',
	source_kind TEXT NOT NULL DEFAULT 'question',
	source_title TEXT NOT NULL DEFAULT '',
	answer_choice TEXT NOT NULL DEFAULT '',
	answer_label TEXT NOT NULL DEFAULT '',
	answer_words TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	content_hash TEXT NOT NULL DEFAULT '',
	domain TEXT NOT NULL,
	impact TEXT NOT NULL,
	decision_kind TEXT NOT NULL,
	cluster_id TEXT NOT NULL DEFAULT '',
	cluster_label TEXT NOT NULL DEFAULT '',
	cluster_summary TEXT NOT NULL DEFAULT '',
	topic_tags_json TEXT NOT NULL DEFAULT '[]',
	group_tags_json TEXT NOT NULL DEFAULT '[]',
	business_summary TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'heuristic',
	provider_id TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	enriched_at TEXT NOT NULL
);`,
	},
	{
		name: "graph_decisions",
		ddl: `CREATE TABLE IF NOT EXISTS graph_decisions (
	question_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	plan_id TEXT NOT NULL DEFAULT '',
	spec_id TEXT NOT NULL DEFAULT '',
	mission_id TEXT NOT NULL DEFAULT '',
	scout_id TEXT NOT NULL DEFAULT '',
	source_kind TEXT NOT NULL DEFAULT 'question',
	title TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	answer_choice TEXT NOT NULL DEFAULT '',
	answer_label TEXT NOT NULL DEFAULT '',
	answer_words TEXT NOT NULL DEFAULT '',
	asked_at TEXT NOT NULL DEFAULT '',
	answered_at TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		name: "cluster_nodes",
		ddl: `CREATE TABLE IF NOT EXISTS cluster_nodes (
	cluster_id TEXT PRIMARY KEY,
	project TEXT NOT NULL DEFAULT '',
	spec_id TEXT NOT NULL DEFAULT '',
	label TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		name: "decision_clusters",
		ddl: `CREATE TABLE IF NOT EXISTS decision_clusters (
	question_id TEXT NOT NULL,
	project TEXT NOT NULL,
	spec_id TEXT NOT NULL DEFAULT '',
	cluster_id TEXT NOT NULL,
	PRIMARY KEY (question_id, cluster_id)
);`,
	},
	{
		name: "group_tag_nodes",
		ddl: `CREATE TABLE IF NOT EXISTS group_tag_nodes (
	full_tag TEXT PRIMARY KEY,
	axis TEXT NOT NULL,
	tag_value TEXT NOT NULL
);`,
	},
	{
		name: "decision_group_tags",
		ddl: `CREATE TABLE IF NOT EXISTS decision_group_tags (
	question_id TEXT NOT NULL,
	project TEXT NOT NULL,
	full_tag TEXT NOT NULL,
	axis TEXT NOT NULL,
	tag_value TEXT NOT NULL,
	PRIMARY KEY (question_id, full_tag)
);`,
	},
	{
		name: "component_nodes",
		ddl: `CREATE TABLE IF NOT EXISTS component_nodes (
	component TEXT PRIMARY KEY
);`,
	},
	{
		name: "decision_components",
		ddl: `CREATE TABLE IF NOT EXISTS decision_components (
	question_id TEXT NOT NULL,
	project TEXT NOT NULL,
	component TEXT NOT NULL,
	PRIMARY KEY (question_id, component)
);`,
	},
	{
		name: "decision_edges",
		ddl: `CREATE TABLE IF NOT EXISTS decision_edges (
	edge_id TEXT PRIMARY KEY,
	project TEXT NOT NULL,
	src_id TEXT NOT NULL,
	dst_id TEXT NOT NULL,
	relation TEXT NOT NULL,
	weight DOUBLE NOT NULL DEFAULT 1.0,
	reason TEXT NOT NULL DEFAULT '',
	origin TEXT NOT NULL DEFAULT 'heuristic'
);`,
	},
}

// graphResetStatements lists the static DELETE statements run on SyncEnrichments.
var graphResetStatements = []string{
	"DELETE FROM decision_edges",
	"DELETE FROM decision_clusters",
	"DELETE FROM cluster_nodes",
	"DELETE FROM decision_components",
	"DELETE FROM component_nodes",
	"DELETE FROM decision_group_tags",
	"DELETE FROM group_tag_nodes",
	"DELETE FROM decision_enrichments",
}

func buildSchemaSQL() string {
	parts := make([]string, 0, len(indexTables))
	for _, t := range indexTables {
		parts = append(parts, t.ddl)
	}

	return strings.Join(parts, "\n\n")
}

func dropTableStatements() []string {
	stmts := make([]string, 0, len(indexTables))
	for _, t := range slices.Backward(indexTables) {
		stmts = append(stmts, "DROP TABLE IF EXISTS "+t.name)
	}

	return stmts
}

// SchemaSQL is the DDL of a clean index, the text a backup stores as schema.sql.
func SchemaSQL() string { return buildSchemaSQL() }

// IndexTableNames lists the tables of the index in creation order.
func IndexTableNames() []string {
	names := make([]string, 0, len(indexTables))
	for _, t := range indexTables {
		names = append(names, t.name)
	}

	return names
}
