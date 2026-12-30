package activitylog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const id = "01M9Y214G4DYDY9KYJTMN4E51B"

func rec(kind string) api.MissionActivity {
	return api.MissionActivity{At: time.Now().UTC(), MissionID: id, Agent: "claude", Kind: kind}
}

func appendN(t *testing.T, s *Store, n int) {
	t.Helper()

	for i := range n {
		got, err := s.Append(rec(api.ActivityPrompt))
		if err != nil || got.Seq != int64(i+1) {
			t.Fatalf("append %d: %+v %v", i, got, err)
		}
	}
}

// tear leaves a half-written last line, as a crash mid-append would.
func tear(t *testing.T, p string) {
	t.Helper()

	fh, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // the test's own temp file
	if err != nil {
		t.Fatal(err)
	}

	_, _ = fh.WriteString(`{"seq":4,"kind":"to`)
	_ = fh.Close()
}

func TestAppendAssignsSeqAcrossRestartAndSkipsTornLine(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := New(dir)

	appendN(t, s, 3)

	p := filepath.Join(dir, "activity", id, "activity.jsonl")
	tear(t, p)

	again := New(dir)

	got, err := again.Append(rec(api.ActivityTurnEnd))
	if err != nil || got.Seq != 4 {
		t.Fatalf("after restart: %+v %v", got, err)
	}

	if all, err := again.All(id); err != nil || len(all) != 4 || all[3].Kind != api.ActivityTurnEnd {
		t.Fatalf("record after a torn line is lost: %+v %v", all, err)
	}

	recs, next, err := again.Read(id, 1, 2)
	if err != nil || len(recs) != 2 || recs[0].Seq != 2 || next != 3 {
		t.Fatalf("read page: %+v next=%d err=%v", recs, next, err)
	}

	if info, err := os.Stat(p); err != nil || info.Mode().Perm() != filePerm {
		t.Fatalf("file mode: %v %v", info, err)
	}
}

func TestPathRefusesNonULIDAndTraversal(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())

	for _, bad := range []string{"", "../etc", "01M9Y214G4DYDY9KYJTMN4E51B/../x", "..", "01m9y214g4dydy9kyjtmn4e51b"} {
		r := rec(api.ActivityPrompt)
		r.MissionID = bad

		if _, err := s.Append(r); !errors.Is(err, ErrBadID) {
			t.Fatalf("%q: %v", bad, err)
		}

		if _, _, err := s.Read(bad, 0, 10); !errors.Is(err, ErrBadID) {
			t.Fatalf("read %q: %v", bad, err)
		}
	}
}

func TestDeleteRemovesFolderAndRestartsSeq(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())

	if _, err := s.Append(rec(api.ActivityPrompt)); err != nil {
		t.Fatal(err)
	}

	if err := s.Delete(id); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.Read(id, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read after delete: %v", err)
	}

	if err := s.Delete(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}

	got, err := s.Append(rec(api.ActivityPrompt))
	if err != nil || got.Seq != 1 {
		t.Fatalf("append after delete: %+v %v", got, err)
	}
}

// Follow goes on where it stopped, and says when the file was deleted and begun
// again: also when the new one has grown past that place.
func TestFollowGoesOnFromTheMark(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())

	follow := func(from Mark, wantErr error, want ...int64) Mark {
		t.Helper()

		var got []int64

		next, err := s.Follow(id, from, func(r api.MissionActivity) { got = append(got, r.Seq) })
		if !errors.Is(err, wantErr) || !slices.Equal(got, want) {
			t.Fatalf("follow from %v = %v, %v, want %v, %v", from, got, err, want, wantErr)
		}

		return next
	}

	follow(Mark{}, ErrNotFound)

	appendN(t, s, 3)
	tear(t, filepath.Join(s.Root(), id, fileName))

	at := follow(Mark{}, nil, 1, 2, 3)
	follow(at, nil) // the torn line is not read, and not passed by

	s = New(filepath.Dir(s.Root())) // a restart closes the torn line
	if _, err := s.Append(rec(api.ActivityPrompt)); err != nil {
		t.Fatal(err)
	}

	at = follow(at, nil, 4)

	for _, records := range []int{1, 9} {
		if err := s.Delete(id); err != nil {
			t.Fatal(err)
		}

		follow(at, ErrNotFound)
		appendN(t, s, records)

		again := follow(at, ErrBegunAgain)

		at = follow(again, nil, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9}[:records]...)
	}

	// Somebody else took the file away.
	if err := os.Remove(filepath.Join(s.Root(), id, fileName)); err != nil {
		t.Fatal(err)
	}

	appendN(t, New(filepath.Dir(s.Root())), 1)
	follow(at, ErrBegunAgain)
}

