// Package activitylog keeps each mission's activity timeline in its own
// append-only file, <data>/activity/<id>/activity.jsonl, beside the event log
// and never in it (ADR 0016). The key is the mission or expedition id alone,
// checked as a ULID and contained under the activity root.
package activitylog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Errors returned by the store.
var (
	ErrBadID    = errors.New("activitylog: a mission id is a 26-character ULID")
	ErrTooLarge = errors.New("activitylog: record exceeds 1 MiB")
	ErrNotFound = errors.New("activitylog: no activity for this mission")
)

const (
	// MaxRecordBytes bounds one encoded line, as the hub bounds a request body.
	MaxRecordBytes = 1 << 20
	fileName       = "activity.jsonl"
	dirPerm        = 0o700
	filePerm       = 0o600
)

var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// ValidID reports whether id can name an activity file.
func ValidID(id string) bool { return idRe.MatchString(id) }

// Store appends and reads activity files. One mutex per mission serializes
// appends to it; seq is assigned here, from 1, per file.
type Store struct {
	root string

	mu    sync.Mutex
	files map[string]*file
}

type file struct {
	users int // holders and waiters, protected by Store.mu
	mu    sync.Mutex
	last  int64 // last seq written; -1 until read from disk
}

// New returns a store rooted at <dataDir>/activity. Nothing is created until
// the first append.
func New(dataDir string) *Store {
	return &Store{root: filepath.Join(dataDir, "activity"), files: map[string]*file{}}
}

// Root is <data>/activity.
func (s *Store) Root() string { return s.root }

// path returns the file for id, refusing anything that is not a ULID or
// that would resolve outside the root.
func (s *Store) path(id string) (string, error) {
	if !ValidID(id) {
		return "", ErrBadID
	}

	// Join cleans, so a dot-dot id would pass a Rel check made after it:
	// the file's folder must be the id itself, directly under the root.
	p := filepath.Join(s.root, id, fileName)
	if dir := filepath.Dir(p); filepath.Dir(dir) != filepath.Clean(s.root) || filepath.Base(dir) != id {
		return "", ErrBadID
	}

	return p, nil
}

func (s *Store) acquire(id string) *file {
	s.mu.Lock()

	f := s.files[id]
	if f == nil {
		f = &file{last: -1}
		s.files[id] = f
	}

	f.users++
	s.mu.Unlock()
	f.mu.Lock()

	return f
}

func (s *Store) release(id string, f *file) {
	s.mu.Lock()
	f.users--

	// A waiting append must reuse this lock even if Delete removed the file.
	if f.users == 0 && f.last <= 0 {
		delete(s.files, id)
	}

	f.mu.Unlock()
	s.mu.Unlock()
}

// Append assigns the next seq to rec, writes it as one line and syncs the
// file. It returns the record as stored.
func (s *Store) Append(rec api.MissionActivity) (api.MissionActivity, error) {
	p, err := s.path(rec.MissionID)
	if err != nil {
		return api.MissionActivity{}, err
	}

	f := s.acquire(rec.MissionID)
	defer s.release(rec.MissionID, f)

	if f.last < 0 {
		last, err := lastSeq(p)
		if err != nil {
			return api.MissionActivity{}, err
		}

		if err := closeTornLine(p); err != nil {
			return api.MissionActivity{}, err
		}

		f.last = last
	}

	rec.Seq = f.last + 1

	line, err := json.Marshal(rec)
	if err != nil {
		return api.MissionActivity{}, fmt.Errorf("activitylog: marshal: %w", err)
	}

	if len(line) > MaxRecordBytes {
		return api.MissionActivity{}, ErrTooLarge
	}

	if err := appendLine(p, line); err != nil {
		return api.MissionActivity{}, err
	}

	f.last = rec.Seq

	return rec, nil
}

func appendLine(p string, line []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(p), dirPerm); err != nil {
		return fmt.Errorf("activitylog: mkdir: %w", err)
	}

	fh, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, filePerm) //nolint:gosec // p is a ULID path checked under the store root
	if err != nil {
		return fmt.Errorf("activitylog: open: %w", err)
	}

	defer func() {
		if cerr := fh.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("activitylog: close: %w", cerr)
		}
	}()

	if _, err := fh.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("activitylog: write: %w", err)
	}

	if err := fh.Sync(); err != nil {
		return fmt.Errorf("activitylog: sync: %w", err)
	}

	return nil
}

