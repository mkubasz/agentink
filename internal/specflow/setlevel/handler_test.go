package setlevel_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/setlevel"
)

const (
	testProject = "agentink"
	levelHigh   = "high"
	specRel     = "docs/specs/INK-9-x.md"
	specDoc     = "---\nid: INK-9\ntitle: X\nstep: architect\nstatus: doing\nmode: session\nbranch: main\nrepo: agentink\nupdated: 2026-12-15\ntags: [spec/INK-9, step/architect, branch/main, status/doing]\n---\n<!-- spec-card -->\n\n# INK-9 — X\n\n## Log\n- 2026-12-15 10:00 — spec opened\n"
)

type projects struct{ p api.Project }

func (f projects) Get(string) (api.Project, error) { return f.p, nil }

type pubSpy struct{ got []eventlog.Envelope }

func (p *pubSpy) Publish(_ context.Context, e eventlog.Envelope) error {
	p.got = append(p.got, e)

	return nil
}

// R16 (D6): `agentink-cli spec level` writes level: where flow.sh would (before
// branch: when absent) and one log line in flow.sh's own shape, so flow.sh's
// floor rule still reads it; the event says level and its origin.
func TestSetLevelWritesFrontmatterAndLogLine(t *testing.T) {
	t.Parallel()

	repo, abs := writeSpec(t)

	store := domain.NewStore()
	parsed, _ := domain.ParseSpecFile(testProject, specRel, []byte(specDoc), false)
	store.UpsertSpec(testProject, parsed)

	spy := &pubSpy{}
	at := time.Date(2026, 12, 16, 9, 5, 0, 0, time.Local)
	h := setlevel.New(spy, projects{api.Project{Slug: testProject, Path: repo}}, store, nil, func() time.Time { return at })

	assertRefused(t, h, parsed.Summary.SpecHash)

	res, err := h.Handle(t.Context(), testProject, "INK-9", api.SetSpecLevelRequest{
		SpecHash: parsed.Summary.SpecHash, Level: levelHigh, Note: "architect: a new surface", Origin: domain.OriginFlow,
	})
	if err != nil || res.Level != levelHigh {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	b, _ := os.ReadFile(abs) //nolint:gosec // the test's own file
	text := string(b)

	if !strings.Contains(text, "mode: session\nlevel: high\nbranch: main\n") ||
		!strings.HasSuffix(text, "- 2026-12-16 09:05 — level high — architect: a new surface\n") {
		t.Fatalf("spec:\n%s", text)
	}

	var data domain.SpecChangedData
	if len(spy.got) != 1 || json.Unmarshal(spy.got[0].Data, &data) != nil || data.Action != "level" || data.Origin != domain.OriginFlow {
		t.Fatalf("events %+v", spy.got)
	}

	assertSecondSetReplaces(t, h, abs, res.SpecHash)
}

func writeSpec(t *testing.T) (repo, abs string) {
	t.Helper()

	repo = t.TempDir()
	abs = filepath.Join(repo, specRel)

	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(abs, []byte(specDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	return repo, abs
}

func assertRefused(t *testing.T, h *setlevel.Handler, hash string) {
	t.Helper()

	for _, bad := range []api.SetSpecLevelRequest{
		{SpecHash: hash, Level: "huge", Note: "owner: x"},
		{SpecHash: hash, Level: levelHigh, Note: ""},
		{SpecHash: hash, Level: levelHigh, Note: "owner: x", Origin: "web"},
		{SpecHash: "stale", Level: levelHigh, Note: "owner: x"},
	} {
		if _, err := h.Handle(t.Context(), testProject, "INK-9", bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}

	if _, err := h.Handle(t.Context(), testProject, "NOPE", api.SetSpecLevelRequest{Level: levelHigh, Note: "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown spec: %v", err)
	}
}

func assertSecondSetReplaces(t *testing.T, h *setlevel.Handler, abs, hash string) {
	t.Helper()

	if _, err := h.Handle(t.Context(), testProject, "INK-9", api.SetSpecLevelRequest{SpecHash: hash, Level: "light", Note: "owner: smaller"}); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(abs) //nolint:gosec // the test's own file
	if strings.Count(string(b), "level: ") != 1 || !strings.Contains(string(b), "\nlevel: light\n") {
		t.Fatalf("second set:\n%s", b)
	}
}
