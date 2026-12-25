package editspec_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/editspec"
)

const (
	shop     = "shop"
	shopID   = "INK-7"
	shopSpec = "docs/specs/INK-7-a-shop.md"
	shopText = "---\nid: INK-7\ntitle: A shop\nstep: developer\nstatus: doing\nupdated: 2026-12-24\n---\n<!-- spec-card -->\n\n# INK-7 — A shop\n\n" +
		"## Summary\nIt sells tea.\n\n## Decisions\n- D1 tea only\n\n## Log\n- 2026-12-24 10:00 — spec opened\n"

	tea    = "It sells tea."
	coffee = "It sells coffee."
)

type projects struct{ project api.Project }

func (p projects) Get(slug string) (api.Project, error) {
	if slug != p.project.Slug {
		return api.Project{}, errors.New("no such project")
	}

	return p.project, nil
}

type events struct{ seen []eventlog.Envelope }

func (e *events) Publish(_ context.Context, env eventlog.Envelope) error {
	e.seen = append(e.seen, env)

	return nil
}

// bench is a repository with one spec, and a worktree of it.
type bench struct {
	t          *testing.T
	repo, tree string
	store      *domain.Store
	events     events
	h          *editspec.Handler
}

func openBench(t *testing.T) *bench {
	t.Helper()

	b := &bench{t: t, repo: t.TempDir(), tree: filepath.Join(t.TempDir(), "tree"), store: domain.NewStore()}
	b.write(b.repo, shopText)
	b.git("init", "-q")
	b.git("add", ".")
	b.git("commit", "-q", "-m", "a shop")
	b.git("worktree", "add", "-q", "--detach", b.tree)

	parsed, ok := domain.ParseSpecFile(shop, shopSpec, []byte(shopText), false)
	if !ok {
		t.Fatal("the spec was not read")
	}

	b.store.UpsertSpec(shop, parsed)

	b.h = editspec.New(&b.events, projects{api.Project{Slug: shop, Path: b.repo}}, domain.NewChecks(), b.store, nil,
		func() time.Time { return time.Date(2026, 12, 24, 15, 4, 0, 0, time.FixedZone("hub", 5*3600)) })

	return b
}

