package duckindex

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	duckdb "github.com/duckdb/duckdb-go/v2"
	"github.com/duckdb/duckdb-go/v2/mapping"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	decisionGraphName = "decision_graph"
	engineDuckPGQ     = "duckpgq"
	engineSQLCTE      = "duckdb-sql-cte"
)

func probeDuckPGQExtension(ctx context.Context, db *sql.DB) (bool, string) {
	// Never call INSTALL duckpgq on startup (requires network); only load if pre-installed.
	if _, err := db.ExecContext(ctx, "LOAD duckpgq"); err != nil {
		return false, err.Error()
	}

	// DuckDB v2.0+ requires activating the SQL/PGQ grammar extension in a
	// separate statement after LOAD duckpgq. Ignore unrecognized setting errors
	// on older DuckDB builds where grammar activates automatically.
	if _, err := db.ExecContext(ctx, "SET active_grammar_extensions = ['duckpgq']"); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "unrecognized configuration parameter") {
			return false, err.Error()
		}
	}

	return true, ""
}

// execUnprepared executes a DuckDB SQL statement through the C API duckdb_query
// instead of database/sql's prepared-statement path. Workaround for
// cwida/duckpgq-extension#390 where prepared CREATE/DROP PROPERTY GRAPH
// statements on DuckDB 2.0.x corrupt memory or lose the graph name.
func execUnprepared(ctx context.Context, db *sql.DB, query string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	return conn.Raw(func(driverConn any) error {
		dc, ok := driverConn.(driver.Conn)
		if !ok {
			return fmt.Errorf("duckindex: unexpected driver connection %T", driverConn)
		}

		return duckdb.WithNativeConnection(dc, func(native mapping.Connection) error {
			var res mapping.Result

			state := mapping.Query(native, query, &res)
			defer mapping.DestroyResult(&res)

			if state != mapping.StateSuccess {
				msg := mapping.ResultError(&res)
				if msg == "" {
					msg = "duckdb_query failed"
				}

				return errors.New(msg)
			}

			return nil
		})
	})
}

func (idx *Index) ensurePropertyGraphLocked(ctx context.Context) error {
	if !idx.duckpgqAvailable {
		idx.propertyGraphReady = false

		return nil
	}

	if ok, errMsg := probeDuckPGQExtension(ctx, idx.db); !ok {
		idx.duckpgqAvailable = false
		idx.propertyGraphReady = false
		idx.duckpgqErr = errMsg

		return nil
	}

	// Drop and recreate via unprepared duckdb_query (cwida/duckpgq-extension#390)
	// so any updated vertex/edge definitions stay valid without prepared-statement corruption.
	if err := execUnprepared(ctx, idx.db, "DROP PROPERTY GRAPH IF EXISTS "+decisionGraphName); err != nil {
		idx.propertyGraphReady = false
		idx.duckpgqErr = err.Error()

		return err
	}

	const createGraphSQL = `
CREATE PROPERTY GRAPH decision_graph
VERTEX TABLES (
	graph_decisions LABEL Decision,
	cluster_nodes LABEL Cluster,
	group_tag_nodes LABEL GroupTag,
	component_nodes LABEL Component
)
EDGE TABLES (
	decision_edges
		SOURCE KEY (src_id) REFERENCES graph_decisions (question_id)
		DESTINATION KEY (dst_id) REFERENCES graph_decisions (question_id)
		LABEL RELATES,
	decision_clusters
		SOURCE KEY (question_id) REFERENCES graph_decisions (question_id)
		DESTINATION KEY (cluster_id) REFERENCES cluster_nodes (cluster_id)
		LABEL IN_CLUSTER,
	decision_group_tags
		SOURCE KEY (question_id) REFERENCES graph_decisions (question_id)
		DESTINATION KEY (full_tag) REFERENCES group_tag_nodes (full_tag)
		LABEL HAS_TAG,
	decision_components
		SOURCE KEY (question_id) REFERENCES graph_decisions (question_id)
		DESTINATION KEY (component) REFERENCES component_nodes (component)
		LABEL AFFECTS
)`

	if err := execUnprepared(ctx, idx.db, createGraphSQL); err != nil {
		idx.propertyGraphReady = false
		idx.duckpgqErr = err.Error()

		return err
	}

	idx.propertyGraphReady = true
	idx.duckpgqErr = ""

	return nil
}

// InstallDuckPGQ explicitly installs and loads the DuckPGQ community extension
// and creates the decision_graph SQL/PGQ property graph.
func (idx *Index) InstallDuckPGQ(ctx context.Context) (api.DuckPGQStatusResponse, error) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return api.DuckPGQStatusResponse{}, ErrClosed
	}

	if _, err := idx.db.ExecContext(ctx, "FORCE INSTALL duckpgq FROM community"); err != nil {
		idx.duckpgqAvailable = false
		idx.propertyGraphReady = false
		idx.duckpgqErr = err.Error()

		return api.DuckPGQStatusResponse{
			Available:         false,
			Engine:            engineSQLCTE,
			PropertyGraphName: decisionGraphName,
			Message:           fmt.Sprintf("FORCE INSTALL duckpgq FROM community failed: %v", err),
		}, err
	}

	ok, errMsg := probeDuckPGQExtension(ctx, idx.db)
	idx.duckpgqAvailable = ok
	idx.duckpgqErr = errMsg

	if ok {
		if err := idx.ensurePropertyGraphLocked(ctx); err != nil {
			return api.DuckPGQStatusResponse{
				Available:         false,
				Engine:            engineSQLCTE,
				PropertyGraphName: decisionGraphName,
				Message:           fmt.Sprintf("DuckPGQ loaded, but CREATE PROPERTY GRAPH failed: %v", err),
			}, err
		}

		return api.DuckPGQStatusResponse{
			Available:         true,
			Engine:            engineDuckPGQ,
			PropertyGraphName: decisionGraphName,
			Message:           "DuckPGQ community extension installed, loaded, and decision_graph property graph created.",
		}, nil
	}

	return api.DuckPGQStatusResponse{
		Available:         false,
		Engine:            engineSQLCTE,
		PropertyGraphName: decisionGraphName,
		Message:           errMsg,
	}, fmt.Errorf("duckindex: load duckpgq: %s", errMsg)
}

// DuckPGQStatus returns whether SQL/PGQ is active on hub.duckdb.
func (idx *Index) DuckPGQStatus() (bool, string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.duckpgqAvailable && idx.propertyGraphReady {
		return true, ""
	}

	return false, idx.duckpgqErr
}
