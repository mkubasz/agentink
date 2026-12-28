package eventlog_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// seed appends n events to project and returns their ids in file order. Ids are made in
// the given order, so a test may shuffle them to make an out-of-order log.
const (
	alpha = "alpha"
	zeta  = "zeta"
)

func seed(t *testing.T, s *eventlog.Store, project string, ids ...string) {
	t.Helper()

	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	for _, id := range ids {
		e := sample(id, at)
		e.Project = project

		if err := s.Append(e); err != nil {
			t.Fatalf("Append %s: %v", id, err)
		}
	}
}

func ulids(n int) []string {
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	out := make([]string, 0, n)
	last := ""

	for range n {
		last = eventlog.NewIDAfter(last, at)
		out = append(out, last)
	}

	return out
}

type got struct {
	ids  []string
	ends []int64
}

func readAfter(t *testing.T, s *eventlog.Store, project, anchor string, hint int64) (got, eventlog.ReadAfterResult, error) {
	t.Helper()

	var g got

	res, err := s.ReadAfter(project, anchor, hint, func(e eventlog.Envelope, end int64) error {
		g.ids = append(g.ids, e.ID)
		g.ends = append(g.ends, end)

		return nil
	})

	return g, res, err
}

func TestReadAfter_Anchors(t *testing.T) {
	t.Parallel()

	ids := ulids(6)

	tests := []struct {
		name    string
		anchor  string
		want    []string
		wantErr error
	}{
		{"empty anchor reads everything", "", ids, nil},
		{"anchor in the middle", ids[2], ids[3:], nil},
		{"anchor at the end", ids[5], nil, nil},
		{"anchor missing", "01ARZ3NDEKTSV4RRFFQ69G5FAV", nil, eventlog.ErrAnchorNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s, _ := eventlog.OpenStore(t.TempDir())
			t.Cleanup(func() { _ = s.Close() })
			seed(t, s, alpha, ids...)

			g, _, err := readAfter(t, s, alpha, tc.anchor, 0)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}

			if !slices.Equal(g.ids, tc.want) {
				t.Fatalf("ids = %v, want %v", g.ids, tc.want)
			}
		})
	}
}

func TestReadAfter_OutOfOrderIDsAfterTheAnchorAreReturned(t *testing.T) {
	t.Parallel()

	ids := ulids(5)
	// File order: 0, 4, 1, 3, 2 - ids after the anchor are smaller than the anchor.
	order := []string{ids[0], ids[4], ids[1], ids[3], ids[2]}

	s, _ := eventlog.OpenStore(t.TempDir())
	t.Cleanup(func() { _ = s.Close() })
	seed(t, s, alpha, order...)

	g, _, err := readAfter(t, s, alpha, ids[4], 0)
	if err != nil || !slices.Equal(g.ids, []string{ids[1], ids[3], ids[2]}) {
		t.Fatalf("ids = %v, err = %v", g.ids, err)
	}
}

func TestReadAfter_TornTailIsSkippedAndDeliveredOnceComplete(t *testing.T) {
	t.Parallel()

	ids := ulids(4)

	s, _ := eventlog.OpenStore(t.TempDir())
	seed(t, s, alpha, ids[:3]...)
	_ = s.Close()

	path := s.LogPath(alpha)

	full, err := os.ReadFile(path) //nolint:gosec // a path under the test's temp dir
	if err != nil {
		t.Fatal(err)
	}

	// A complete fourth line, cut before its newline: a torn write.
	s2, _ := eventlog.OpenStore(t.TempDir())
	seed(t, s2, alpha, ids[3])
	_ = s2.Close()

	line, _ := os.ReadFile(s2.LogPath(alpha))
	torn := append(slices.Clone(full), line[:len(line)-5]...)

	if err := os.WriteFile(path, torn, 0o600); err != nil { //nolint:gosec // a path under the test's temp dir
		t.Fatal(err)
	}

	s3, _ := eventlog.OpenStore(s.Dir())

	g, res, err := readAfter(t, s3, alpha, ids[1], 0)
	if err != nil || !res.Truncated || !slices.Equal(g.ids, []string{ids[2]}) {
		t.Fatalf("ids = %v, truncated = %v, err = %v", g.ids, res.Truncated, err)
	}

	// The line is completed later: it is delivered after the last end offset the reader saw.
	if err := os.WriteFile(path, append(slices.Clone(full), line...), 0o600); err != nil { //nolint:gosec // a path under the test's temp dir
		t.Fatal(err)
	}

	g2, res2, err := readAfter(t, s3, alpha, ids[2], g.ends[0])
	if err != nil || res2.Truncated || !slices.Equal(g2.ids, []string{ids[3]}) {
		t.Fatalf("ids = %v, truncated = %v, err = %v", g2.ids, res2.Truncated, err)
	}
}

