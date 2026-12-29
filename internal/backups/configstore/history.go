package configstore

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/backups/domain"
)

// History is the append-only run history file, one JSON line per run (ADR 0051 decision 4).
type History struct{ path string }

// NewHistory returns the history at path (layout.Instance.BackupHistory()).
func NewHistory(path string) *History { return &History{path: path} }

// Append writes one record, synced, with mode 0600.
func (h *History) Append(rec domain.RunRecord) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("configstore: encode history: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return fmt.Errorf("configstore: %w", err)
	}

	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("configstore: %w", err)
	}

	_, werr := f.Write(append(line, '\n'))

	return errors.Join(werr, f.Sync(), f.Close())
}

// Load reads every record, oldest first. A line that does not decode (a torn last write) is
// skipped and counted, never fatal: the history is a log of what happened, not the data.
func (h *History) Load() (recs []domain.RunRecord, skipped int, err error) {
	raw, err := os.ReadFile(h.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}

	if err != nil {
		return nil, 0, fmt.Errorf("configstore: %w", err)
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)

	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}

		var rec domain.RunRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil || rec.RunID == "" {
			skipped++

			continue
		}

		recs = append(recs, rec)
	}

	return recs, skipped, sc.Err() //nolint:wrapcheck // the scanner's own error
}
