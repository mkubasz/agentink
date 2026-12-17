package domain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ReportStore reads and writes expedition Markdown reports under <data>/scouts/<id>/report.md.
type ReportStore struct {
	root string
}

// NewReportStore creates a ReportStore rooted at <dataDir>/scouts.
func NewReportStore(dataDir string) *ReportStore {
	return &ReportStore{root: filepath.Join(dataDir, "scouts")}
}

// Save writes markdown to <root>/<id>/report.md with mode 0600.
func (s *ReportStore) Save(id, markdown string) (string, error) {
	p, err := s.pathFor(id)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(p), dirPerm); err != nil {
		return "", fmt.Errorf("scout: mkdir report dir: %w", err)
	}

	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(markdown), vaultPerm); err != nil {
		return "", fmt.Errorf("scout: write report: %w", err)
	}

	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)

		return "", fmt.Errorf("scout: rename report: %w", err)
	}

	return p, nil
}

// Load reads <root>/<id>/report.md if present.
func (s *ReportStore) Load(id string) (string, bool, error) {
	p, err := s.pathFor(id)
	if err != nil {
		return "", false, err
	}

	raw, err := os.ReadFile(p) //nolint:gosec // validated inside s.root via pathFor
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}

		return "", false, fmt.Errorf("scout: read report: %w", err)
	}

	return string(raw), true, nil
}

func (s *ReportStore) pathFor(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return "", fmt.Errorf("%w: bad expedition id", ErrExpeditionNotFound)
	}

	return filepath.Join(s.root, id, "report.md"), nil
}
