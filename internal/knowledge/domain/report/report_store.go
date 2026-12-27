// Package report builds, renders and stores business reports from knowledge
// decisions; it builds on domain, scope and enrich.
package report

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const maxStoredReports = 40

// Store persists generated Business Reports durably in
// <data>/business-reports.jsonl (0600) so generated per-spec reports remain
// immediately visible in the UI across reloads and spec switches.
type Store struct {
	mu      sync.RWMutex
	path    string
	reports []api.BusinessReport
}

// OpenReportStore loads persisted Business Reports from path.
func OpenReportStore(path string) (*Store, error) {
	rs := &Store{
		path:    path,
		reports: make([]api.BusinessReport, 0),
	}

	if err := rs.load(); err != nil {
		return nil, err
	}

	return rs, nil
}

func (s *Store) load() error {
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("knowledge: open report store: %w", err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}

		var r api.BusinessReport
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue
		}

		s.reports = append(s.reports, r)
	}

	if err := sc.Err(); err != nil {
		return fmt.Errorf("knowledge: scan report store: %w", err)
	}

	sortReportsDesc(s.reports)

	return nil
}

// Save stores a newly generated report, replacing any older report for the same
// (project, spec_id, language) scope so the list stays tidy and up to date.
func (s *Store) Save(report api.BusinessReport) error {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	filtered := make([]api.BusinessReport, 0, len(s.reports)+1)
	filtered = append(filtered, report)

	for _, existing := range s.reports {
		if sameReportScope(existing, report) {
			continue
		}

		filtered = append(filtered, existing)
		if len(filtered) >= maxStoredReports {
			break
		}
	}

	sortReportsDesc(filtered)
	s.reports = filtered

	return s.persistLocked()
}

func sameReportScope(a, b api.BusinessReport) bool {
	return a.Project == b.Project &&
		a.ScopeKind == b.ScopeKind &&
		a.ScopeID == b.ScopeID &&
		a.PlanID == b.PlanID &&
		a.SpecID == b.SpecID &&
		a.MissionID == b.MissionID &&
		a.ScoutID == b.ScoutID &&
		a.SourceFilter == b.SourceFilter &&
		a.Language == b.Language
}

// List returns saved reports matching optional project and specID filters,
// newest first.
func (s *Store) List(project, specID string) []api.BusinessReport {
	if s == nil {
		return []api.BusinessReport{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.BusinessReport, 0, len(s.reports))
	for _, r := range s.reports {
		if project != "" && r.Project != project {
			continue
		}

		if specID != "" && r.SpecID != specID {
			continue
		}

		out = append(out, r)
	}

	return out
}

func sortReportsDesc(list []api.BusinessReport) {
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].GeneratedAt.After(list[j].GeneratedAt)
	})
}

func (s *Store) persistLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("knowledge: mkdir report store: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "business-reports-*.tmp")
	if err != nil {
		return fmt.Errorf("knowledge: create temp report store: %w", err)
	}

	tmpPath := tmp.Name()
	ok := false

	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("knowledge: chmod temp report store: %w", err)
	}

	bw := bufio.NewWriter(tmp)

	for _, r := range s.reports {
		line, err := json.Marshal(r)
		if err != nil {
			return fmt.Errorf("knowledge: marshal report: %w", err)
		}

		if _, err := bw.Write(line); err != nil {
			return fmt.Errorf("knowledge: write report: %w", err)
		}

		if err := bw.WriteByte('\n'); err != nil {
			return fmt.Errorf("knowledge: write report newline: %w", err)
		}
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("knowledge: flush report store: %w", err)
	}

	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("knowledge: sync report store: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("knowledge: close report store: %w", err)
	}

	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("knowledge: rename report store: %w", err)
	}

	ok = true

	return nil
}
