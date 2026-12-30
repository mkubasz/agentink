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
	"slices"
	"strconv"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// Errors returned by the store.
var (
	ErrBadID    = errors.New("activitylog: a mission id is a 26-character ULID")
	ErrTooLarge = errors.New("activitylog: record exceeds 1 MiB")
	ErrNotFound = errors.New("activitylog: no activity for this mission")
	// ErrBegunAgain tells a reader that what it has read was deleted since.
	ErrBegunAgain = errors.New("activitylog: the activity was deleted and begun again")
)

const (
	// MaxRecordBytes bounds one encoded line, as the hub bounds a request body.
	MaxRecordBytes    = 1 << 20
	reverseChunkBytes = 64 << 10
	fileName          = "activity.jsonl"
	dirPerm           = 0o700
	filePerm          = 0o600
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
	lives map[string]int // how many times each mission was deleted; outlives its entry in files
}

type file struct {
	users int // holders and waiters, protected by Store.mu
	mu    sync.Mutex
	last  int64 // last seq written; -1 until read from disk
}

// New returns a store rooted at <dataDir>/activity. Nothing is created until
// the first append.
func New(dataDir string) *Store {
	return &Store{root: filepath.Join(dataDir, "activity"), files: map[string]*file{}, lives: map[string]int{}}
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

// ReadTail returns up to limit newest records in ascending seq order and
// reports whether an older valid record exists earlier in the file. It takes
// no lock: the file is append-only and torn trailing lines are skipped.
func (s *Store) ReadTail(id string, limit int) ([]api.MissionActivity, bool, error) {
	return s.readReverse(id, false, 0, limit)
}

// ReadBefore returns up to limit records with seq < before in ascending seq
// order and reports whether an older valid record exists earlier in the file.
// It takes no lock: the file is append-only and torn trailing lines are skipped.
func (s *Store) ReadBefore(id string, before int64, limit int) ([]api.MissionActivity, bool, error) {
	return s.readReverse(id, true, before, limit)
}

func (s *Store) readReverse(id string, hasBefore bool, before int64, limit int) ([]api.MissionActivity, bool, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, false, err
	}

	fh, err := os.Open(p) //nolint:gosec // p is a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, ErrNotFound
	}

	if err != nil {
		return nil, false, fmt.Errorf("activitylog: open: %w", err)
	}

	defer fh.Close() //nolint:errcheck // read-only

	info, err := fh.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("activitylog: stat: %w", err)
	}

	if info.Size() == 0 || limit <= 0 || (hasBefore && before <= 1) {
		return []api.MissionActivity{}, false, nil
	}

	rev := make([]api.MissionActivity, 0, min(limit, 64))
	hasMore := false

	err = scanReverseLines(fh, info.Size(), func(line []byte) bool {
		if len(rev) == limit {
			if _, ok := parseRecordBefore(line, true, rev[len(rev)-1].Seq); ok {
				hasMore = true

				return false
			}

			return true
		}

		if r, ok := parseRecordBefore(line, hasBefore, before); ok {
			rev = append(rev, r)
		}

		return true
	})
	if err != nil {
		return nil, false, err
	}

	slices.Reverse(rev)

	return rev, hasMore, nil
}

func parseRecordBefore(line []byte, hasBefore bool, before int64) (api.MissionActivity, bool) {
	if hasBefore {
		if seq, ok := peekSeq(line); ok && seq >= before {
			return api.MissionActivity{}, false
		}
	}

	var r api.MissionActivity
	if json.Unmarshal(line, &r) != nil || r.Seq <= 0 {
		return api.MissionActivity{}, false
	}

	if hasBefore && r.Seq >= before {
		return api.MissionActivity{}, false
	}

	return r, true
}

type reverseScanner struct {
	carry     [][]byte
	carryLen  int
	oversized bool
}

func (rs *reverseScanner) reset() {
	rs.carry = rs.carry[:0]
	rs.carryLen = 0
	rs.oversized = false
}

func (rs *reverseScanner) pushLeft(seg []byte) {
	if rs.oversized || len(seg) == 0 {
		return
	}

	if rs.carryLen+len(seg) > MaxRecordBytes+1 {
		rs.carry = rs.carry[:0]
		rs.carryLen = 0
		rs.oversized = true

		return
	}

	cp := make([]byte, len(seg))
	copy(cp, seg)
	rs.carry = append(rs.carry, cp)
	rs.carryLen += len(cp)
}

func (rs *reverseScanner) finishLine(seg []byte) []byte {
	if rs.oversized {
		rs.reset()

		return nil
	}

	if len(rs.carry) == 0 {
		line := bytes.TrimSpace(seg)
		if len(line) == 0 || len(line) > MaxRecordBytes {
			return nil
		}

		return line
	}

	if len(seg)+rs.carryLen > MaxRecordBytes+1 {
		rs.reset()

		return nil
	}

	line := make([]byte, 0, len(seg)+rs.carryLen)
	line = append(line, seg...)

	for i := len(rs.carry) - 1; i >= 0; i-- {
		line = append(line, rs.carry[i]...)
	}

	rs.reset()

	line = bytes.TrimSpace(line)
	if len(line) == 0 || len(line) > MaxRecordBytes {
		return nil
	}

	return line
}