// closeTornLine ends a last line a crash cut short, so the next record
// starts on a line of its own.
func closeTornLine(p string) error {
	b, err := os.ReadFile(p) //nolint:gosec // p is a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) || (err == nil && (len(b) == 0 || b[len(b)-1] == '\n')) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("activitylog: read: %w", err)
	}

	return appendLine(p, nil)
}

// lastSeq reads the seq of the last whole line; a torn last line (a crash
// mid-write) is skipped, as the event log skips one.
func lastSeq(p string) (int64, error) {
	recs, err := readAll(p)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	if len(recs) == 0 {
		return 0, nil
	}

	return recs[len(recs)-1].Seq, nil
}

// Read returns up to limit records with seq > after, and the seq to ask
// after next. A mission with no file is ErrNotFound. It takes no lock: the
// file is append-only, a torn last line (an append in flight) is skipped and
// read whole next time, and a line at or before after is not decoded.
func (s *Store) Read(id string, after int64, limit int) ([]api.MissionActivity, int64, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, 0, err
	}

	fh, err := os.Open(p) //nolint:gosec // p is a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrNotFound
	}

	if err != nil {
		return nil, 0, fmt.Errorf("activitylog: open: %w", err)
	}

	defer fh.Close() //nolint:errcheck // read-only

	out := make([]api.MissionActivity, 0, min(limit, 64))
	next := after

	err = scanLines(fh, func(line []byte) bool {
		if seq, ok := peekSeq(line); ok && seq <= after {
			return true
		}

		var r api.MissionActivity
		if json.Unmarshal(line, &r) != nil || r.Seq <= after {
			return true // a torn line, or one already read
		}

		out = append(out, r)
		next = r.Seq

		return len(out) < limit
	})
	if err != nil {
		return nil, 0, err
	}

	return out, next, nil
}

// seqPrefix is how every stored line starts: Seq is MissionActivity's first
// field and every stored record has one.
var seqPrefix = []byte(`{"seq":`)

// peekSeq reads a line's seq without decoding the rest of it.
func peekSeq(line []byte) (int64, bool) {
	rest, ok := bytes.CutPrefix(line, seqPrefix)
	if !ok {
		return 0, false
	}

	end := bytes.IndexAny(rest, ",}")
	if end <= 0 {
		return 0, false
	}

	n, err := strconv.ParseInt(string(rest[:end]), 10, 64)

	return n, err == nil
}

// scanLines calls fn with each non-empty line until fn returns false.
func scanLines(r io.Reader, fn func([]byte) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), MaxRecordBytes+1)

	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 && !fn(line) {
			return nil
		}
	}

	if err := sc.Err(); err != nil {
		return fmt.Errorf("activitylog: scan: %w", err)
	}

	return nil
}

// All returns every record of id (for state replay).
func (s *Store) All(id string) ([]api.MissionActivity, error) {
	recs, _, err := s.Read(id, 0, int(^uint(0)>>1))

	return recs, err
}

func readAll(p string) ([]api.MissionActivity, error) {
	b, err := os.ReadFile(p) //nolint:gosec // p is a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("activitylog: read: %w", err)
	}

	var out []api.MissionActivity

	err = scanLines(bytes.NewReader(b), func(line []byte) bool {
		var r api.MissionActivity
		if json.Unmarshal(line, &r) == nil { // a torn line from a crash mid-write is skipped
			out = append(out, r)
		}

		return true
	})

	return out, err
}

// Delete removes the mission's activity folder. A mission with none is ErrNotFound.
func (s *Store) Delete(id string) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}

	f := s.acquire(id)
	defer s.release(id, f)

	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		f.last = -1

		return ErrNotFound
	}

	if err := os.RemoveAll(filepath.Dir(p)); err != nil {
		return fmt.Errorf("activitylog: delete: %w", err)
	}

	f.last = 0

	return nil
}

// IDs lists the missions that have an activity file.
func (s *Store) IDs() ([]string, error) {
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("activitylog: list: %w", err)
	}

	out := make([]string, 0, len(entries))

	for _, e := range entries {
		if e.IsDir() && ValidID(e.Name()) {
			out = append(out, e.Name())
		}
	}

	return out, nil
}
