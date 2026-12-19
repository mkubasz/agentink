package domain

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Store persists DecisionEnrichment records durably in <data>/decision-graph.jsonl
// (mode 0600) so disposable hub.duckdb rebuilds cleanly on every startup.
type Store struct {
	mu    sync.RWMutex
	path  string
	items map[string]api.DecisionEnrichment
}

// OpenStore opens or initializes the durable decision-graph JSONL store.
func OpenStore(path string) (*Store, error) {
	s := &Store{
		path:  path,
		items: make(map[string]api.DecisionEnrichment),
	}

	if err := s.load(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *Store) load() error {
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("knowledge: open store: %w", err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}

		var item api.DecisionEnrichment
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			continue // skip corrupt tail lines rather than breaking startup
		}

		if strings.TrimSpace(item.QuestionID) != "" {
			s.items[item.QuestionID] = item
		}
	}

	if err := sc.Err(); err != nil {
		return fmt.Errorf("knowledge: scan store: %w", err)
	}

	return nil
}

// Get returns the stored enrichment for questionID, if present.
func (s *Store) Get(questionID string) (api.DecisionEnrichment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	it, ok := s.items[questionID]

	return it, ok
}

// All returns all stored enrichments sorted deterministically by question_id.
func (s *Store) All() []api.DecisionEnrichment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.DecisionEnrichment, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, it)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].QuestionID < out[j].QuestionID
	})

	return out
}

// UpsertBatch saves updated enrichments atomically to decision-graph.jsonl.
func (s *Store) UpsertBatch(items []api.DecisionEnrichment) error {
	if len(items) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, it := range items {
		if strings.TrimSpace(it.QuestionID) != "" {
			s.items[it.QuestionID] = it
		}
	}

	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("knowledge: mkdir: %w", err)
	}

	ordered := s.orderedItemsLocked()

	tmp, err := os.CreateTemp(dir, "decision-graph-*.tmp")
	if err != nil {
		return fmt.Errorf("knowledge: create temp: %w", err)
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
		return fmt.Errorf("knowledge: chmod temp: %w", err)
	}

	if err := writeEnrichmentLines(tmp, ordered); err != nil {
		return err
	}

	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("knowledge: sync temp: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("knowledge: close temp: %w", err)
	}

	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("knowledge: rename store: %w", err)
	}

	ok = true

	return nil
}

// orderedItemsLocked returns the stored enrichments sorted by question ID.
func (s *Store) orderedItemsLocked() []api.DecisionEnrichment {
	ordered := make([]api.DecisionEnrichment, 0, len(s.items))
	for _, it := range s.items {
		ordered = append(ordered, it)
	}

	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].QuestionID < ordered[j].QuestionID
	})

	return ordered
}

// writeEnrichmentLines writes one JSON line per enrichment and flushes them.
func writeEnrichmentLines(w io.Writer, ordered []api.DecisionEnrichment) error {
	bw := bufio.NewWriter(w)

	for _, it := range ordered {
		line, err := json.Marshal(it)
		if err != nil {
			return fmt.Errorf("knowledge: marshal enrichment %s: %w", it.QuestionID, err)
		}

		if _, err := bw.Write(line); err != nil {
			return fmt.Errorf("knowledge: write temp: %w", err)
		}

		if err := bw.WriteByte('\n'); err != nil {
			return fmt.Errorf("knowledge: write newline: %w", err)
		}
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("knowledge: flush temp: %w", err)
	}

	return nil
}
