package eventlog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestStore_AppendAfterCloseRefused(t *testing.T) {
	t.Parallel()

	s, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Append(sample(eventlog.NewID(time.Now()), time.Now())); err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	err = s.Append(sample(eventlog.NewID(time.Now()), time.Now()))
	if !errors.Is(err, eventlog.ErrClosed) {
		t.Fatalf("Append after Close = %v, want ErrClosed", err)
	}
}

func TestRepairTail_TruncatesOversizedTornLineBackToNewline(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")

	l, err := eventlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	good := sample(eventlog.NewID(time.Now()), time.Now())
	if err := l.Append(good); err != nil {
		t.Fatal(err)
	}

	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	goodData, err := os.ReadFile(path) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	// Append an unterminated torn tail longer than 4 MiB maxLine.
	oversized := append(bytes.Clone(goodData), bytes.Repeat([]byte("x"), (4<<20)+4096)...)
	if err := os.WriteFile(path, oversized, 0o600); err != nil { //nolint:gosec // test temp dir path
		t.Fatal(err)
	}

	reopened, err := eventlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = reopened.Close() })

	if reopened.Repaired() != (4<<20)+4096 {
		t.Fatalf("Repaired() = %d, want %d", reopened.Repaired(), (4<<20)+4096)
	}

	after, err := os.ReadFile(path) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(after, goodData) {
		t.Fatalf("repaired file length = %d, want %d (exact clean prefix)", len(after), len(goodData))
	}
}

func TestReadAfter_RejectsOversizedCorruptLineWithoutUnboundedRead(t *testing.T) {
	t.Parallel()

	s, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	e1 := sample(eventlog.NewID(time.Now()), time.Now())
	if err := s.Append(e1); err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Append a complete line exceeding maxLine (4 MiB).
	f, err := os.OpenFile(s.LogPath(e1.Project), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Write(append(bytes.Repeat([]byte("y"), (4<<20)+1024), '\n'))
	_ = f.Close()

	if err != nil {
		t.Fatal(err)
	}

	s2, err := eventlog.OpenStore(s.Dir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s2.Close() })

	_, err = s2.ReadAfter(e1.Project, "", 0, func(eventlog.Envelope, int64) error { return nil })
	if !errors.Is(err, eventlog.ErrCorrupt) {
		t.Fatalf("ReadAfter oversized line = %v, want ErrCorrupt", err)
	}
}

func TestReadAfter_HintErrorReportsByteOffsetNotLineOne(t *testing.T) {
	t.Parallel()

	s, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	now := time.Now()
	e1 := sample(eventlog.NewID(now), now)
	e2 := sample(eventlog.NewID(now.Add(time.Millisecond)), now.Add(time.Millisecond))

	if err := s.Append(e1); err != nil {
		t.Fatal(err)
	}

	if err := s.Append(e2); err != nil {
		t.Fatal(err)
	}

	var hint int64

	if _, err := s.ReadAfter(e1.Project, "", 0, func(e eventlog.Envelope, end int64) error {
		if e.ID == e2.ID {
			hint = end
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Write a corrupt complete line after the hint.
	f, err := os.OpenFile(s.LogPath(e1.Project), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = f.WriteString("{not-json\n")
	_ = f.Close()

	_, err = s.ReadAfter(e1.Project, e2.ID, hint, func(eventlog.Envelope, int64) error { return nil })
	if !errors.Is(err, eventlog.ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}

	if !strings.Contains(err.Error(), "offset") {
		t.Fatalf("expected offset in hinted error, got %q", err.Error())
	}
}

func TestUpcasters_RejectsVersionGap(t *testing.T) {
	t.Parallel()

	var u eventlog.Upcasters
	if err := u.Register("SpecChanged", 2, rename("v3")); err == nil {
		t.Fatal("Register(from=2) without from=1 should fail")
	}
}

func TestStore_ReplayProjectAppliesUpcasters(t *testing.T) {
	t.Parallel()

	s, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	e := sample(eventlog.NewID(time.Now()), time.Now())

	e.Type = "SpecChanged"
	if err := s.Append(e); err != nil {
		t.Fatal(err)
	}

	if err := s.Upcasters().Register("SpecChanged", 1, func(in eventlog.Envelope) (eventlog.Envelope, error) {
		in.Data = json.RawMessage(`{"upcasted":true}`)

		return in, nil
	}); err != nil {
		t.Fatal(err)
	}

	var got []eventlog.Envelope

	if err := s.ReplayProject(e.Project, func(env eventlog.Envelope) error {
		got = append(got, env)

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got[0].SchemaVersion != 2 || string(got[0].Data) != `{"upcasted":true}` {
		t.Fatalf("ReplayProject got %+v", got)
	}
}
