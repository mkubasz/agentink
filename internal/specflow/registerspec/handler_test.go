package registerspec_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/registerspec"
)

const (
	testProject = "agentink"
	specRel     = "docs/specs/INK-9-x.md"
	specDoc     = "---\nid: INK-9\ntitle: X\nstep: analyst\nstatus: todo\nbranch: main\n---\n<!-- spec-card -->\n\n# INK-9 — X\n\n## Log\n- 2026-12-15 10:00 — spec opened\n"
)

type projects struct{ p api.Project }

func (f projects) Get(string) (api.Project, error) { return f.p, nil }

type refresher struct{ asked []string }

func (r *refresher) RefreshSpec(_ context.Context, project, id string) (api.SpecDetail, error) {
	r.asked = append(r.asked, project+"/"+id)

	return api.SpecDetail{SpecSummary: api.SpecSummary{ID: id, Project: project, Column: "Backlog", Step: "analyst", Status: "todo", Path: specRel}}, nil
}

type pubSpy struct{ got []eventlog.Envelope }

func (p *pubSpy) Publish(_ context.Context, e eventlog.Envelope) error {
	p.got = append(p.got, e)

	return nil
}

// R13: `agentink-cli spec new <path>` makes the hub read the file /spec-new wrote
// (the hub writes no spec) and announce it as created, with its origin; a
// path outside the project's specs is refused.
func TestRegisterSpecReadsTheWrittenFile(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t)
	ref, spy := &refresher{}, &pubSpy{}
	h := registerspec.New(spy, projects{api.Project{Slug: testProject, Path: repo, SpecsDir: "docs/specs"}}, ref, func() time.Time { return time.Unix(0, 0) })

	for _, bad := range []string{"../x.md", "README.md", "docs/specs/none.md", "/etc/passwd"} {
		if _, err := h.Handle(t.Context(), testProject, api.RegisterSpecRequest{Path: bad}); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}

	if _, err := h.Handle(t.Context(), testProject, api.RegisterSpecRequest{Path: specRel, Origin: "x"}); !errors.Is(err, domain.ErrBadOrigin) {
		t.Fatalf("bad origin: %v", err)
	}

	d, err := h.Handle(t.Context(), testProject, api.RegisterSpecRequest{Path: specRel, Origin: domain.OriginFlow})
	if err != nil || d.ID != "INK-9" || len(ref.asked) != 1 || ref.asked[0] != testProject+"/INK-9" {
		t.Fatalf("d=%+v err=%v asked=%v", d, err, ref.asked)
	}

	var data domain.SpecChangedData
	if len(spy.got) != 1 || json.Unmarshal(spy.got[0].Data, &data) != nil || data.Action != registerspec.ActionCreated ||
		data.Origin != domain.OriginFlow || data.Column != "Backlog" {
		t.Fatalf("events %+v", spy.got)
	}
}

func writeRepo(t *testing.T) string {
	t.Helper()

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs", "specs"), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{specRel, "README.md"} {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(specDoc), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return repo
}

// An id the board already holds for another file is a conflict: the hub
// does not announce the other spec as created.
func TestRegisterSpecRefusesAnIDHeldByAnotherFile(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t)
	other := "docs/specs/INK-9-other.md"

	if err := os.WriteFile(filepath.Join(repo, other), []byte(specDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	spy := &pubSpy{}
	h := registerspec.New(spy, projects{api.Project{Slug: testProject, Path: repo, SpecsDir: "docs/specs"}}, &refresher{}, func() time.Time { return time.Unix(0, 0) })

	if _, err := h.Handle(t.Context(), testProject, api.RegisterSpecRequest{Path: other}); !errors.Is(err, registerspec.ErrIDTaken) || len(spy.got) != 0 {
		t.Fatalf("err=%v events=%d", err, len(spy.got))
	}
}
