package backuptest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/mkubasz/agentink/internal/backups/domain"
)

type conformanceCase struct {
	name string
	run  func(t *testing.T, tg domain.Target)
}

// RunTargetConformance is the suite every domain.Target adapter passes: the in-memory double, the
// local directory, and later SFTP and S3 (INK-52 plan item 6). newTarget returns a fresh, empty target.
func RunTargetConformance(t *testing.T, newTarget func(t *testing.T) domain.Target) {
	t.Helper()

	for _, c := range conformanceCases {
		t.Run(c.name, func(t *testing.T) { c.run(t, newTarget(t)) })
	}
}

var conformanceCases = []conformanceCase{
	{"put then get returns the bytes", func(t *testing.T, tg domain.Target) {
		t.Helper()

		put(t, tg, "s1/instance/a.age", "hello")

		if got := read(t, tg, "s1/instance/a.age"); got != "hello" {
			t.Fatalf("got %q", got)
		}
	}},
	{"get of a missing key is ErrNotFound", func(t *testing.T, tg domain.Target) {
		t.Helper()

		ctx := context.Background()

		if _, err := tg.Get(ctx, "nope/x"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("got %v, want ErrNotFound", err)
		}

		if _, err := tg.Stat(ctx, "nope/x"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("stat: got %v, want ErrNotFound", err)
		}
	}},
	{"put overwrites whole", func(t *testing.T, tg domain.Target) {
		t.Helper()

		put(t, tg, "s1/a", "long first content")
		put(t, tg, "s1/a", "short")

		if got := read(t, tg, "s1/a"); got != "short" {
			t.Fatalf("got %q", got)
		}
	}},
	{"list is recursive and prefix bound", func(t *testing.T, tg domain.Target) {
		t.Helper()

		ctx := context.Background()

		put(t, tg, "s1/instance/a", "1")
		put(t, tg, "s1/users/u/profiles/p/b", "22")
		put(t, tg, "s2/c", "333")

		all, err := tg.List(ctx, "")
		if err != nil || len(all) != 3 {
			t.Fatalf("list all: %v %v", all, err)
		}

		one, err := tg.List(ctx, "s1/")
		if err != nil || len(one) != 2 {
			t.Fatalf("list s1/: %v %v", one, err)
		}

		if one[0].Key != "s1/instance/a" || one[0].Size != 1 {
			t.Fatalf("bad first entry %+v", one[0])
		}

		none, err := tg.List(ctx, "zz/")
		if err != nil || len(none) != 0 {
			t.Fatalf("list zz/: %v %v", none, err)
		}
	}},
	{"delete removes and tolerates a missing key", func(t *testing.T, tg domain.Target) {
		t.Helper()

		ctx := context.Background()

		put(t, tg, "s1/a", "x")

		if err := tg.Delete(ctx, "s1/a"); err != nil {
			t.Fatal(err)
		}

		if err := tg.Delete(ctx, "s1/a"); err != nil {
			t.Fatalf("second delete: %v", err)
		}

		if _, err := tg.Stat(ctx, "s1/a"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("still there: %v", err)
		}
	}},
	{"a key that escapes the root is refused", func(t *testing.T, tg domain.Target) {
		t.Helper()

		ctx := context.Background()

		for _, key := range []string{"../x", "s1/../../x", "/abs", "s1//a"} {
			if err := tg.Put(ctx, key, bytes.NewReader([]byte("x"))); err == nil {
				t.Errorf("put %q was accepted", key)
			}
		}
	}},
	{"check passes on a healthy target and leaves nothing", func(t *testing.T, tg domain.Target) {
		t.Helper()

		ctx := context.Background()

		if err := tg.Check(ctx); err != nil {
			t.Fatal(err)
		}

		if objs, _ := tg.List(ctx, ""); len(objs) != 0 {
			t.Fatalf("check left %v", objs)
		}
	}},
}

func put(t *testing.T, tg domain.Target, key, content string) {
	t.Helper()

	if err := tg.Put(context.Background(), key, bytes.NewReader([]byte(content))); err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
}

func read(t *testing.T, tg domain.Target, key string) string {
	t.Helper()

	rc, err := tg.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}

	defer func() { _ = rc.Close() }()

	raw, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}