// scanReverseLines reads fixed-size chunks backwards from size to 0 using
// ReadAt and calls fn with each non-empty trimmed line (newest first) until
// fn returns false or the start of the file is reached.
func scanReverseLines(fh *os.File, size int64, fn func([]byte) bool) error {
	var rs reverseScanner

	buf := make([]byte, reverseChunkBytes)
	offset := size

	for offset > 0 {
		chunkSize := min(offset, int64(len(buf)))
		offset -= chunkSize

		n, err := fh.ReadAt(buf[:chunkSize], offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("activitylog: read: %w", err)
		}

		chunk := buf[:n]
		for end := len(chunk); end > 0; {
			nl := bytes.LastIndexByte(chunk[:end], '\n')
			if nl < 0 {
				rs.pushLeft(chunk[:end])

				break
			}

			if line := rs.finishLine(chunk[nl+1 : end]); len(line) > 0 && !fn(line) {
				return nil
			}

			end = nl
		}
	}

	if line := rs.finishLine(nil); len(line) > 0 {
		fn(line)
	}

	return nil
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

// life says how many times the activity of id was deleted.
func (s *Store) life(id string) int {
	f := s.acquire(id) // waits for a delete in flight
	defer s.release(id, f)

	return s.lifeOf(id)
}

// lifeOf is life for a caller that already holds the file.
func (s *Store) lifeOf(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.lives[id]
}

// Mark is how far a reader has followed a mission's activity; the zero Mark is
// its beginning.
type Mark struct {
	offset int64
	life   int
}

// Follow calls fn with each whole record of id after the mark, and returns the
// mark to go on from. When the activity was deleted since and begun again it reads
// nothing: the answer is ErrBegunAgain, with the mark of the new beginning.
func (s *Store) Follow(id string, from Mark, fn func(api.MissionActivity)) (Mark, error) {
	p, err := s.path(id)
	if err != nil {
		return from, err
	}

	life := s.life(id) // before the file is opened: a delete in between must show

	fh, err := os.Open(p) //nolint:gosec // p is a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) {
		return Mark{life: life}, ErrNotFound
	}

	if err != nil {
		return from, fmt.Errorf("activitylog: open: %w", err)
	}

	defer fh.Close() //nolint:errcheck // read-only

	info, err := fh.Stat()
	if err != nil {
		return from, fmt.Errorf("activitylog: stat: %w", err)
	}

	if from.offset > 0 && (from.life != life || info.Size() < from.offset) {
		return Mark{life: life}, ErrBegunAgain
	}

	if _, err := fh.Seek(from.offset, io.SeekStart); err != nil {
		return from, fmt.Errorf("activitylog: seek: %w", err)
	}

	mark := Mark{offset: from.offset, life: life}

	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 0, 64<<10), MaxRecordBytes+1)
	sc.Split(func(data []byte, _ bool) (int, []byte, error) {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			return 0, nil, nil // more to read, or an append in flight
		}

		mark.offset += int64(end) + 1

		return end + 1, data[:end], nil
	})

	for sc.Scan() {
		var r api.MissionActivity
		if json.Unmarshal(sc.Bytes(), &r) == nil { // a line cut by a crash is skipped
			fn(r)
		}
	}

	if err := sc.Err(); err != nil {
		return mark, fmt.Errorf("activitylog: scan: %w", err)
	}

	return mark, nil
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

// SaveBeside writes v as the JSON file name in the folder of id's activity, and
// LoadBeside reads it into v; ErrNotFound means there is none. Delete removes it
// with the activity: since is the mark of the load that v came from, and with a
// delete in between nothing is written and the answer is ErrBegunAgain.
func (s *Store) SaveBeside(id, name string, v any, since Mark) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}

	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("activitylog: marshal %s: %w", name, err)
	}

	f := s.acquire(id)
	defer s.release(id, f)

	if s.lifeOf(id) != since.life {
		return ErrBegunAgain
	}

	if err := atomicfile.Write(filepath.Join(filepath.Dir(p), name), raw); err != nil {
		return fmt.Errorf("activitylog: write %s: %w", name, err)
	}

	return nil
}

// LoadBeside reads what SaveBeside wrote. Its mark is for the next save.
func (s *Store) LoadBeside(id, name string, v any) (Mark, error) {
	p, err := s.path(id)
	if err != nil {
		return Mark{}, err
	}

	now := Mark{life: s.life(id)} // before the file: a delete in between is then noticed by the save

	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), name)) //nolint:gosec // a fixed name beside a ULID path checked under the store root
	if errors.Is(err, fs.ErrNotExist) {
		return now, ErrNotFound
	}

	if err != nil {
		return now, fmt.Errorf("activitylog: read %s: %w", name, err)
	}

	if err := json.Unmarshal(raw, v); err != nil {
		return now, fmt.Errorf("activitylog: parse %s: %w", name, err)
	}

	return now, nil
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

	s.mu.Lock()
	s.lives[id]++
	s.mu.Unlock()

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