func (b *bench) git(args ...string) {
	b.t.Helper()

	// Maintenance after a commit prunes worktrees in the background, also one that is being made.
	args = append([]string{"-C", b.repo, "-c", "maintenance.auto=false", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.CommandContext(b.t.Context(), "git", args...).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (b *bench) write(folder, text string) {
	b.t.Helper()

	p := filepath.Join(folder, filepath.FromSlash(shopSpec))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		b.t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) read(folder string) string {
	b.t.Helper()

	data, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(shopSpec))) //nolint:gosec // the test's own folder
	if err != nil {
		b.t.Fatal(err)
	}

	return string(data)
}

func change(folder, was, now, note string) editspec.Command {
	return editspec.Command{SpecID: shopID, Folder: folder, Hash: specguard.TextHash(shopText), Old: was, New: now, Note: note}
}

func TestEditSpec_OnlyWhatWasAccepted(t *testing.T) {
	t.Parallel()

	b := openBench(t)

	// A move of the spec does not end what was made for its text.
	b.write(b.repo, strings.Replace(shopText, "step: developer", "step: qa", 1)+"- 2026-12-24 11:00 — qa/doing\n")

	text, err := b.h.Handle(t.Context(), shop, change(b.repo, tea, coffee, "because\n- 2026-01-01 00:00 — a line\r\nof three"))
	if err != nil {
		t.Fatal(err)
	}

	want := strings.Replace(strings.Replace(shopText, "step: developer", "step: qa", 1), tea, coffee, 1) +
		"- 2026-12-24 11:00 — qa/doing\n- 2026-12-24 15:04 — because - 2026-01-01 00:00 — a line of three\n"
	if got := b.read(b.repo); got != want || text != want {
		t.Fatalf("the file:\n%s\nreturned:\n%s", got, text)
	}

	if b.read(b.tree) != shopText {
		t.Error("another checkout was changed")
	}

	sp, _ := b.store.GetSpec(shop, shopID)
	if sp.Summary.Step != "qa" || sp.Summary.SpecHash != domain.SpecHash([]byte(want)) {
		t.Errorf("the board has %+v", sp.Summary)
	}

	b.checkEvent(sp.Summary.SpecHash)

	// The next change needs the hash of what is there now.
	if _, err := b.h.Handle(t.Context(), shop, change(b.repo, coffee, tea, "")); !errors.Is(err, domain.ErrConflict) || b.read(b.repo) != want {
		t.Errorf("an old hash: %v", err)
	}
}

// locked is the store and the reader of texts, and knows whether the lock of the
// writes is held.
type locked struct {
	*domain.Store

	*domain.Checks

	held, read bool
	free       func() string // what the file has when the lock is let go
	left       string
}

func (l *locked) LockWrite() { l.Store.LockWrite(); l.held = true }

func (l *locked) UnlockWrite() { l.left, l.held = l.free(), false; l.Store.UnlockWrite() }

func (l *locked) ReadText(ctx context.Context, p api.Project, folder, id string) (domain.SpecText, error) {
	l.read = l.held

	return l.Checks.ReadText(ctx, p, folder, id)
}

// A line written to the log at the same moment is not lost: the text is read and
// written under the lock of all writes to specs.
func TestEditSpec_ReadsAndWritesUnderTheLock(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	l := &locked{Store: b.store, Checks: domain.NewChecks(), free: func() string { return b.read(b.repo) }}
	h := editspec.New(&b.events, projects{api.Project{Slug: shop, Path: b.repo}}, l, l, nil, nil)

	if _, err := h.Handle(t.Context(), shop, change(b.repo, tea, coffee, "")); err != nil {
		t.Fatal(err)
	}

	if !l.read || !strings.Contains(l.left, coffee) || l.held {
		t.Errorf("read under the lock: %v, still held: %v, written before it was let go:\n%s", l.read, l.held, l.left)
	}
}

func (b *bench) checkEvent(hash string) {
	b.t.Helper()

	if len(b.events.seen) != 1 {
		b.t.Fatalf("events: %+v", b.events.seen)
	}

	var data domain.SpecChangedData

	e := b.events.seen[0]
	if err := json.Unmarshal(e.Data, &data); err != nil {
		b.t.Fatal(err)
	}

	if e.Type != domain.EventSpecChanged || e.Subject != "spec/INK-7" || e.Validate() != nil || data.Action != editspec.ActionEdit ||
		data.SpecHash != hash || !strings.HasPrefix(data.Note, "2026-12-24 15:04 — because") {
		b.t.Errorf("event: %+v, %+v", e, data)
	}
}

func TestEditSpec_OnlyWhatWasAccepted_InAWorktree(t *testing.T) {
	t.Parallel()

	b := openBench(t)

	if _, err := b.h.Handle(t.Context(), shop, change(b.tree, tea, coffee, strings.Repeat("ż", 301))); err != nil {
		t.Fatal(err)
	}

	if got := b.read(b.tree); !strings.Contains(got, coffee) || !strings.Contains(got, "— "+strings.Repeat("ż", 300)+"…\n") {
		t.Fatalf("the worktree:\n%s", got)
	}

	sp, _ := b.store.GetSpec(shop, shopID)
	if b.read(b.repo) != shopText || sp.Summary.SpecHash != domain.SpecHash([]byte(shopText)) || len(b.events.seen) != 0 {
		t.Errorf("the project's own copy, or the board, changed: %+v, %+v", sp.Summary, b.events.seen)
	}
}

func TestEditSpec_OnlyWhatWasAccepted_Refused(t *testing.T) {
	t.Parallel()

	closed := strings.Replace(shopText, "status: doing", "status: done", 1)

	for name, tt := range map[string]struct {
		text   string
		change func(repo string) editspec.Command
		want   error
	}{
		"another text":  {strings.Replace(shopText, "# INK-7", "# The INK-7", 1), func(repo string) editspec.Command { return change(repo, tea, coffee, "") }, domain.ErrConflict},
		"the log":       {shopText, func(repo string) editspec.Command { return change(repo, "spec opened", "spec closed", "") }, specguard.ErrProtected},
		"a decision":    {shopText, func(repo string) editspec.Command { return change(repo, "tea only", "all", "") }, specguard.ErrProtected},
		"not there":     {shopText, func(repo string) editspec.Command { return change(repo, coffee, tea, "") }, specguard.ErrNotOnce},
		"a closed spec": {closed, func(repo string) editspec.Command { return change(repo, tea, coffee, "") }, editspec.ErrOver},
		"no such spec": {shopText, func(repo string) editspec.Command {
			cmd := change(repo, tea, coffee, "")
			cmd.SpecID = "INK-8"

			return cmd
		}, domain.ErrNotFound},
		"another folder": {shopText, func(string) editspec.Command { return change(os.TempDir(), tea, coffee, "") }, domain.ErrNotACheckout},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b := openBench(t)
			b.write(b.repo, tt.text)

			if text, err := b.h.Handle(t.Context(), shop, tt.change(b.repo)); !errors.Is(err, tt.want) || text != "" {
				t.Fatalf("got %v, want %v", err, tt.want)
			}

			if b.read(b.repo) != tt.text || len(b.events.seen) != 0 {
				t.Fatalf("something was written:\n%s", b.read(b.repo))
			}
		})
	}

	b := openBench(t)
	if _, err := b.h.Handle(t.Context(), "bakery", change(b.repo, tea, coffee, "")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("no such project: %v", err)
	}
}