func TestReadAfter_HintIsATailReadAndFallsBackWhenWrong(t *testing.T) {
	t.Parallel()

	ids := ulids(50)

	s, _ := eventlog.OpenStore(t.TempDir())
	t.Cleanup(func() { _ = s.Close() })
	seed(t, s, alpha, ids...)

	all, _, err := readAfter(t, s, alpha, "", 0)
	if err != nil {
		t.Fatal(err)
	}

	anchor, hint := ids[40], all.ends[40]

	good, res, err := readAfter(t, s, alpha, anchor, hint)
	if err != nil || !slices.Equal(good.ids, ids[41:]) || !res.HintUsed {
		t.Fatalf("good hint: ids %d, used = %v, err = %v", len(good.ids), res.HintUsed, err)
	}

	for name, bad := range map[string]int64{
		"hint inside another line": all.ends[10],
		"hint beyond the file":     all.ends[49] + 9999,
		"hint mid-line":            hint - 3,
		"negative":                 -1,
	} {
		g, res, err := readAfter(t, s, alpha, anchor, bad)
		if err != nil || !slices.Equal(g.ids, ids[41:]) || res.HintUsed {
			t.Fatalf("%s: ids %d, used = %v, err = %v", name, len(g.ids), res.HintUsed, err)
		}
	}
}

func TestReadAfter_RotatedLogMeansAnchorNotFound(t *testing.T) {
	t.Parallel()

	ids := ulids(10)

	s, _ := eventlog.OpenStore(t.TempDir())
	seed(t, s, alpha, ids[:5]...)
	_ = s.Close()

	// The log was replaced by a shorter, different one; the old hint points past its end.
	if err := os.Truncate(s.LogPath(alpha), 0); err != nil {
		t.Fatal(err)
	}

	s2, _ := eventlog.OpenStore(s.Dir())

	t.Cleanup(func() { _ = s2.Close() })

	seed(t, s2, alpha, ids[5:7]...)

	_, _, err := readAfter(t, s2, alpha, ids[2], 1234)
	if !errors.Is(err, eventlog.ErrAnchorNotFound) {
		t.Fatalf("err = %v, want ErrAnchorNotFound", err)
	}
}

func TestReadAfter_MissingLogAndBadProject(t *testing.T) {
	t.Parallel()

	s, _ := eventlog.OpenStore(t.TempDir())

	if g, _, err := readAfter(t, s, alpha, "", 0); err != nil || len(g.ids) != 0 {
		t.Fatalf("missing log: %v, %v", g.ids, err)
	}

	if _, _, err := readAfter(t, s, alpha, "01ARZ3NDEKTSV4RRFFQ69G5FAV", 0); !errors.Is(err, eventlog.ErrAnchorNotFound) {
		t.Fatalf("missing log with an anchor: %v", err)
	}

	if _, _, err := readAfter(t, s, "../x", "", 0); !errors.Is(err, eventlog.ErrBadProject) {
		t.Fatalf("bad project: %v", err)
	}
}

