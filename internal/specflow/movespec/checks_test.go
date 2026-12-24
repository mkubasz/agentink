package movespec_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/acceptplan"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/movespec"
	"github.com/mkubasz/agentink/internal/specflow/recordcheck"
)

const (
	shopSpec = "docs/specs/INK-7-a-shop-that-opens.md"
	shopCode = "app.txt"

	guardedFlow = `{"id":"spec-flow","label":"Spec Flow","stages":[
{"id":"backlog","label":"Backlog","allowed_statuses":["todo"]},
{"id":"analyst","label":"Analyst","allowed_statuses":["doing","blocked"]},
{"id":"researcher","label":"Researcher","allowed_statuses":["doing","blocked"]},
{"id":"architect","label":"Architect","allowed_statuses":["doing","blocked"]},
{"id":"developer","label":"Developer","allowed_statuses":["doing","blocked"]},
{"id":"qa","label":"QA","allowed_statuses":["doing","blocked"]},
{"id":"done","label":"Done","allowed_statuses":["done"],"terminal":true}],
"transitions":[
{"from":"*","to":"backlog"},{"from":"*","to":"analyst"},{"from":"*","to":"researcher"},{"from":"*","to":"architect"},
{"from":"developer","to":"developer"},{"from":"qa","to":"developer"},{"from":"done","to":"developer"},
{"from":"*","to":"developer","guards":["require_accepted_plan"]},
{"from":"qa","to":"qa"},{"from":"done","to":"qa"},
{"from":"*","to":"qa","guards":["require_current_checks"]},
{"from":"*","to":"done","guards":["require_current_checks"]}],
"checks":{"gate_command":"just gate","ignore":["docs/"],"owner_places":["paid"],"exempt":["INK-9"]}}`

	shopPlan = `## Plan

- [ ] 1. The shop opens — proved by ` + "`just test`" + `

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The shop is open | local | ` + "`just open`" + ` | — |
| G2 | It is paid | paid, the owner starts it | by hand: buy bread | — |

## Log
- 2026-12-24 10:00 — spec opened
`
)

// shop is a project in a repository with one spec, and the hub's parts around it.
type shop struct {
	t       *testing.T
	repo    string
	specs   *domain.Store
	checks  *domain.Checks
	project api.Project
	move    *movespec.Handler
	record  *recordcheck.Handler
	bus     *bus.Bus
	asked   int
	stored  []string // the events, by type
}

func openShop(t *testing.T, step, flow, plan string) *shop {
	t.Helper()

	s := &shop{t: t, repo: t.TempDir(), specs: domain.NewStore(), checks: domain.NewChecks()}
	s.project = api.Project{Slug: testProject, Path: s.repo, SpecsDir: specsDir}
	s.git("init", "-q")
	s.write(shopCode, "open\n")

	if flow != "" {
		s.write(".agentink/workflow.json", flow)
	}

	s.write(shopSpec, "---\nid: INK-7\ntitle: A shop that opens\nstep: "+step+"\nstatus: doing\nupdated: 2026-12-24\n---\n<!-- spec-card -->\n\n# INK-7 — A shop that opens\n\n"+plan)
	s.git("add", ".")
	s.git("commit", "-qm", "a shop")

	log, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = log.Close() })

	b := bus.New(log, slog.New(slog.DiscardHandler))
	b.Subscribe("checks", func(_ context.Context, e eventlog.Envelope) error {
		s.stored = append(s.stored, e.Type)

		return s.checks.Apply(e)
	})

	s.move = movespec.New(b, fakeProjects{s.project}, s.specs, nil, nil, movespec.WithChecks(s.checks))
	s.record = recordcheck.New(b, fakeProjects{s.project}, s.checks, s, nil)
	s.bus = b

	return s
}

