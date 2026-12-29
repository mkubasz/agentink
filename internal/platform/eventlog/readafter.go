package eventlog

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrAnchorNotFound is returned by ReadAfter when the anchor id is not in the log: the log was
// restored, rotated or truncated since the reader saved it. The caller decides what that means
// (a consumer with idempotent writes rescans the project from its start).
var ErrAnchorNotFound = errors.New("eventlog: anchor not found")

// Anchor is where a consumer stopped in one project: the id of the last event it consumed, and
// an optional byte offset just after that event's line. The id is the truth; the offset is a hint
// that ReadAfter validates before it trusts it.
type Anchor struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset,omitempty"`
}

// ReadAfterResult is what a read found besides the envelopes.
type ReadAfterResult struct {
	// Truncated is set when the log ends with an incomplete line, which is skipped; it is read
	// once it is complete (never earlier, never twice).
	Truncated bool
	// HintUsed is set when the offset hint was valid and the read began there.
	HintUsed bool
	// Rescanned is set by ReadAllAfter when the anchor was missing and the project was read
	// again from its start.
	Rescanned bool
}

// ReadAfter streams the envelopes of one project that follow the event anchorID, in file order,
// to fn, with the byte offset just after each event's line (the hint to save with that event as
// the new anchor). It never loads the file whole and never compares ids: an id after the anchor
// in the file is returned even if it is smaller than the anchor's (ids are not guaranteed
// monotonic across writers). An empty anchorID reads the whole log.
//
// hint, when positive, is the offset after the anchor's line. It is used only if the line that
// ends there holds the anchor; otherwise ReadAfter scans from the start of the file, so a wrong
// hint (the log was replaced) costs time, never correctness. The envelopes are upcast like
// ReplayAll's. A last line without a newline is skipped and reported as Truncated. The error is
// ErrAnchorNotFound when the anchor is nowhere in the log, and then fn was not called.
func (s *Store) ReadAfter(project, anchorID string, hint int64, fn func(e Envelope, end int64) error) (ReadAfterResult, error) {
	var res ReadAfterResult

	if !slugRe.MatchString(project) {
		return res, fmt.Errorf("%w: %q", ErrBadProject, project)
	}

	path := s.LogPath(project)

	f, err := os.Open(path) //nolint:gosec // path comes from the hub configuration, not from a request
	if errors.Is(err, os.ErrNotExist) {
		if anchorID != "" {
			return res, fmt.Errorf("%w: %s: no log", ErrAnchorNotFound, project)
		}

		return res, nil
	}

	if err != nil {
		return res, fmt.Errorf("eventlog: read after %s: %w", path, err)
	}

	defer f.Close() //nolint:errcheck // read only

	start := int64(0)
	found := anchorID == ""

	if anchorID != "" && hint > 0 && hintHoldsAnchor(f, hint, anchorID) {
		start, found, res.HintUsed = hint, true, true
	}

	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return res, fmt.Errorf("eventlog: read after %s: %w", path, err)
	}

	found, err = scanAfter(bufio.NewReaderSize(f, 64<<10), scan{
		path: path, anchorID: anchorID, found: found, hinted: res.HintUsed, offset: start, upcasters: &s.upcasters, fn: fn,
	}, &res)
	if err != nil {
		return res, err
	}

	if !found {
		return res, fmt.Errorf("%w: %s: %s", ErrAnchorNotFound, project, anchorID)
	}

	return res, nil
}

// scan is the state of one ReadAfter pass over a file.
type scan struct {
	path      string
	anchorID  string
	found     bool
	hinted    bool
	offset    int64
	upcasters *Upcasters
	fn        func(e Envelope, end int64) error
}

// readBoundedLine reads one newline-terminated (or EOF-terminated) line up to
// maxLine+1 bytes so a corrupt file lacking newlines cannot cause unbounded allocation.
func readBoundedLine(r *bufio.Reader) (raw []byte, tooLong bool, err error) {
	for {
		frag, ferr := r.ReadSlice('\n')
		if len(raw)+len(frag) > maxLine+1 {
			return nil, true, nil
		}

		raw = append(raw, frag...)

		switch {
		case ferr == nil:
			return raw, false, nil
		case errors.Is(ferr, bufio.ErrBufferFull):
			continue
		case errors.Is(ferr, io.EOF):
			return raw, false, io.EOF
		default:
			return nil, false, ferr
		}
	}
}