func TestSaveBesideGoesWithTheActivity(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())

	var got map[string]int

	first, err := s.LoadBeside(id, "x.json", &got)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("load before a save: %v", err)
	}

	if err := s.SaveBeside("../x", "x.json", got, first); !errors.Is(err, ErrBadID) {
		t.Errorf("save beside a bad id: %v", err)
	}

	if err := s.SaveBeside(id, "x.json", map[string]int{"a": 1}, first); err != nil {
		t.Fatal(err)
	}

	if _, err := s.LoadBeside(id, "x.json", &got); err != nil || got["a"] != 1 {
		t.Errorf("load = %v, %v", got, err)
	}

	appendN(t, s, 1)

	if err := s.Delete(id); err != nil {
		t.Fatal(err)
	}

	if err := s.SaveBeside(id, "x.json", got, first); !errors.Is(err, ErrBegunAgain) {
		t.Errorf("save of what was read before the delete: %v", err)
	}

	now, err := s.LoadBeside(id, "x.json", &got)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("load after the activity was deleted: %v", err)
	}

	if err := s.SaveBeside(id, "x.json", got, now); err != nil {
		t.Errorf("save after the delete: %v", err)
	}
}

func TestDeleteReleasesIdleEntries(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())
	appendN(t, s, 1)

	for i := range 32 {
		r := rec(api.ActivityPrompt)
		r.MissionID = fmt.Sprintf("%026d", i)

		if _, err := s.Append(r); err != nil {
			t.Fatal(err)
		}

		if err := s.Delete(r.MissionID); err != nil {
			t.Fatal(err)
		}

		if len(s.files) != 1 || s.files[id] == nil {
			t.Fatal("delete must retain only the live mission")
		}

		if err := s.Delete(r.MissionID); !errors.Is(err, ErrNotFound) || len(s.files) != 1 {
			t.Fatalf("missing history: %v, entries=%d", err, len(s.files))
		}
	}
}

func TestConcurrentDeleteAndAppend(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())
	start := make(chan struct{})

	var wg sync.WaitGroup

	for i := range 16 {
		wg.Go(func() {
			<-start

			if i%4 == 0 {
				if err := s.Delete(id); err != nil && !errors.Is(err, ErrNotFound) {
					t.Error(err)
				}
			}

			if _, err := s.Append(rec(api.ActivityPrompt)); err != nil {
				t.Error(err)
			}
		})
	}

	close(start)
	wg.Wait()

	all, err := s.All(id)
	if err != nil || len(all) == 0 {
		t.Fatalf("missing final append: %v", err)
	}

	for i, r := range all {
		if r.Seq != int64(i+1) {
			t.Fatalf("record %d: seq=%d", i, r.Seq)
		}
	}

	if err := s.Delete(id); err != nil || len(s.files) != 0 {
		t.Fatalf("final delete: %v, entries=%d", err, len(s.files))
	}
}

// A read takes no lock an append holds: a long read of one timeline never
// holds back a hook's append (the file is append-only and a torn last line
// is skipped).
func TestReadDoesNotWaitOnAnAppend(t *testing.T) {
	t.Parallel()

	s := New(t.TempDir())
	if _, err := s.Append(rec(api.ActivityPrompt)); err != nil {
		t.Fatal(err)
	}

	f := s.acquire(id)
	defer s.release(id, f)

	done := make(chan int, 1)

	go func() {
		recs, _, _ := s.Read(id, 0, 10)
		done <- len(recs)
	}()

	select {
	case n := <-done:
		if n != 1 {
			t.Fatalf("records: %d", n)
		}
	case <-time.After(time.Minute):
		t.Fatal("Read waited on the append lock")
	}
}

