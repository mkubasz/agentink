// Package duckindex maintains agentinkd's disposable materialized DuckDB index
// (<data>/hub.duckdb, mode 0600) on top of events.jsonl and repo markdown files
// (ADR 0012).
package duckindex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"

	// Register the in-process DuckDB database/sql driver.
	_ "github.com/duckdb/duckdb-go/v2"
)

// ErrClosed is returned when a method is called after Close.
var ErrClosed = errors.New("duckindex: index closed")

// fixedRFC3339Nano pads fractional seconds to 9 digits so lexicographical SQL
// ORDER BY matches exact time.Time chronological ordering across sub-second events.
const fixedRFC3339Nano = "2006-01-02T15:04:05.000000000Z"

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Index wraps agentinkd's single-writer disposable DuckDB index.
type Index struct {
	mu                  sync.Mutex
	db                  *sql.DB
	path                string
	logger              *slog.Logger
	closed              bool
	ftsAvailable        bool
	ftsDirty            bool
	duckpgqAvailable    bool
	duckpgqErr          string
	propertyGraphReady  bool
	graphDecisionsDirty bool
}

// Open opens or recreates the disposable DuckDB index at dbPath, ensures mode
// 0600, creates tables, and truncates existing rows so startup replay and
// workspace scanning reconcile cleanly without duplicates or ghost rows.
func Open(ctx context.Context, dbPath string, logger *slog.Logger) (*Index, error) {
	return OpenWith(ctx, dbPath, logger, Limits{})
}

// Limits bound what one open DuckDB instance may use. DuckDB defaults to most of the RAM and
// every core per instance, so a hub that opens one index per profile sets them (INK-69 H3).
// The zero value leaves DuckDB's defaults.
type Limits struct {
	// MemoryLimit is a DuckDB memory size such as "512MB" or "1GiB"; empty keeps the default.
	MemoryLimit string
	// Threads is the number of worker threads; zero keeps the default.
	Threads int
}

var memorySize = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?\s?(B|KB|MB|GB|TB|KiB|MiB|GiB|TiB)$`)

// ValidMemoryLimit reports whether s is a size DuckDB accepts for memory_limit (a number and a
// unit). The value goes into a SET statement, which takes no parameters, so only this shape is allowed.
func ValidMemoryLimit(s string) bool { return memorySize.MatchString(s) }

// OpenWith is Open with resource limits applied to the instance.
func OpenWith(ctx context.Context, dbPath string, logger *slog.Logger, limits Limits) (*Index, error) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("duckindex: mkdir: %w", err)
	}

	db, err := openAndInit(ctx, dbPath, limits)
	if err != nil {
		logger.Warn("duckindex: recreating corrupt or unreadable index", "path", dbPath, "err", err)
		removeDBFiles(dbPath)

		db, err = openAndInit(ctx, dbPath, limits)
		if err != nil {
			return nil, fmt.Errorf("duckindex: open after rebuild: %w", err)
		}
	}

	if err := os.Chmod(dbPath, 0o600); err != nil {
		_ = db.Close()

		return nil, fmt.Errorf("duckindex: chmod: %w", err)
	}

	ftsOK := probeFTSExtension(ctx, db)
	pgqOK, pgqErr := probeDuckPGQExtension(ctx, db)

	idx := &Index{
		db:                  db,
		path:                dbPath,
		logger:              logger,
		ftsAvailable:        ftsOK,
		ftsDirty:            ftsOK,
		duckpgqAvailable:    pgqOK,
		duckpgqErr:          pgqErr,
		graphDecisionsDirty: true,
	}
	if pgqOK {
		_ = idx.ensurePropertyGraphLocked(ctx)
	}

	return idx, nil
}

func probeFTSExtension(ctx context.Context, db *sql.DB) bool {
	// Never call INSTALL fts (requires network); only load if pre-installed locally.
	_, err := db.ExecContext(ctx, "LOAD fts")

	return err == nil
}

func openAndInit(ctx context.Context, dbPath string, limits Limits) (*sql.DB, error) {
	db, err := sql.Open("duckdb", dbPath)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()

		return nil, err
	}

	if err := applyLimits(ctx, db, limits); err != nil {
		_ = db.Close()

		return nil, err
	}

	// hub.duckdb is a disposable materialized index rebuilt on every startup
	// (REQ-3.1): drop and recreate tables so schema changes never stall on an
	// older hub.duckdb left on disk. Ignore property-graph DROP errors when
	// duckpgq is not loaded yet; run unprepared to avoid cwida/duckpgq-extension#390.
	_ = execUnprepared(ctx, db, "DROP PROPERTY GRAPH IF EXISTS "+decisionGraphName)

	for _, stmt := range dropTableStatements() {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			_ = db.Close()

			return nil, err
		}
	}

	if _, err := db.ExecContext(ctx, buildSchemaSQL()); err != nil {
		_ = db.Close()

		return nil, err
	}

	return db, nil
}

func applyLimits(ctx context.Context, db *sql.DB, limits Limits) error {
	if limits.MemoryLimit != "" {
		if !ValidMemoryLimit(limits.MemoryLimit) {
			return fmt.Errorf("duckindex: invalid memory limit %q", limits.MemoryLimit)
		}

		if _, err := db.ExecContext(ctx, "SET memory_limit='"+limits.MemoryLimit+"'"); err != nil {
			return fmt.Errorf("duckindex: set memory limit: %w", err)
		}
	}

	if limits.Threads > 0 {
		if _, err := db.ExecContext(ctx, "SET threads="+strconv.Itoa(limits.Threads)); err != nil {
			return fmt.Errorf("duckindex: set threads: %w", err)
		}
	}

	return nil
}

func removeDBFiles(dbPath string) {
	_ = os.Remove(dbPath)
	_ = os.Remove(dbPath + ".wal")
	_ = os.Remove(dbPath + ".tmp")
}

// Setting reads one DuckDB setting of this instance (memory_limit, threads): the proof that
// the limits of OpenWith took effect.
func (idx *Index) Setting(ctx context.Context, name string) (string, error) {
	if !settingName.MatchString(name) {
		return "", fmt.Errorf("duckindex: invalid setting name %q", name)
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return "", ErrClosed
	}

	var v string
	if err := idx.db.QueryRowContext(ctx, "SELECT CAST(current_setting('"+name+"') AS VARCHAR)").Scan(&v); err != nil {
		return "", fmt.Errorf("duckindex: read setting %s: %w", name, err)
	}

	return v, nil
}

var settingName = regexp.MustCompile(`^[a-z_]{1,40}$`)

// Ping verifies the DuckDB handle is still open and responsive for readiness probes.
func (idx *Index) Ping(ctx context.Context) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	return idx.db.PingContext(ctx)
}

// Close synchronously closes the DuckDB handle, releasing its file lock.
func (idx *Index) Close() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return nil
	}

	idx.closed = true

	return idx.db.Close()
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}

	return in
}

// WithDB runs fn with the index's handle while holding the index's mutex, so nothing else uses the
// single-writer connection meanwhile. It is the hook for the packages that read or export the
// index (internal/platform/duckindex/indexbackup); fn must not keep the handle.
func (idx *Index) WithDB(ctx context.Context, fn func(ctx context.Context, db *sql.DB) error) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if idx.closed {
		return ErrClosed
	}

	return fn(ctx, idx.db)
}