// scanAfter reads lines from r: it skips up to the anchor, then hands every complete line to fn.
func scanAfter(r *bufio.Reader, st scan, res *ReadAfterResult) (bool, error) {
	for lineNo := 1; ; lineNo++ {
		lineOffset := st.offset

		raw, tooLong, rerr := readBoundedLine(r)
		if tooLong {
			return st.found, corruptLocation(st, lineNo, lineOffset, fmt.Errorf("line exceeds %d bytes", maxLine))
		}

		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return st.found, fmt.Errorf("eventlog: read after %s: %w", st.path, rerr)
		}

		if len(raw) == 0 {
			return st.found, nil
		}

		if raw[len(raw)-1] != '\n' { // the torn last line
			res.Truncated = len(bytes.TrimSpace(raw)) > 0

			return st.found, nil
		}

		st.offset += int64(len(raw))

		done, err := processScannedLine(&st, raw[:len(raw)-1], lineNo, lineOffset)
		if err != nil || done {
			return st.found, err
		}
	}
}

func processScannedLine(st *scan, line []byte, lineNo int, lineOffset int64) (bool, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return false, nil
	}

	if !st.found { // before the anchor only the id matters: skip the full parse when the id leads the line
		if id, ok := leadingID(line); ok {
			st.found = id == st.anchorID

			return false, nil
		}
	}

	e, perr := parseLine(line)
	if perr != nil {
		return false, corruptLocation(*st, lineNo, lineOffset, perr)
	}

	if !st.found {
		st.found = e.ID == st.anchorID

		return false, nil
	}

	up, uerr := st.upcasters.Upcast(e)
	if uerr != nil {
		return false, uerr
	}

	return false, st.fn(up, st.offset)
}

func corruptLocation(st scan, lineNo int, offset int64, perr error) error {
	if st.hinted {
		return fmt.Errorf("%w: %s offset %d: %w", ErrCorrupt, st.path, offset, perr)
	}

	return fmt.Errorf("%w: %s:%d: %w", ErrCorrupt, st.path, lineNo, perr)
}

// hintHoldsAnchor reports whether the line that ends at offset hint is the event anchorID.
func hintHoldsAnchor(f *os.File, hint int64, anchorID string) bool {
	info, err := f.Stat()
	if err != nil || hint > info.Size() {
		return false
	}

	// Read backwards in chunks until the start of the line that ends at hint.
	const chunk = 8 << 10

	end := hint - 1 // the newline that ends the anchor's line
	last := make([]byte, 1)

	if _, err := f.ReadAt(last, end); err != nil || last[0] != '\n' {
		return false
	}

	var line []byte

	for from := end; ; {
		next := max(from-chunk, 0)
		buf := make([]byte, from-next)

		if _, err := f.ReadAt(buf, next); err != nil && !errors.Is(err, io.EOF) {
			return false
		}

		line = append(buf, line...)

		if i := bytes.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]

			break
		}

		if next == 0 {
			break
		}

		if int64(len(line)) > maxLine {
			return false // longer than any envelope
		}

		from = next
	}

	e, err := parseLine(line)

	return err == nil && e.ID == anchorID
}

// ReadAllAfter reads every project that has a log, in slug order, after that project's anchor in
// cursors (a project without an anchor is read from its start; an anchor of a project that has no
// log is ignored). A project whose anchor is not in its log is rescanned from the start and
// reported with Rescanned: the consumer must be idempotent. It stops at the first error, which is
// either fn's or a read error of that project. The map holds the result of each project read.
func (s *Store) ReadAllAfter(cursors map[string]Anchor, fn func(e Envelope, end int64) error) (map[string]ReadAfterResult, error) {
	projects, err := s.Projects()
	if err != nil {
		return nil, err
	}

	results := make(map[string]ReadAfterResult, len(projects))

	for _, p := range projects {
		a := cursors[p]

		res, err := s.ReadAfter(p, a.ID, a.Offset, fn)
		if errors.Is(err, ErrAnchorNotFound) {
			res, err = s.ReadAfter(p, "", 0, fn)
			res.Rescanned = true
		}

		results[p] = res

		if err != nil {
			return results, err
		}
	}

	return results, nil
}

// leadingID returns the id of a line that starts with the envelope's id field, as every line the
// log writes does (`{"id":"<26 characters>",`), without parsing the rest of the line.
func leadingID(raw []byte) (string, bool) {
	const (
		prefix = `{"id":"`
		idLen  = 26
	)

	if len(raw) < len(prefix)+idLen+1 || string(raw[:len(prefix)]) != prefix || raw[len(prefix)+idLen] != '"' {
		return "", false
	}

	return string(raw[len(prefix) : len(prefix)+idLen]), true
}