func writeActivityRecords(t *testing.T, s *Store, missionID string, recs []api.MissionActivity, tornSuffix string) string {
	t.Helper()

	p := filepath.Join(s.Root(), missionID, fileName)
	if err := os.MkdirAll(filepath.Dir(p), dirPerm); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer

	for _, r := range recs {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}

		buf.Write(raw)
		buf.WriteByte('\n')
	}

	buf.WriteString(tornSuffix)

	if err := os.WriteFile(p, buf.Bytes(), filePerm); err != nil {
		t.Fatal(err)
	}

	return p
}

func buildSeqRecords(missionID string, count int, largeSeqs map[int64]string) []api.MissionActivity {
	base := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	recs := make([]api.MissionActivity, count)

	for i := range count {
		seq := int64(i + 1)
		text := fmt.Sprintf("entry-%d", seq)

		if big, ok := largeSeqs[seq]; ok {
			text = big
		}

		recs[i] = api.MissionActivity{
			Seq:       seq,
			At:        base.Add(time.Duration(i) * time.Second),
			MissionID: missionID,
			Agent:     "claude",
			Kind:      api.ActivityPrompt,
			Text:      &api.ClippedText{Text: text},
		}
	}

	return recs
}

func assertSeqRange(t *testing.T, recs []api.MissionActivity, first, last int64) {
	t.Helper()

	wantLen := int(last - first + 1)
	if len(recs) != wantLen {
		t.Fatalf("got %d records, want %d (seq %d..%d)", len(recs), wantLen, first, last)
	}

	for i, r := range recs {
		wantSeq := first + int64(i)
		if r.Seq != wantSeq {
			t.Fatalf("recs[%d].Seq = %d, want %d", i, r.Seq, wantSeq)
		}
	}
}

func TestReadTailAndBefore(t *testing.T) {
	t.Parallel()

	t.Run("large file with multi-chunk lines torn tail and lock-free reads", func(t *testing.T) {
		t.Parallel()
		testReadTailLargeFile(t)
	})

	t.Run("exact boundary and small files", func(t *testing.T) {
		t.Parallel()
		testReadTailBoundaries(t)
	})

	t.Run("before reaches start and before<=1", func(t *testing.T) {
		t.Parallel()
		testReadBeforeStart(t)
	})

	t.Run("bad and missing ids", func(t *testing.T) {
		t.Parallel()
		testReadTailBadAndMissingIDs(t)
	})
}

func runReverseNoBlock(t *testing.T, label string, fn func() ([]api.MissionActivity, bool, error)) ([]api.MissionActivity, bool) {
	t.Helper()

	type result struct {
		recs    []api.MissionActivity
		hasMore bool
		err     error
	}

	done := make(chan result, 1)

	go func() {
		recs, hasMore, err := fn()
		done <- result{recs: recs, hasMore: hasMore, err: err}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("%s error: %v", label, res.err)
		}

		return res.recs, res.hasMore
	case <-time.After(time.Minute):
		t.Fatalf("%s waited on the append lock", label)

		return nil, false
	}
}