func (s *shop) git(args ...string) {
	s.t.Helper()

	cmd := exec.CommandContext(s.t.Context(), "git", append([]string{"-C", s.repo, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...) //nolint:gosec // fixed git executable in a test folder
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (s *shop) write(rel, text string) {
	s.t.Helper()

	p := filepath.Join(s.repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		s.t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) spec() string {
	s.t.Helper()

	data, err := os.ReadFile(filepath.Join(s.repo, shopSpec))
	if err != nil {
		s.t.Fatal(err)
	}

	return string(data)
}

// edit replaces text in the spec, as an actor does.
func (s *shop) edit(old, updated string) {
	s.t.Helper()

	text := s.spec()
	if !strings.Contains(text, old) {
		s.t.Fatalf("the spec has no %q", old)
	}

	s.write(shopSpec, strings.Replace(text, old, updated, 1))
}

// to moves the spec as a person does in the panel.
func (s *shop) to(column string) error {
	s.t.Helper()

	text := s.spec()

	parsed, ok := domain.ParseSpecFile(testProject, shopSpec, []byte(text), false)
	if !ok {
		s.t.Fatal("not a spec")
	}

	s.specs.UpsertSpec(testProject, parsed)

	_, err := s.move.Handle(context.Background(), testProject, "INK-7", api.MoveSpecRequest{
		SpecHash: domain.SpecHash([]byte(text)), Column: column,
	})
	if err != nil && s.spec() != text {
		s.t.Fatalf("a refused move wrote the spec:\n%s", s.spec())
	}

	return err
}

func (s *shop) mustMove(column string) {
	s.t.Helper()

	if err := s.to(column); err != nil {
		s.t.Fatalf("-> %s: %v", column, err)
	}
}

// refused is the refusal of a move.
func (s *shop) refused(column string) api.CheckRefusal {
	s.t.Helper()

	return refusalOf(s.t, s.to(column))
}

func refusalOf(t *testing.T, err error) api.CheckRefusal {
	t.Helper()

	var refused *domain.CheckRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("got %v, want a refusal", err)
	}

	return refused.Refusal
}

// confirm records that a row passed on the code as it is now.
func (s *shop) confirm(row string) {
	s.t.Helper()
	s.confirmIn(s.repo, row)
}

func (s *shop) confirmIn(folder, row string) {
	s.t.Helper()

	ctx := context.Background()

	now, err := s.record.Read(ctx, testProject, "INK-7", folder)
	if err != nil {
		s.t.Fatal(err)
	}

	i := slices.IndexFunc(now.Rows, func(r api.CheckRow) bool { return r.ID == row })
	if i < 0 {
		s.t.Fatalf("no row %s in %+v", row, now.Rows)
	}

	if _, err := s.record.Handle(ctx, testProject, "INK-7", row, api.RecordCheckRequest{
		ResultID: eventlog.NewID(time.Now()), Folder: folder, Identity: now.Rows[i].Identity,
		Basis: api.BasisRan, Outcome: api.CheckConfirmed, Fingerprint: now.Fingerprint,
	}); err != nil {
		s.t.Fatal(err)
	}
}

// Handle stands for the inbox: it takes every question.
func (s *shop) Handle(context.Context, api.AskRequest) (api.AskResponse, error) {
	s.asked++

	return api.AskResponse{QuestionID: "q" + strconv.Itoa(s.asked)}, nil
}

// ask asks the owner to waive a row and returns the question.
func (s *shop) ask(row string) string {
	s.t.Helper()

	got, err := s.record.Waive(context.Background(), testProject, "INK-7", row, api.WaiveCheckRequest{Folder: s.repo, Why: "no bread today"})
	if err != nil || got.State != api.WaiverWaiting {
		s.t.Fatalf("waive %s: %+v, %v", row, got, err)
	}

	return got.QuestionID
}

func (s *shop) allow(question string) {
	s.t.Helper()

	now := time.Now()
	if err := s.bus.Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: "AnswerConfirmed", At: now, Project: testProject, Subject: "question/" + question,
		Data: []byte(`{"fields":{"choice":{"kind":"choice","value":"B"}}}`),
	}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) count(event string) int {
	n := 0

	for _, e := range s.stored {
		if e == event {
			n++
		}
	}

	return n
}

func missing(r api.CheckRefusal) []string {
	rows := make([]string, 0, len(r.Missing))
	for _, m := range r.Missing {
		rows = append(rows, strings.TrimSpace(m.Row+" "+m.State))
	}

	return rows
}

func wantMissing(t *testing.T, r api.CheckRefusal, rows ...string) {
	t.Helper()

	if got := missing(r); !slices.Equal(got, rows) {
		t.Fatalf("missing %q, want %q: %+v", got, rows, r)
	}
}

const localOnly = "| G2 | It is paid | paid, the owner starts it | by hand: buy bread | — |\n"

// The way of a spec from Developer to its end: each move asks for what the code
// as it is now does not show, and names it.
func TestMoveSpec_ChecksGuards(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", guardedFlow, strings.Replace(shopPlan, localOnly, "", 1))
	s.mustMove("Developer")

	wantMissing(t, s.refused("QA"), "plan", "gate not run")

	s.edit("- [ ] 1.", "- [x] 1.")
	s.confirm("gate")
	s.write(shopCode, "closed\n")

	got := s.refused("QA")
	wantMissing(t, got, "gate stale")

	if m := got.Missing[0]; m.Last != api.CheckConfirmed || m.At == nil || !slices.Equal(m.ChangedFiles, []string{shopCode}) ||
		got.Error != "INK-7 -> QA needs 1 more result" || got.Guard != "require_current_checks" ||
		!slices.Equal(got.Fix, []string{"ink check run INK-7 gate"}) {
		t.Fatalf("refusal: %+v", got)
	}

	s.confirm("gate")
	s.mustMove("QA")

	got = s.refused("Done")
	wantMissing(t, got, "G1 not run")

	// A row edited after the plan was accepted has no result; one that went is missed.
	s.confirm("G1")
	s.edit("The shop is open", "The shop is open all day")
	wantMissing(t, s.refused("Done"), "G1 not run")

	s.edit("| G1 |", "| G3 |")
	wantMissing(t, s.refused("Done"), "G1", "G3 not run")

	s.edit("| G3 |", "| G1 |")
	s.confirm("G1")
	s.mustMove("Done")

	if s.count(domain.EventSpecDoneAccepted) != 1 {
		t.Fatalf("events: %v", s.stored)
	}

	// The close cuts the plan; the rows that were accepted are asked still.
	s.edit(s.spec()[strings.Index(s.spec(), "## Plan"):strings.Index(s.spec(), "## Log")], "")
	s.write("docs/notes.md", "a note\n")
	s.mustMove("Done")

	if s.count(domain.EventSpecDoneAccepted) != 1 {
		t.Fatalf("an equal acceptance was stored again: %v", s.stored)
	}

	s.write(shopCode, "open late\n")
	wantMissing(t, s.refused("Done"), "gate stale", "G1 stale")
}

// A row with the project's own command answers for the gate, as it does in the panel.
func TestMoveSpec_GateSharesResult(t *testing.T) {
	t.Parallel()

	plan := strings.Replace(strings.Replace(shopPlan, localOnly, "", 1), "`just open`", "`just gate`", 1)
	s := openShop(t, "architect", guardedFlow, strings.Replace(plan, "- [ ] 1.", "- [x] 1.", 1))
	s.mustMove("Developer")
	wantMissing(t, s.refused("QA"), "gate not run")
	s.confirm("G1")
	s.mustMove("QA")
}

// A move to Developer keeps the plan; without one nothing goes further. A spec
// that was closed and comes back starts with none.
func TestMoveSpec_PlanAccepted(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", guardedFlow, strings.Replace(shopPlan, " — proved by `just test`", "", 1))

	got := s.refused("Developer")
	wantMissing(t, got, "plan")

	if !strings.Contains(got.Missing[0].Why, "task 1 has no proof") || got.Guard != "require_accepted_plan" {
		t.Fatalf("refusal: %+v", got)
	}

	s.edit("1. The shop opens", "1. The shop opens — proved by `just test`")
	s.mustMove("Developer")
	s.mustMove("Architect")
	s.mustMove("Developer")

	if n := s.count(domain.EventSpecPlanAccepted); n != 1 {
		t.Fatalf("the same plan was stored %d times", n)
	}

	// On the way in from an earlier stage the new plan is the accepted one.
	s.mustMove("Architect")
	s.edit(localOnly, "")
	s.mustMove("Developer")

	if n := s.count(domain.EventSpecPlanAccepted); n != 2 {
		t.Fatalf("the new plan was stored %d times", n-1)
	}

	if now, err := s.record.Read(t.Context(), s.project.Slug, "INK-7", s.repo); err != nil || !slices.Equal(now.Dropped, []string{"G2"}) {
		t.Fatalf("the rows that went: %v, %v", now.Dropped, err)
	}

	s.edit("- [ ] 1.", "- [x] 1.")
	s.confirm("gate")
	s.confirm("G1")
	s.mustMove("Done")
	s.mustMove("Developer")

	got = s.refused("QA")
	if !slices.Equal(got.Fix, []string{"ink check plan INK-7 --accept"}) || got.Error != "INK-7 -> QA needs an accepted plan" {
		t.Fatalf("a reopened spec: %+v", got)
	}
}

// A row the owner let go is not asked for, and neither is an accepted row that
// went from the table with that leave. A question still open names itself.
func TestMoveSpec_WaivedRows(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", guardedFlow, strings.Replace(shopPlan, "- [ ] 1.", "- [x] 1.", 1))
	s.mustMove("Developer")
	s.confirm("gate")
	s.edit("| G1 | The shop is open | local | `just open` | — |\n", "")

	gone, paid := s.ask("G1"), s.ask("G2")
	got := s.refused("Done")
	wantMissing(t, got, "G1", "G2 not run")

	if got.Missing[0].QuestionID != gone || got.Missing[1].QuestionID != paid ||
		!slices.Equal(got.Fix, []string{
			"the owner answers the question about G1: ink answer " + gone + " --wait 5m",
			"the owner answers the question about G2: ink answer " + paid + " --wait 5m",
		}) {
		t.Fatalf("refusal: %+v", got)
	}

	s.allow(gone)
	wantMissing(t, s.refused("Done"), "G2 not run")
	s.allow(paid)
	s.mustMove("Done")

	// The acceptance keeps the waiver: the close asks for no row again.
	s.edit(s.spec()[strings.Index(s.spec(), "## Plan"):strings.Index(s.spec(), "## Log")], "")
	s.mustMove("Done")

	if n := s.count(domain.EventSpecDoneAccepted); n != 1 {
		t.Fatalf("%d acceptances: %v", n, s.stored)
	}
}

// With leave to do without a plan the spec moves as it did before there were
// guards; a plan that is there and whole leaves nothing to waive.
func TestMoveSpec_WaivedPlan(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", guardedFlow, "## Log\n- 2026-12-24 10:00 — spec opened\n")
	question := s.ask("plan")

	got := s.refused("Developer")
	if !slices.ContainsFunc(got.Fix, func(f string) bool { return strings.Contains(f, "ink answer "+question) }) ||
		slices.ContainsFunc(got.Missing, func(m api.CheckMissing) bool { return m.QuestionID != question }) {
		t.Fatalf("refusal: %+v", got)
	}

	s.allow(question)
	s.mustMove("Developer")
	s.mustMove("QA")
	s.mustMove("Done")

	if s.count(domain.EventSpecPlanAccepted)+s.count(domain.EventSpecDoneAccepted) > 0 {
		t.Fatalf("stored: %v", s.stored)
	}

	whole := openShop(t, "architect", guardedFlow, shopPlan)
	whole.mustMove("Developer")

	if _, err := whole.record.Waive(context.Background(), testProject, "INK-7", "plan", api.WaiveCheckRequest{Folder: whole.repo, Why: "too slow"}); err == nil {
		t.Fatal("an accepted plan was offered to the owner as missing")
	}
}

// Nothing is asked where no guard says so, nor of a spec that was being built
// when the guards came.
func TestMoveSpec_FreeAsBefore(t *testing.T) {
	t.Parallel()

	noPlan := "## Log\n- 2026-12-24 10:00 — spec opened\n"

	plain := openShop(t, "architect", "", noPlan)
	for _, column := range []string{"Developer", "QA", "Done", "Developer"} {
		plain.mustMove(column)
	}

	back := openShop(t, "qa", guardedFlow, noPlan)
	back.mustMove("QA")
	back.mustMove("Developer")
	back.mustMove("Backlog")

	exempt := openShop(t, "developer", strings.Replace(guardedFlow, "INK-9", "INK-7", 1), noPlan)
	exempt.mustMove("QA")
	exempt.mustMove("Done")

	for _, s := range []*shop{plain, back, exempt} {
		if s.count(domain.EventSpecPlanAccepted)+s.count(domain.EventSpecDoneAccepted) != 0 {
			t.Fatalf("a free move stored %v", s.stored)
		}
	}

	// A settings file that is wrong refuses every move, as before.
	broken := openShop(t, "qa", strings.Replace(guardedFlow, `"gate_command":"just gate",`, "", 1), noPlan)
	if err := broken.to("Developer"); !errors.Is(err, domain.ErrInvalidWorkflow) {
		t.Fatalf("no gate_command: %v", err)
	}
}

// QA and Done ask for a whole plan again: a task taken in while building needs
// its proof like the first ones.
func TestMoveSpec_PlanStaysWhole(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", guardedFlow, strings.Replace(shopPlan, localOnly, "", 1))
	s.mustMove("Developer")
	s.edit("- [ ] 1. The shop opens — proved by `just test`\n", "- [x] 1. The shop opens — proved by `just test`\n- [x] 2. The door has a bell\n")
	s.confirm("gate")
	s.confirm("G1")

	for _, column := range []string{"QA", "Done"} {
		got := s.refused(column)
		wantMissing(t, got, "plan")

		if !strings.Contains(got.Missing[0].Why, "task 2 has no proof") {
			t.Fatalf("-> %s: %+v", column, got)
		}
	}
}

// confirmed is a spec at QA with its plan accepted and every row confirmed.
func confirmed(t *testing.T) *shop {
	t.Helper()

	s := openShop(t, "architect", guardedFlow, strings.Replace(strings.Replace(shopPlan, localOnly, "", 1), "- [ ] 1.", "- [x] 1.", 1))
	s.mustMove("Developer")
	s.confirm("gate")
	s.confirm("G1")
	s.mustMove("QA")

	return s
}

func (s *shop) ready(folder string) error {
	s.t.Helper()

	_, err := acceptplan.New(s.bus, fakeProjects{s.project}, s.checks, nil).HandleReady(s.t.Context(), testProject, "INK-7",
		acceptplan.Ready{Folder: folder, For: "done", Status: "done"})

	return err
}

func (s *shop) accept(folder string) {
	s.t.Helper()

	_, err := acceptplan.New(s.bus, fakeProjects{s.project}, s.checks, nil).Handle(s.t.Context(), testProject, "INK-7", acceptplan.Command{Folder: folder})
	if err != nil {
		s.t.Fatal(err)
	}
}

// leveled is a change of the spec that is no move.
func (s *shop) leveled() {
	s.t.Helper()

	e := eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: domain.EventSpecChanged, At: time.Now().UTC(), Project: testProject, Subject: "spec/INK-7",
		Data: []byte(`{"spec_id":"INK-7","action":"level","level":"high"}`),
	}
	if err := s.bus.Publish(s.t.Context(), e); err != nil {
		s.t.Fatal(err)
	}
}

func (s *shop) read(folder string) api.SpecChecks {
	s.t.Helper()

	got, err := s.record.Read(s.t.Context(), testProject, "INK-7", folder)
	if err != nil {
		s.t.Fatal(err)
	}

	return got
}

// A yes to the close is not the close: until the spec has moved, its plan holds.
func TestMoveSpec_ReadyIsNoClose(t *testing.T) {
	t.Parallel()

	s := confirmed(t)

	for range 2 {
		if err := s.ready(s.repo); err != nil {
			t.Fatal(err)
		}
	}

	if now := s.read(s.repo); now.Closed || now.AcceptedAt == nil {
		t.Fatalf("closed %v, accepted %v", now.Closed, now.AcceptedAt)
	}

	s.mustMove("Developer")
	s.mustMove("QA")
	s.mustMove("Done")

	if now := s.read(""); !now.Closed {
		t.Fatalf("not closed: %+v", now)
	}
}

// The flow closes a spec in its worktree, where the hub sees no move, and cuts
// the plan. When it comes back there it starts with no accepted plan.
func TestMoveSpec_ReopenedInAWorktree(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	if err := s.ready(s.repo); err != nil {
		t.Fatal(err)
	}

	text := s.spec()
	s.write(shopSpec, strings.Replace(text, "| G1 | The shop is open |", "| G1 | The shop is open at night |", 1))
	s.edit("step: qa", "step: developer")

	if got := s.refused("QA"); got.Error != "INK-7 -> QA needs an accepted plan" {
		t.Fatalf("a reopened spec: %+v", got)
	}
}

// Closed in the panel, a spec that was built in a worktree is closed for whoever
// asks, and the copy in the worktree keeps its plan.
func TestMoveSpec_ClosedInThePanel(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	s.git("add", ".")
	s.git("commit", "-qm", "built")

	tree := filepath.Join(t.TempDir(), "tree")
	s.git("worktree", "add", "-q", tree)
	s.confirmIn(tree, "gate")
	s.confirmIn(tree, "G1")
	s.mustMove("Done")

	s.leveled()

	if now := s.read(""); !now.Closed || now.Folder == tree {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}

	if err := s.ready(tree); err != nil {
		t.Fatalf("the worktree's copy: %v", err)
	}

	s.mustMove("Developer")

	if got := refusalOf(t, s.ready(tree)); !strings.Contains(got.Error, "needs an accepted plan") {
		t.Fatalf("a reopened spec: %+v", got)
	}

	s.accept(tree)

	if err := s.ready(tree); err != nil {
		t.Fatalf("with a new plan: %v", err)
	}
}

// Rows can rest on code of different moments, and each names its own changes.
func TestMoveSpec_ChangesOfEachRow(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	s.write("bell.txt", "rings\n")
	s.confirm("gate")
	s.write("window.txt", "clean\n")

	changed := map[string][]string{}
	for _, row := range s.read(s.repo).Rows {
		changed[row.ID] = row.ChangedFiles
	}

	if !slices.Equal(changed["gate"], []string{"window.txt"}) || !slices.Equal(changed["G1"], []string{"bell.txt", "window.txt"}) {
		t.Fatalf("changed: %v", changed)
	}
}

// changesUnderway is a project whose settings change while a move is being decided.
type changesUnderway struct {
	fakeProjects

	reads  int
	change func()
}

func (p *changesUnderway) Get(slug string) (api.Project, error) {
	if p.reads++; p.reads == 2 {
		p.change()
	}

	return p.fakeProjects.Get(slug)
}

// What a move was allowed for is what is written, or nothing is.
func TestMoveSpec_GuardedMeanwhile(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", "", shopPlan)
	projects := &changesUnderway{fakeProjects: fakeProjects{s.project}, change: func() { s.write(".agentink/workflow.json", guardedFlow) }}
	s.move = movespec.New(s.bus, projects, s.specs, nil, nil, movespec.WithChecks(s.checks))

	if err := s.to("Developer"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("got %v, want a conflict", err)
	}
}
