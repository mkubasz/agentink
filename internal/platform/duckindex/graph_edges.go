package duckindex

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

type graphEdgeSet struct {
	cluster []api.KnowledgeEdge
	tag     []api.KnowledgeEdge
	comp    []api.KnowledgeEdge
	rel     []api.KnowledgeEdge
}

// graphEdgeReader encapsulates how decision graph edges are fetched from DuckDB
// (either via DuckPGQ GRAPH_TABLE or standard SQL fallback).
type graphEdgeReader interface {
	readEdges(ctx context.Context, db *sql.DB, project string) (graphEdgeSet, error)
}

type edgeQuerySpec struct {
	clusterSQL string
	tagSQL     string
	compSQL    string
	relSQL     string
	origin     string
	hasProjCol bool
}

var pgqEdgeReader graphEdgeReader = &querySpecEdgeReader{
	spec: edgeQuerySpec{
		clusterSQL: `FROM GRAPH_TABLE (decision_graph
	MATCH (d:Decision)-[e:IN_CLUSTER]->(c:Cluster)
	COLUMNS (d.question_id AS src_id, d.project AS proj, c.cluster_id AS cid)
)
WHERE ? = '' OR proj = ?`,
		tagSQL: `FROM GRAPH_TABLE (decision_graph
	MATCH (d:Decision)-[e:HAS_TAG]->(t:GroupTag)
	COLUMNS (d.question_id AS src_id, d.project AS proj, t.full_tag AS tag)
)
WHERE ? = '' OR proj = ?`,
		compSQL: `FROM GRAPH_TABLE (decision_graph
	MATCH (d:Decision)-[e:AFFECTS]->(c:Component)
	COLUMNS (d.question_id AS src_id, d.project AS proj, c.component AS comp)
)
WHERE ? = '' OR proj = ?`,
		relSQL: `FROM GRAPH_TABLE (decision_graph
	MATCH (a:Decision)-[r:RELATES]->(b:Decision)
	COLUMNS (r.edge_id AS edge_id, a.project AS proj, a.question_id AS src_id, b.question_id AS dst_id, r.relation AS relation, r.weight AS weight, r.reason AS reason, r.origin AS origin)
)
WHERE ? = '' OR proj = ?`,
		origin:     engineDuckPGQ,
		hasProjCol: true,
	},
}

var sqlEdgeReader graphEdgeReader = &querySpecEdgeReader{
	spec: edgeQuerySpec{
		clusterSQL: `SELECT question_id, cluster_id FROM decision_clusters WHERE ? = '' OR project = ?`,
		tagSQL:     `SELECT question_id, full_tag FROM decision_group_tags WHERE ? = '' OR project = ?`,
		compSQL:    `SELECT question_id, component FROM decision_components WHERE ? = '' OR project = ?`,
		relSQL:     `SELECT edge_id, src_id, dst_id, relation, weight, reason, origin FROM decision_edges WHERE ? = '' OR project = ?`,
		origin:     "structural",
		hasProjCol: false,
	},
}

type querySpecEdgeReader struct {
	spec edgeQuerySpec
}

func (r *querySpecEdgeReader) readEdges(ctx context.Context, db *sql.DB, project string) (graphEdgeSet, error) {
	var (
		out graphEdgeSet
		err error
	)

	out.cluster, err = scanSimpleEdges(ctx, db, r.spec.clusterSQL, project, "IN_CLUSTER", r.spec.origin, r.spec.hasProjCol)
	if err != nil {
		return graphEdgeSet{}, fmt.Errorf("duckindex: query cluster edges: %w", err)
	}

	out.tag, err = scanSimpleEdges(ctx, db, r.spec.tagSQL, project, "HAS_TAG", r.spec.origin, r.spec.hasProjCol)
	if err != nil {
		return graphEdgeSet{}, fmt.Errorf("duckindex: query tag edges: %w", err)
	}

	out.comp, err = scanSimpleEdges(ctx, db, r.spec.compSQL, project, "AFFECTS", r.spec.origin, r.spec.hasProjCol)
	if err != nil {
		return graphEdgeSet{}, fmt.Errorf("duckindex: query component edges: %w", err)
	}

	out.rel, err = scanRelEdges(ctx, db, r.spec.relSQL, project, r.spec.hasProjCol)
	if err != nil {
		return graphEdgeSet{}, fmt.Errorf("duckindex: query decision edges: %w", err)
	}

	return out, nil
}

func scanSimpleEdges(ctx context.Context, db *sql.DB, query, project, relation, origin string, hasProjCol bool) ([]api.KnowledgeEdge, error) {
	rows, err := db.QueryContext(ctx, query, project, project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []api.KnowledgeEdge

	for rows.Next() {
		var src, proj, dst string

		if hasProjCol {
			err = rows.Scan(&src, &proj, &dst)
		} else {
			err = rows.Scan(&src, &dst)
		}

		if err != nil {
			return nil, err
		}

		out = append(out, api.KnowledgeEdge{
			ID:       src + ":" + relation + ":" + dst,
			Source:   src,
			Target:   dst,
			Relation: relation,
			Weight:   1,
			Origin:   origin,
		})
	}

	return out, rows.Err()
}

func scanRelEdges(ctx context.Context, db *sql.DB, query, project string, hasProjCol bool) ([]api.KnowledgeEdge, error) {
	rows, err := db.QueryContext(ctx, query, project, project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []api.KnowledgeEdge

	for rows.Next() {
		var (
			e    api.KnowledgeEdge
			proj string
		)

		if hasProjCol {
			err = rows.Scan(&e.ID, &proj, &e.Source, &e.Target, &e.Relation, &e.Weight, &e.Reason, &e.Origin)
		} else {
			err = rows.Scan(&e.ID, &e.Source, &e.Target, &e.Relation, &e.Weight, &e.Reason, &e.Origin)
		}

		if err != nil {
			return nil, err
		}

		e.Relation = strings.ToUpper(e.Relation)
		out = append(out, e)
	}

	return out, rows.Err()
}

func (idx *Index) queryGraphEdgesLocked(ctx context.Context, usePGQ bool, project string) (graphEdgeSet, error) {
	if usePGQ {
		edges, err := pgqEdgeReader.readEdges(ctx, idx.db, project)
		if err == nil {
			return edges, nil
		}

		idx.logger.Warn("duckindex: DuckPGQ GRAPH_TABLE query failed, falling back to SQL CTE", "err", err)
	}

	return sqlEdgeReader.readEdges(ctx, idx.db, project)
}
