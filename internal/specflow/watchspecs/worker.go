// Package watchspecs polls every registered project's docs/specs (with
// archive/) and docs/plans and rescans a project whose files changed, so a
// spec written by hand or by a tool shows on the board within seconds (INK-8
// R14, D5). It writes nothing and logs no event: the panel is told through
// the notify func (an SSE nudge).
package watchspecs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// DefaultInterval leaves room under D5's five seconds.
const DefaultInterval = 2 * time.Second

// EventSpecsRescanned is the SSE nudge after a rescan.
const EventSpecsRescanned = "SpecsRescanned"

// Projects lists the registered repositories.
type Projects interface {
	List() []api.Project
}

// Scanner rescans one project into the projections.
type Scanner interface {
	ScanProject(ctx context.Context, proj api.Project) error
}

// Locker is the spec store's write lock. The worker holds it around
// ScanProject, never inside it: RefreshSpec holds it already when it scans
// (P9), and the lock is not reentrant.
type Locker interface {
	LockWrite()
	UnlockWrite()
}

// Worker polls and rescans.
type Worker struct {
	projects Projects
	scanner  Scanner
	lock     Locker
	notify   func(project string)
	interval time.Duration
	logger   *slog.Logger

	mu    sync.Mutex
	seen  map[string]string // project -> fingerprint of its spec and plan files
	first bool
}

// New wires the worker; interval <= 0 means DefaultInterval.
func New(projects Projects, scanner Scanner, lock Locker, notify func(string), interval time.Duration, logger *slog.Logger) *Worker {
	if interval <= 0 {
		interval = DefaultInterval
	}

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	if notify == nil {
		notify = func(string) {}
	}

	return &Worker{
		projects: projects, scanner: scanner, lock: lock, notify: notify,
		interval: interval, logger: logger, seen: map[string]string{}, first: true,
	}
}

// Run polls until ctx is done. The first pass only records what is there:
// the hub scanned every project at start.
func (w *Worker) Run(ctx context.Context) {
	w.Poll(ctx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.Poll(ctx)
		}
	}
}

// Poll checks every project once and rescans those whose files changed.
func (w *Worker) Poll(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()

	first := w.first
	w.first = false

	for _, proj := range w.projects.List() {
		if ctx.Err() != nil {
			return
		}

		fp := fingerprint(proj)
		old, known := w.seen[proj.Slug]
		w.seen[proj.Slug] = fp

		if first || (known && old == fp) {
			continue
		}

		w.rescan(ctx, proj)
	}
}

func (w *Worker) rescan(ctx context.Context, proj api.Project) {
	w.lock.LockWrite()
	err := w.scanner.ScanProject(ctx, proj)
	w.lock.UnlockWrite()

	if err != nil {
		w.logger.Warn("watchspecs: rescan failed", "project", proj.Slug, "err", err)

		return
	}

	w.notify(proj.Slug)
}

// fingerprint is the names, sizes and mtimes of the .md files the scanner
// reads; a folder that cannot be read counts as empty.
func fingerprint(proj api.Project) string {
	specs := proj.SpecsDir
	if specs == "" {
		specs = "docs/specs"
	}

	h := sha256.New()

	for _, dir := range []string{specs, path.Join(specs, "archive"), "docs/plans"} {
		entries, err := os.ReadDir(filepath.Join(proj.Path, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
				continue
			}

			info, err := e.Info()
			if err != nil {
				continue
			}

			fmt.Fprintf(h, "%s/%s\x00%d\x00%d\n", dir, e.Name(), info.Size(), info.ModTime().UnixNano())
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}
