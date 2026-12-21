package activitylog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	case <-time.After(2 * time.Second):
		t.Fatal("Read waited on the append lock")
	}
}