func testReadTailLargeFile(t *testing.T) {
	t.Helper()

	s := New(t.TempDir())
	largeTailText := strings.Repeat("T", 96<<10)
	largeBeforeText := strings.Repeat("B", 96<<10)
	recs := buildSeqRecords(id, 1200, map[int64]string{
		850:  largeBeforeText,
		1150: largeTailText,
	})
	writeActivityRecords(t, s, id, recs, `{"seq":1201,"kind":"to`)

	f := s.acquire(id)
	defer s.release(id, f)

	tailRecs, tailMore := runReverseNoBlock(t, "ReadTail", func() ([]api.MissionActivity, bool, error) {
		return s.ReadTail(id, 200)
	})

	assertSeqRange(t, tailRecs, 1001, 1200)

	if !tailMore {
		t.Fatal("ReadTail hasMoreBefore = false, want true")
	}

	if tailRecs[149].Text == nil || tailRecs[149].Text.Text != largeTailText {
		t.Fatalf("large tail record at seq 1150 was corrupted")
	}

	beforeRecs, beforeMore := runReverseNoBlock(t, "ReadBefore", func() ([]api.MissionActivity, bool, error) {
		return s.ReadBefore(id, 1001, 200)
	})

	assertSeqRange(t, beforeRecs, 801, 1000)

	if !beforeMore {
		t.Fatal("ReadBefore middle hasMoreBefore = false, want true")
	}

	if beforeRecs[49].Text == nil || beforeRecs[49].Text.Text != largeBeforeText {
		t.Fatalf("large before record at seq 850 was corrupted")
	}
}

func testReadTailBoundaries(t *testing.T) {
	t.Helper()

	s := New(t.TempDir())
	writeActivityRecords(t, s, id, buildSeqRecords(id, 50, nil), "")

	got, hasMore, err := s.ReadTail(id, 200)
	if err != nil {
		t.Fatalf("ReadTail larger than count: %v", err)
	}

	assertSeqRange(t, got, 1, 50)

	if hasMore {
		t.Fatal("ReadTail larger than count: hasMoreBefore = true, want false")
	}

	got, hasMore, err = s.ReadTail(id, 50)
	if err != nil {
		t.Fatalf("ReadTail exact count: %v", err)
	}

	assertSeqRange(t, got, 1, 50)

	if hasMore {
		t.Fatal("ReadTail exact count: hasMoreBefore = true, want false")
	}

	got, hasMore, err = s.ReadTail(id, 49)
	if err != nil {
		t.Fatalf("ReadTail count-1: %v", err)
	}

	assertSeqRange(t, got, 2, 50)

	if !hasMore {
		t.Fatal("ReadTail count-1: hasMoreBefore = false, want true")
	}
}

func testReadBeforeStart(t *testing.T) {
	t.Helper()

	s := New(t.TempDir())
	writeActivityRecords(t, s, id, buildSeqRecords(id, 500, nil), "")

	got, hasMore, err := s.ReadBefore(id, 201, 200)
	if err != nil {
		t.Fatalf("ReadBefore exact start: %v", err)
	}

	assertSeqRange(t, got, 1, 200)

	if hasMore {
		t.Fatal("ReadBefore exact start: hasMoreBefore = true, want false")
	}

	got, hasMore, err = s.ReadBefore(id, 50, 200)
	if err != nil {
		t.Fatalf("ReadBefore partial start: %v", err)
	}

	assertSeqRange(t, got, 1, 49)

	if hasMore {
		t.Fatal("ReadBefore partial start: hasMoreBefore = true, want false")
	}

	for _, before := range []int64{1, 0, -5} {
		got, hasMore, err = s.ReadBefore(id, before, 200)
		if err != nil || len(got) != 0 || hasMore {
			t.Fatalf("ReadBefore(%d) = (len=%d, hasMore=%v, err=%v), want empty, false, nil", before, len(got), hasMore, err)
		}
	}
}

func testReadTailBadAndMissingIDs(t *testing.T) {
	t.Helper()

	s := New(t.TempDir())

	if _, _, err := s.ReadTail("../bad", 10); !errors.Is(err, ErrBadID) {
		t.Fatalf("ReadTail bad id = %v, want ErrBadID", err)
	}

	if _, _, err := s.ReadBefore("../bad", 10, 10); !errors.Is(err, ErrBadID) {
		t.Fatalf("ReadBefore bad id = %v, want ErrBadID", err)
	}

	if _, _, err := s.ReadTail(id, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReadTail missing = %v, want ErrNotFound", err)
	}

	if _, _, err := s.ReadBefore(id, 10, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReadBefore missing = %v, want ErrNotFound", err)
	}

	if _, _, err := s.ReadBefore(id, 1, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReadBefore missing with before=1 = %v, want ErrNotFound", err)
	}
}
