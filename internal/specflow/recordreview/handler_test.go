package recordreview_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/recordreview"
)

const (
	shop     = "shop"
	shopID   = "INK-7"
	shopSpec = "docs/specs/INK-7-a-shop-that-opens.md"
	shopText = "---\nid: INK-7\ntitle: A shop that opens\nstep: developer\nstatus: doing\nupdated: 2026-12-24\n---\n" +
		"<!-- spec-card -->\n\n# INK-7 — A shop that opens\n\n## Log\n- 2026-12-24 10:00 — spec opened\n"
	nothing = `"findings":[]}`
)

type projects struct{ project api.Project }

func (p projects) Get(slug string) (api.Project, error) {
	if slug != p.project.Slug {
		return api.Project{}, errors.New("no such project")
	}

	return p.project, nil
}

// bench is a hub's part for one repository, and the rounds it stored.
type bench struct {
	t      *testing.T
	repo   string
	mux    *http.ServeMux
	stored []domain.ReviewRoundRecordedData
}

func openBench(t *testing.T) *bench {
	t.Helper()

	b := &bench{t: t, repo: t.TempDir(), mux: http.NewServeMux()}
	b.git("init", "-q")
	b.git("commit", "-q", "--allow-empty", "-m", "a shop")

	log, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = log.Close() })

	checks, events := domain.NewChecks(), bus.New(log, slog.New(slog.DiscardHandler))
	events.Subscribe("checks", func(_ context.Context, e eventlog.Envelope) error {
		var data domain.ReviewRoundRecordedData
		if err := json.Unmarshal(e.Data, &data); err != nil {
			return err
		}

		b.stored = append(b.stored, data)

		return checks.Apply(e)
	})

	h := recordreview.New(events, projects{api.Project{Slug: shop, Path: b.repo}}, checks, nil)
	b.mux.Handle("POST /{slug}/{id}", h)
	b.mux.Handle("GET /{slug}/{id}", http.HandlerFunc(h.ServeReport))

	return b
}

func (b *bench) git(args ...string) {
	b.t.Helper()

	args = append([]string{"-C", b.repo, "-c", "maintenance.auto=false", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.CommandContext(b.t.Context(), "git", args...).CombinedOutput(); err != nil { //nolint:gosec // fixed git executable in a test folder
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (b *bench) writeSpec(folder string) {
	b.t.Helper()

	p := filepath.Join(folder, filepath.FromSlash(shopSpec))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		b.t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(shopText), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) ask(want int, method, path, body string) string {
	b.t.Helper()

	rec := httptest.NewRecorder()
	b.mux.ServeHTTP(rec, httptest.NewRequestWithContext(b.t.Context(), method, path, strings.NewReader(body)))

	if rec.Code != want {
		b.t.Fatalf("%s %s %s: %d %s, want %d", method, path, body, rec.Code, rec.Body, want)
	}

	return rec.Body.String()
}

// hand sends a round from a folder; rest is the body after the folder.
func (b *bench) hand(want int, folder, rest string) string {
	b.t.Helper()

	return b.ask(want, http.MethodPost, "/shop/INK-7", `{"folder":"`+folder+`",`+rest)
}

// A round is stored once however often it is sent, and a newer word replaces it.
func TestRecordReview_StoresEachWordOnce(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.writeSpec(b.repo)

	const round = `"round":1,"scope":"full","model":"opus","findings":[{"id":"1","severity":"should","title":"the door","where":"app.txt:1","outcome":"open"}]}`

	first := b.hand(http.StatusOK, b.repo, round)
	if again := b.hand(http.StatusOK, b.repo, round); again != first || len(b.stored) != 1 {
		t.Fatalf("stored %d, answers %s and %s", len(b.stored), first, again)
	}

	if fixed := b.hand(http.StatusOK, b.repo, strings.Replace(round, `"open"`, `"fixed"`, 1)); len(b.stored) != 2 || !strings.Contains(fixed, `"right":1`) {
		t.Fatalf("stored %d, %s", len(b.stored), fixed)
	}

	if got := b.ask(http.StatusOK, http.MethodGet, "/shop/INK-7", ""); !strings.Contains(got, `"right":1`) {
		t.Fatalf("read back: %s", got)
	}
}

// A spec being built may lie in a worktree only.
func TestRecordReview_InAWorktree(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	tree := filepath.Join(t.TempDir(), "tree")
	b.git("worktree", "add", "-q", tree)
	b.writeSpec(tree)

	const round = `"round":1,"scope":"full","model":"opus",` + nothing

	b.hand(http.StatusOK, tree, round)
	b.hand(http.StatusNotFound, b.repo, round)
	b.hand(http.StatusBadRequest, t.TempDir(), round)
	b.ask(http.StatusNotFound, http.MethodPost, "/other/INK-7", `{"folder":"`+tree+`",`+round)
}

func TestRecordReview_KeepsNoSecret(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.writeSpec(b.repo)

	secret := "ghp_" + strings.Repeat("a1B2", 9)
	b.hand(http.StatusOK, b.repo, `"round":1,"scope":"full","model":"`+secret+`","findings":[{"id":"`+secret+`","severity":"note","title":"has `+secret+`","where":"at `+secret+`","outcome":"open"}]}`)

	if f := b.stored[0].Findings[0]; strings.Contains(b.stored[0].Model+f.ID+f.Title+f.Where, secret) || !strings.HasPrefix(f.Title, "has ") || !strings.HasPrefix(f.Where, "at ") {
		t.Fatalf("stored: %+v", f)
	}
}

func TestRecordReview_Limits(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.writeSpec(b.repo)

	findings := make([]api.ReviewFinding, 200)
	for i := range findings {
		findings[i] = api.ReviewFinding{ID: strconv.Itoa(i), Title: "t", Severity: api.SeverityNote, Outcome: api.FindingOpen}
	}

	all, err := json.Marshal(findings)
	if err != nil {
		t.Fatal(err)
	}

	b.hand(http.StatusOK, b.repo, `"round":1,"scope":"full","model":"opus","findings":`+string(all)+`}`)
	b.hand(http.StatusBadRequest, b.repo, `"round":0,"scope":"full","model":"opus",`+nothing)
	b.hand(http.StatusBadRequest, b.repo, `"round":2,"scope":"full","model":"opus","findings":[{"title":"t","severity":"note","outcome":"open"}]}`)

	name, text := strings.Repeat("n", 101), strings.Repeat("ż", 501)
	for _, long := range []string{
		`"model":"` + name + `","findings":[]}`,
		`"model":"opus","findings":[{"id":"` + name + `","title":"t","severity":"note","outcome":"open"}]}`,
		`"model":"opus","findings":[{"id":"1","title":"` + text + `","severity":"note","outcome":"open"}]}`,
		`"model":"opus","findings":[{"id":"1","title":"t","where":"` + text + `","severity":"note","outcome":"open"}]}`,
	} {
		b.hand(http.StatusBadRequest, b.repo, `"round":2,"scope":"full",`+long)
	}

	b.hand(http.StatusOK, b.repo, `"round":2,"scope":"full","model":"`+name[1:]+`","findings":[{"id":"`+name[1:]+`","title":"`+text[len("ż"):]+`","where":"`+text[len("ż"):]+`","severity":"note","outcome":"open"}]}`)

	if len(b.stored) != 2 {
		t.Fatalf("a refused round is stored: %+v", b.stored)
	}
}