func TestReadAfter_CorruptMiddleLineIsAnError(t *testing.T) {
	t.Parallel()

	ids := ulids(3)

	s, _ := eventlog.OpenStore(t.TempDir())
	seed(t, s, alpha, ids...)
	_ = s.Close()

	b, _ := os.ReadFile(s.LogPath(alpha))
	b = slices.Concat([]byte("garbage\n"), b)

	if err := os.WriteFile(s.LogPath(alpha), b, 0o600); err != nil { //nolint:gosec // a path under the test's temp dir
		t.Fatal(err)
	}

	s2, _ := eventlog.OpenStore(s.Dir())
	if _, _, err := readAfter(t, s2, alpha, "", 0); !errors.Is(err, eventlog.ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}
}

func TestReadAllAfter_PerProjectCursorsInSlugOrderWithRescan(t *testing.T) {
	t.Parallel()

	a, b := ulids(4), ulids(3)

	s, _ := eventlog.OpenStore(t.TempDir())
	t.Cleanup(func() { _ = s.Close() })
	seed(t, s, zeta, b...)
	seed(t, s, alpha, a...)

	var seen []string

	results, err := s.ReadAllAfter(map[string]eventlog.Anchor{
		alpha:  {ID: a[1]},
		zeta:   {ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"}, // gone: that project is rescanned from its start
		"gone": {ID: "x"},                          // a project that has no log is ignored
	}, func(e eventlog.Envelope, _ int64) error {
		seen = append(seen, fmt.Sprintf("%s:%s", e.Project, e.ID))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"alpha:" + a[2], "alpha:" + a[3], "zeta:" + b[0], "zeta:" + b[1], "zeta:" + b[2]}
	if !slices.Equal(seen, want) {
		t.Fatalf("seen = %v, want %v", seen, want)
	}

	if results[alpha].Rescanned || !results[zeta].Rescanned {
		t.Fatalf("results = %+v", results)
	}
}

func TestReadAfter_StopsAtTheCallbackError(t *testing.T) {
	t.Parallel()

	ids := ulids(5)

	s, _ := eventlog.OpenStore(t.TempDir())
	t.Cleanup(func() { _ = s.Close() })
	seed(t, s, alpha, ids...)

	boom := errors.New("boom")
	n := 0

	_, err := s.ReadAfter(alpha, "", 0, func(eventlog.Envelope, int64) error {
		n++

		if n == 3 {
			return boom
		}

		return nil
	})
	if !errors.Is(err, boom) || n != 3 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
}

func BenchmarkReadAfter_100kLog(b *testing.B) {
	s, err := eventlog.OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() { _ = s.Close() })

	// Write the file in one go; fsync per line would take minutes.
	const n = 100_000

	var buf []byte

	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	last, anchor := "", ""

	var hint int64

	for i := range n {
		last = eventlog.NewIDAfter(last, at)
		e := sample(last, at)
		e.Project = alpha

		line, _ := e.MarshalJSON()
		buf = append(buf, line...)
		buf = append(buf, '\n')

		if i == n-10 {
			anchor, hint = last, int64(len(buf))
		}
	}

	if err := os.MkdirAll(s.LogPath(alpha)[:len(s.LogPath(alpha))-len("events.jsonl")], 0o700); err != nil {
		b.Fatal(err)
	}

	if err := os.WriteFile(s.LogPath(alpha), buf, 0o600); err != nil {
		b.Fatal(err)
	}

	noop := func(eventlog.Envelope, int64) error { return nil }

	b.Run("tail with hint", func(b *testing.B) {
		for range b.N {
			if _, err := s.ReadAfter(alpha, anchor, hint, noop); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("scan without hint", func(b *testing.B) {
		for range b.N {
			if _, err := s.ReadAfter(alpha, anchor, 0, noop); err != nil {
				b.Fatal(err)
			}
		}
	})
}
