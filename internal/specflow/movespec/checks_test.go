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
	"github.com/mkubasz/agentink/internal/specflow/recordreview"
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
	judged  string   // the checkout a move names; empty as from the panel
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

	cmd := exec.CommandContext(s.t.Context(), "git", append([]string{"-C", s.repo, "-c", "maintenance.auto=false", "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...) //nolint:gosec // fixed git executable in a test folder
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
func (s *shop) to(column string) error { return s.toAs(column, "") }

func (s *shop) toAs(column, status string) error {
	s.t.Helper()

	text := s.spec()

	parsed, ok := domain.ParseSpecFile(testProject, shopSpec, []byte(text), false)
	if !ok {
		s.t.Fatal("not a spec")
	}

	s.specs.UpsertSpec(testProject, parsed)

	_, err := s.move.Handle(context.Background(), testProject, "INK-7", api.MoveSpecRequest{
		SpecHash: domain.SpecHash([]byte(text)), Column: column, Status: status, Folder: s.judged,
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
	s.recordIn(folder, row, api.CheckConfirmed, 0)
}

// recordIn stands for a run of the row in the folder.
func (s *shop) recordIn(folder, row, outcome string, exit int) {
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
		Basis: api.BasisRan, Outcome: outcome, ExitCode: exit, Fingerprint: now.Fingerprint,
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
	s.flowMoves(s.repo, domain.StatusDone, domain.StatusDoing)

	if s.count(domain.EventSpecDoneAccepted) != 1 {
		t.Fatalf("events: %v", s.stored)
	}

	// The close cuts the plan; the rows that were accepted are asked still.
	s.edit(s.spec()[strings.Index(s.spec(), "## Plan"):strings.Index(s.spec(), "## Log")], "")
	s.write("docs/notes.md", "a note\n")

	for range 2 {
		if err := s.ready(s.repo); err != nil {
			t.Fatal(err)
		}
	}

	if s.count(domain.EventSpecDoneAccepted) != 2 { // the move there, and those within it
		t.Fatalf("an equal acceptance was stored again: %v", s.stored)
	}

	s.write(shopCode, "open late\n")
	wantMissing(t, refusalOf(t, s.ready(s.repo)), "gate stale", "G1 stale")
	wantMissing(t, s.refused("Done"), "gate stale", "G1 stale")
	s.confirm("gate")
	s.confirm("G1")
	s.mustMove("Done")
	s.mustBeClosed(true)
}

// A spec that is over in one last stage is judged on its way to another.
func TestMoveSpec_BetweenTwoLastStages(t *testing.T) {
	t.Parallel()

	dropped := `"terminal":true},{"id":"dropped","label":"Dropped","allowed_statuses":["done"],"terminal":true}],`
	flow := strings.NewReplacer(
		`"terminal":true}],`, dropped,
		`"transitions":[`, `"transitions":[{"from":"*","to":"dropped"},`,
	).Replace(guardedFlow)
	s := openShop(t, "developer", flow, strings.Replace(shopPlan, localOnly, "", 1))
	s.mustMove("Dropped")

	if got := s.refused("Done"); !strings.Contains(got.Error, noPlan) {
		t.Fatalf("refusal: %+v", got)
	}

	// The second close is one of its own. It rests on a worktree, and is written
	// in the project's folder as any move of the hub.
	s.accept(s.repo)
	s.judged = s.worktree()
	s.mustMove("Done")

	if now := s.read(""); !now.Closed || now.Folder == s.judged {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}

	s.judged = ""
	s.mustMove("Developer")

	if got := s.refused("QA"); !strings.Contains(got.Error, noPlan) {
		t.Fatalf("the plan outlived its close: %+v", got)
	}
}

// Taken back by its status alone, a spec leaves its last stage no longer done.
func TestMoveSpec_ReopenedInTwoMoves(t *testing.T) {
	t.Parallel()

	flow := strings.Replace(guardedFlow, `"allowed_statuses":["done"]`, `"allowed_statuses":["done","doing"]`, 1)
	s := openShop(t, "architect", flow, strings.Replace(strings.Replace(shopPlan, localOnly, "", 1), "- [ ] 1.", "- [x] 1.", 1))
	s.mustMove("Developer")
	s.confirm("gate")
	s.confirm("G1")
	s.mustMove("QA")
	tree := s.worktree()
	s.merged(tree)

	if err := s.toAs("Done", domain.StatusDoing); err != nil {
		t.Fatal(err)
	}

	s.mustMove("Developer")

	if now := s.read(""); now.Closed || now.Folder == tree {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}

	if got := s.refused("QA"); !slices.Equal(got.Fix, []string{"ink check plan INK-7 --accept"}) {
		t.Fatalf("refusal: %+v", got)
	}
}

// A merged spec that the hub takes back is worked on in the project's own folder,
// though the worktree of the close is still there.
func TestMoveSpec_MergedAndReopened(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.merged(tree)
	s.mustMove("Developer")

	if now := s.read(""); now.Closed || now.Folder == tree {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}

	if got := s.refused("QA"); !slices.Equal(got.Fix, []string{"ink check plan INK-7 --accept"}) {
		t.Fatalf("refusal: %+v", got)
	}

	s.mustMove("Architect")
	s.edit("## Log", nextPlan+"## Log")
	s.mustMove("Developer")

	if now := s.read(tree); !now.Closed || len(now.Rows) != 2 {
		t.Fatalf("the worktree no longer shows the close: %+v", now)
	}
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
	s.flowMoves(s.repo, domain.StatusDone, domain.StatusDoing)

	// The acceptance keeps the waiver: the close asks for no row again.
	s.cut()
	s.flowMoves(s.repo, domain.StatusDone, domain.StatusDone)

	if n := s.count(domain.EventSpecDoneAccepted); n != 2 {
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

	bare := "## Log\n- 2026-12-24 10:00 — spec opened\n"

	plain := openShop(t, "architect", "", bare)
	for _, column := range []string{"Developer", "QA", "Done", "Developer"} {
		plain.mustMove(column)
	}

	back := openShop(t, "qa", guardedFlow, bare)
	back.mustMove("QA")
	back.mustMove("Developer")
	back.mustMove("Backlog")

	exempt := openShop(t, "developer", strings.Replace(guardedFlow, "INK-9", "INK-7", 1), bare)
	exempt.mustMove("QA")
	exempt.mustMove("Done")

	for _, s := range []*shop{plain, back, exempt} {
		if s.count(domain.EventSpecPlanAccepted)+s.count(domain.EventSpecDoneAccepted) != 0 {
			t.Fatalf("a free move stored %v", s.stored)
		}
	}

	// A settings file that is wrong refuses every move, as before.
	broken := openShop(t, "qa", strings.Replace(guardedFlow, `"gate_command":"just gate",`, "", 1), bare)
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

func (s *shop) ready(folder string) error { return s.readyAs(folder, domain.StatusDone) }

func (s *shop) readyAs(folder, status string) error {
	s.t.Helper()

	_, err := acceptplan.New(s.bus, fakeProjects{s.project}, s.checks, nil).HandleReady(s.t.Context(), testProject, "INK-7",
		acceptplan.Ready{Folder: folder, For: domain.StatusDone, Status: status})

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

// cut takes the plan out of the spec, as the close does.
func (s *shop) cut() {
	s.t.Helper()
	s.edit(s.spec()[strings.Index(s.spec(), "## Plan"):strings.Index(s.spec(), "## Log")], "")
}

// in does something in another folder than the project's own.
func (s *shop) in(folder string, do func()) {
	own := s.repo
	s.repo = folder

	do()

	s.repo = own
}

// worktree is one of the project's, where every row is confirmed as well.
func (s *shop) worktree() string {
	s.t.Helper()
	s.git("add", ".")
	s.git("commit", "-qm", "built")

	tree := filepath.Join(s.t.TempDir(), "tree")
	s.git("worktree", "add", "-q", tree)
	s.confirmIn(tree, "gate")
	s.confirmIn(tree, "G1")

	return tree
}

// flowCloses does in the folder what the flow does: Done with the plan whole, the
// plan cut, then the status.
func (s *shop) flowCloses(folder string) {
	s.t.Helper()

	s.in(folder, func() {
		if err := s.readyAs(folder, domain.StatusDoing); err != nil {
			s.t.Fatal(err)
		}

		s.edit("step: qa", "step: done")
		s.cut()

		if err := s.ready(folder); err != nil {
			s.t.Fatal(err)
		}

		s.edit("status: doing", "status: done")
	})
}

func (s *shop) mustBeClosed(want bool) {
	s.t.Helper()

	now := s.read(s.repo)
	if now.Closed != want {
		s.t.Fatalf("closed %v, want %v: %+v", now.Closed, want, now.Rows)
	}

	for _, r := range now.Rows {
		if want && r.State != api.CheckConfirmed {
			s.t.Fatalf("closed with %s %s", r.ID, r.State)
		}
	}
}

const noPlan = "needs an accepted plan"

// readyFor asks as the flow does before each of its own moves.
func (s *shop) readyFor(folder, step, status string) error {
	s.t.Helper()

	_, err := acceptplan.New(s.bus, fakeProjects{s.project}, s.checks, nil).HandleReady(s.t.Context(), testProject, "INK-7",
		acceptplan.Ready{Folder: folder, For: step, Status: status})

	return err
}

// flowMoves makes one move as the flow does: it asks, then writes the file.
func (s *shop) flowMoves(folder, step, status string) {
	s.t.Helper()

	if err := s.readyFor(folder, step, status); err != nil {
		s.t.Fatal(err)
	}

	s.in(folder, func() { s.stands(step, status) })
}

// stands writes where the spec stands, as the flow does with no hub.
func (s *shop) stands(step, status string) {
	s.t.Helper()

	was := s.spec()
	head, rest, ok := strings.Cut(was, "step: ")
	_, tail, found := strings.Cut(rest, "\nstatus: ")

	if !ok || !found {
		s.t.Fatal("the spec does not say where it stands")
	}

	_, tail, _ = strings.Cut(tail, "\n")
	s.write(shopSpec, head+"step: "+step+"\nstatus: "+status+"\n"+tail)
}

// next is a new worktree, made after the spec was closed and merged.
func (s *shop) next() string {
	s.t.Helper()

	tree := filepath.Join(s.t.TempDir(), "next")
	s.git("worktree", "add", "-q", tree)

	return tree
}

const nextPlan = "## Plan\n\n- [ ] 1. The shop sells — proved by `just sell`\n\n| # | Behaviour | Where | Command | Result |\n" +
	"|---|---|---|---|---|\n| G5 | It sells | local | `just sell` | — |\n\n"

// Whoever closed a spec and wherever, in a checkout made later its old plan holds
// no more: it asks for a new one, and the new one owes nothing to the old.
func TestMoveSpec_ReopenedElsewhere(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(*shop){
		"by the hub":                      func(s *shop) { s.mustMove("Done") },
		"by the flow in its own folder":   func(s *shop) { s.flowCloses(s.repo) },
		"by the flow in a worktree":       func(s *shop) { s.merged(s.worktree()) },
		"by the flow in one that is gone": func(s *shop) { tree := s.worktree(); s.merged(tree); s.git("worktree", "remove", "--force", tree) },
	} {
		s := confirmed(t)
		whole := s.spec()

		end(s)
		s.mustBeClosed(true)

		s.git("add", ".")
		s.git("commit", "--allow-empty", "-qm", "closed")

		tree := s.next()
		if err := s.readyFor(tree, "developer", domain.StatusDoing); err != nil {
			t.Fatalf("closed %s: back to work: %v", name, err)
		}

		s.in(tree, func() {
			s.write(shopSpec, whole)
			s.stands("developer", domain.StatusDoing)
		})

		if got := refusalOf(t, s.readyFor(tree, "qa", domain.StatusDoing)); !strings.Contains(got.Error, noPlan) {
			t.Fatalf("closed %s, with the old plan: %+v", name, got)
		}

		s.in(tree, func() {
			s.cut()
			s.edit("## Log", nextPlan+"## Log")
		})
		s.accept(tree)

		if now := s.read(tree); now.Closed || now.AcceptedAt == nil || len(now.Dropped) > 0 {
			t.Fatalf("closed %s, with a new plan: %+v", name, now)
		}

		s.mustBeClosed(true)
	}
}

// merged closes the spec in the worktree as the flow does and takes it over.
func (s *shop) merged(tree string) {
	s.t.Helper()
	s.flowCloses(tree)
	s.in(tree, func() {
		s.git("add", ".")
		s.git("commit", "-qm", "closed")
	})
	s.git("merge", "-q", "tree")
}

// A free move of the card that stayed behind leaves the flow's close as it was.
func TestMoveSpec_StaleCardAfterAClose(t *testing.T) {
	t.Parallel()

	for _, status := range []string{domain.StatusDoing, "blocked"} {
		s := confirmed(t)
		tree := s.worktree()
		s.flowCloses(tree)

		if err := s.toAs("QA", status); err != nil {
			t.Fatal(err)
		}

		if now := s.read(tree); !now.Closed || len(now.Rows) != 2 {
			t.Fatalf("a move to QA/%s undid the close: %+v", status, now)
		}

		if err := s.ready(tree); err != nil {
			t.Fatalf("the close asked again: %v", err)
		}
	}
}

// To Done it cannot go on its own: the refusal names the folder with the close.
func TestMoveSpec_StaleCardToDone(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.flowCloses(tree)

	got := s.refused("Done")
	if len(got.Missing) != 1 || !strings.Contains(got.Missing[0].Why, "closed in "+s.read(tree).Folder) {
		t.Fatalf("missing %+v", got.Missing)
	}

	if len(got.Fix) != 1 || !strings.Contains(got.Fix[0], "merge") {
		t.Fatalf("fix %v", got.Fix)
	}
}

// Closed again with leave to do without a plan, by the flow or in the panel, a
// spec does not show the rows of the flow's close before.
func TestMoveSpec_FlowClosedAgainWithoutAPlan(t *testing.T) {
	t.Parallel()

	const byFlow = "by the flow"

	for name, end := range map[string]func(s *shop, tree string){
		byFlow: func(s *shop, tree string) {
			s.flowMoves(tree, "qa", domain.StatusDoing)
			s.flowMoves(tree, domain.StatusDone, domain.StatusDoing)
			s.flowMoves(tree, domain.StatusDone, domain.StatusDone)
			s.flowMoves(tree, domain.StatusDone, domain.StatusDone)
		},
		"in the panel": func(s *shop, _ string) {
			s.write(shopCode, "all is new\n")
			s.mustMove("Done")
		},
	} {
		s := confirmed(t)
		tree := s.worktree()
		s.flowCloses(tree)
		yeses := s.count(domain.EventSpecDoneAccepted)

		s.in(tree, func() {
			s.stands("developer", domain.StatusDoing)
			s.allow(s.ask("plan"))
			s.write(shopCode, "all is new\n")
		})
		end(s, tree)

		folder := s.repo
		if name == byFlow {
			folder, yeses = tree, yeses+1
		}

		if now := s.read(folder); now.Closed {
			t.Fatalf("%s: shows the close before: %+v", name, now.Rows)
		}

		if n := s.count(domain.EventSpecDoneAccepted); n != yeses {
			t.Fatalf("%s: %d acceptances, want %d", name, n, yeses)
		}
	}
}

// A plan accepted at Done holds after it when the hub never stored a close.
func TestMoveSpec_PlanAcceptedAtDone(t *testing.T) {
	t.Parallel()

	s := openShop(t, domain.StatusDone, guardedFlow, strings.Replace(strings.Replace(shopPlan, localOnly, "", 1), "- [ ] 1.", "- [x] 1.", 1))
	s.stands(domain.StatusDone, domain.StatusDone)
	s.accept(s.repo)
	s.mustMove("Developer")
	s.confirm("gate")
	s.mustMove("QA")
}

// After a close by the hub its own folder answers, also when a result comes from
// a worktree later, until there is a new plan. From then on the plan's does.
func TestMoveSpec_ResultAfterAPanelClose(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.confirmIn(tree, "G1")

	if now := s.read(""); !now.Closed {
		t.Fatalf("read in %s", now.Folder)
	}

	s.confirm("G1") // so that the plan is the only thing newer in the worktree
	s.accept(tree)

	if now := s.read(""); filepath.Base(now.Folder) != "tree" {
		t.Fatalf("read in %s after the new plan", now.Folder)
	}
}

// Red in the worktree before the new plan was accepted there, the gate stops the
// card in the panel too.
func TestMoveSpec_RedBeforeTheNewPlan(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.mustMove("Developer")
	s.in(tree, func() {
		s.stands("developer", domain.StatusDoing)
		s.write(shopCode, "all is new\n")
	})
	s.recordIn(tree, "gate", api.CheckFailed, 1)
	s.accept(tree)

	if got := s.refused("QA"); got.Missing[0].State != api.CheckFailed {
		t.Fatalf("missing %+v", got.Missing)
	}
}

// Saved again with a note, a card that is done asks for nothing, stores nothing,
// and leaves the close and the next plan alone.
func TestMoveSpec_NoteOnADoneCard(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(*shop){
		"by the hub":  func(s *shop) { s.mustMove("Done") },
		"by the flow": func(s *shop) { s.flowCloses(s.repo) },
	} {
		s := confirmed(t)
		tree := s.worktree()

		end(s)

		was := s.read(s.repo)
		s.in(tree, func() {
			s.stands("developer", domain.StatusDoing)
			s.edit("The shop is open |", "The shop is open at night |")
		})
		s.accept(tree)
		s.confirmIn(tree, "gate")
		s.confirmIn(tree, "G1")

		yeses := s.count(domain.EventSpecDoneAccepted)

		s.write(shopCode, "changed since\n")
		s.mustMove("Done")

		if n := s.count(domain.EventSpecDoneAccepted); n != yeses {
			t.Fatalf("%s: %d acceptances, want %d", name, n, yeses)
		}

		if now := s.read(s.repo); !now.Closed || !now.AcceptedAt.Equal(*was.AcceptedAt) || now.Rows[1].Behaviour != "The shop is open" {
			t.Fatalf("%s: the closed card shows %+v", name, now)
		}

		if err := s.readyFor(tree, "qa", domain.StatusDoing); err != nil {
			t.Fatalf("%s: the next plan ended: %v", name, err)
		}
	}
}

// Closed by the flow with no plan ever accepted, a spec keeps its computed rows.
func TestMoveSpec_FlowClosedWithNoPlanEver(t *testing.T) {
	t.Parallel()

	exempt := openShop(t, "developer", strings.Replace(guardedFlow, "INK-9", "INK-7", 1), shopPlan)
	exempt.confirm("gate")

	waived := openShop(t, "developer", guardedFlow, shopPlan)
	waived.cut()
	waived.allow(waived.ask("plan"))
	waived.confirm("gate")

	for name, s := range map[string]*shop{"exempt": exempt, "waived": waived} {
		before := len(s.read(s.repo).Rows)

		s.flowMoves(s.repo, "qa", domain.StatusDoing)
		s.flowMoves(s.repo, domain.StatusDone, domain.StatusDoing)
		s.flowMoves(s.repo, domain.StatusDone, domain.StatusDone)

		if now := s.read(s.repo); now.Closed || len(now.Rows) != before {
			t.Fatalf("%s: closed %v with %d rows, want %d", name, now.Closed, len(now.Rows), before)
		}
	}
}

// A close by the flow is read where it was made.
func TestMoveSpec_ReadWhereTheFlowClosed(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.flowCloses(tree)

	if now := s.read(""); !now.Closed || filepath.Base(now.Folder) != "tree" {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}
}

// A closed spec shows the plan it was closed with, not one accepted since.
func TestMoveSpec_ClosedShowsItsOwnPlan(t *testing.T) {
	t.Parallel()

	for _, stage := range []string{"developer", domain.StatusDone} {
		s := confirmed(t)
		tree := s.worktree()
		was := s.read(s.repo).AcceptedAt
		s.mustMove("Done")
		s.in(tree, func() {
			s.stands(stage, domain.StatusDone)
			s.cut()
			s.edit("## Log", nextPlan+"## Log")
		})
		s.accept(tree)

		if now := s.read(s.repo); !now.AcceptedAt.Equal(*was) || len(now.Dropped) > 0 {
			t.Fatalf("accepted at %v, want %v; dropped %v", now.AcceptedAt, was, now.Dropped)
		}
	}
}

// Closed a second time at one go, a spec shows what that yes was given for, and
// only in the folder it was given for.
func TestMoveSpec_ClosedAgainAtOneGo(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.in(tree, func() { s.edit("The shop is open |", "The shop is open at night |") })
	s.accept(tree)
	s.confirmIn(tree, "G1")

	if err := s.ready(tree); err != nil {
		t.Fatal(err)
	}

	s.in(tree, func() { s.stands(domain.StatusDone, domain.StatusDone) })

	for folder, want := range map[string]string{tree: "The shop is open at night", s.repo: "The shop is open"} {
		if now := s.read(folder); !now.Closed || now.Rows[1].Behaviour != want {
			t.Fatalf("%s: closed %v with %+v, want %q", folder, now.Closed, now.Rows, want)
		}
	}

	// The card that the hub takes back is the one closed before.
	s.in(tree, func() { s.stands("qa", domain.StatusDoing) })
	s.mustMove("Developer")

	if err := s.ready(tree); err != nil {
		t.Fatalf("the new plan in the worktree: %v", err)
	}
}

// Let through in the panel, a spec is read in the project's own folder.
func TestMoveSpec_ReadWhereItWasLetThrough(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.cut()
	s.allow(s.ask("plan"))
	s.mustMove("Done")

	if now := s.read(""); now.Folder != s.read(s.repo).Folder || now.Folder == s.read(tree).Folder {
		t.Fatalf("read in %s", now.Folder)
	}
}

// The way into the last stage without a plan is not the close yet.
func TestMoveSpec_LetThroughBeforeTheClose(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	s.cut()
	s.allow(s.ask("plan"))
	s.stands(domain.StatusDone, domain.StatusDoing)

	for i, status := range []string{domain.StatusDoing, domain.StatusDone, domain.StatusDone} {
		if err := s.readyAs(s.repo, status); err != nil {
			t.Fatal(err)
		}

		if n, want := s.count(domain.EventSpecDoneAccepted), min(i, 1); n != want {
			t.Fatalf("%d acceptances after done/%s, want %d", n, status, want)
		}
	}
}

// An exempt spec needs no plan after a close either. Once it is not exempt, it is
// told that it never had one.
func TestMoveSpec_ExemptAfterAClose(t *testing.T) {
	t.Parallel()

	s := openShop(t, "developer", strings.Replace(guardedFlow, "INK-9", "INK-7", 1), shopPlan)
	s.mustMove("Done")
	s.mustMove("Developer")
	s.mustMove("QA")
	s.mustMove("Done")
	s.mustBeClosed(false)
	s.mustMove("Developer")
	s.write(".agentink/workflow.json", guardedFlow)

	if got := s.refused("QA"); got.Missing[0].Why != "no plan is accepted" {
		t.Fatalf("missing %+v", got.Missing)
	}

	s = confirmed(t)
	s.mustMove("Done")
	s.mustMove("Developer")
	s.write(".agentink/workflow.json", strings.Replace(guardedFlow, "INK-9", "INK-7", 1))
	s.mustMove("QA")
}

// A yes to the close is not the close: until the spec has moved, its plan holds.
func TestMoveSpec_ReadyIsNoClose(t *testing.T) {
	t.Parallel()

	s := confirmed(t)

	for range 3 {
		if err := s.ready(s.repo); err != nil {
			t.Fatal(err)
		}
	}

	if n := s.count(domain.EventSpecDoneAccepted); n != 1 {
		t.Fatalf("the same yes was stored %d times", n)
	}

	if now := s.read(s.repo); now.Closed || now.AcceptedAt == nil {
		t.Fatalf("closed %v, accepted %v", now.Closed, now.AcceptedAt)
	}

	s.mustMove("Developer")
	s.mustMove("QA")
	s.mustMove("Done")
	s.mustBeClosed(true)
}

// So it is for a table that is no longer the accepted one: a row in other words,
// a row the owner let go. A row that goes after the yes is still missed.
func TestMoveSpec_ReadyOfAChangedTable(t *testing.T) {
	t.Parallel()

	const lit = "| G2 | It is lit | local | `just lit` | — |\n"

	open := func() *shop {
		s := openShop(t, "architect", guardedFlow, strings.Replace(strings.Replace(shopPlan, "- [ ] 1.", "- [x] 1.", 1), localOnly, lit, 1))
		s.mustMove("Developer")
		s.confirm("gate")
		s.edit("The shop is open |", "The shop is open all day |")
		s.confirm("G1")

		return s
	}
	twice := func(s *shop) {
		t.Helper()

		for range 2 {
			if err := s.ready(s.repo); err != nil {
				t.Fatal(err)
			}
		}
	}

	s := open()
	s.confirm("G2")
	twice(s)
	s.edit(lit, "")
	wantMissing(t, s.refused("Done"), "G2")

	if _, err := acceptplan.New(s.bus, fakeProjects{s.project}, s.checks, nil).Handle(t.Context(), testProject, "INK-7", acceptplan.Command{Folder: s.repo}); err == nil {
		t.Fatal("a plan without G2 was accepted")
	}

	s = open()
	s.edit(lit, "")
	s.allow(s.ask("G2"))
	twice(s)

	tree := s.worktree()
	s.mustMove("Done")

	if got := refusalOf(t, s.ready(tree)); !strings.Contains(got.Error, noPlan) {
		t.Fatalf("the worktree's copy: %+v", got)
	}
}

// The flow closes a spec in its worktree, where the hub sees no move. No copy that
// stands before Done goes on with that plan, also with the old text put back.
func TestMoveSpec_ReopenedInAWorktree(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	whole := s.spec()
	s.flowCloses(tree)

	if now := s.read(tree); !now.Closed {
		t.Fatalf("not closed: %+v", now)
	}

	s.in(tree, func() { s.write(shopSpec, whole) })

	if got := refusalOf(t, s.ready(tree)); !strings.Contains(got.Error, noPlan) {
		t.Fatalf("a reopened spec: %+v", got)
	}

	if now := s.read(s.repo); now.AcceptedAt != nil {
		t.Fatal("the copy that stayed behind kept its plan")
	}

	s.accept(tree)

	if err := s.ready(tree); err != nil {
		t.Fatalf("with a new plan: %v", err)
	}
}

// The yes to the last move is stored though the hub heard the same one before the
// spec stood there, or closed the spec itself in its own folder.
func TestMoveSpec_ClosedByTheFlowAsWell(t *testing.T) {
	t.Parallel()

	for name, before := range map[string]func(s *shop, tree string){
		"asked at QA": func(s *shop, tree string) {
			if err := s.ready(tree); err != nil {
				t.Fatal(err)
			}

			s.in(tree, func() { s.edit("step: qa", "step: done") })
		},
		"closed by the hub": func(s *shop, tree string) {
			s.mustMove("Done")
			s.in(tree, func() { s.edit("step: qa", "step: done") })
		},
		"closed in the project's folder too": func(s *shop, tree string) {
			s.mustMove("Done")
			s.flowMoves(s.repo, domain.StatusDone, domain.StatusDoing)
			s.flowMoves(s.repo, domain.StatusDone, domain.StatusDone)
			s.in(tree, func() { s.edit("step: qa", "step: done") })
		},
	} {
		s := confirmed(t)
		tree, whole := s.worktree(), s.spec()
		before(s, tree)

		if err := s.ready(tree); err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		s.in(tree, func() { s.write(shopSpec, whole) })

		if err := s.ready(tree); err == nil || !strings.Contains(err.Error(), noPlan) {
			t.Fatalf("%s: got %v, want a refusal; yeses %d", name, err, s.count(domain.EventSpecDoneAccepted))
		}
	}
}

// The hub's own move back opens a spec again, whoever closed it and however.
func TestMoveSpec_ReopenedByTheHub(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(*shop){
		"by the hub":  func(s *shop) { s.mustMove("Done") },
		"by the flow": func(s *shop) { s.flowCloses(s.repo) },
		"at one go": func(s *shop) {
			if err := s.ready(s.repo); err != nil {
				t.Fatal(err)
			}

			s.edit("step: qa\nstatus: doing", "step: done\nstatus: done")
		},
		"in a worktree": func(s *shop) { s.flowCloses(s.worktree()) },
	} {
		s := confirmed(t)
		whole := strings.Replace(s.spec(), "step: qa", "step: developer", 1)
		end(s)
		s.mustMove("Developer")
		s.write(shopSpec, whole)

		if got := refusalOf(t, s.ready(s.repo)); !strings.Contains(got.Error, noPlan) {
			t.Fatalf("closed %s: %+v", name, got)
		}
	}
}

// A spec in its last stage that is not done yet can go back with its plan.
func TestMoveSpec_BackBeforeTheClose(t *testing.T) {
	t.Parallel()

	s := openShop(t, "architect", strings.Replace(guardedFlow, `"allowed_statuses":["done"]`, `"allowed_statuses":["doing","done"]`, 1),
		strings.Replace(strings.Replace(shopPlan, localOnly, "", 1), "- [ ] 1.", "- [x] 1.", 1))
	s.mustMove("Developer")
	s.confirm("gate")
	s.confirm("G1")

	for range 2 { // from the stage before, and again when it stands there
		if err := s.readyAs(s.repo, domain.StatusDoing); err != nil {
			t.Fatal(err)
		}

		s.write(shopSpec, strings.Replace(s.spec(), "step: developer", "step: done", 1))
	}

	s.mustMove("Developer")

	if err := s.toAs("Done", domain.StatusDoing); err != nil {
		t.Fatal(err)
	}

	s.mustMove("Developer")
	s.mustMove("QA")
}

// Closed in the panel, a spec that was built in a worktree is closed for whoever
// asks, and stays so while the copy in the worktree goes on with a new plan.
func TestMoveSpec_ClosedInThePanel(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.leveled()
	s.write("other.txt", "the project went on\n")

	if now := s.read(""); !now.Closed || now.Folder == tree {
		t.Fatalf("closed %v in %s", now.Closed, now.Folder)
	}

	if err := s.readyAs(tree, domain.StatusDoing); err == nil {
		t.Fatal("the worktree's copy goes on with no new plan")
	}

	s.accept(tree)
	s.mustBeClosed(true)
	s.flowCloses(tree)
	s.mustBeClosed(true)
	s.mustMove("Developer")

	if got := s.refused("QA"); !strings.Contains(got.Error, noPlan) {
		t.Fatalf("a reopened spec: %+v", got)
	}
}

// A plan accepted in the worktree meanwhile leaves the close as it was, and is
// the one that holds when the spec comes back.
func TestMoveSpec_NextPlanOfAClosedSpec(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.write("other.txt", "the project went on\n")
	s.in(tree, func() { s.edit("The shop is open |", "The shop is open at night |") })
	s.accept(tree)
	s.mustBeClosed(true)
	s.mustMove("Developer")
	s.confirmIn(tree, "G1")

	if err := s.ready(tree); err != nil {
		t.Fatalf("with the plan accepted meanwhile: %v", err)
	}
}

// The flow's close judges the rows it asked about, not those of an earlier close.
func TestMoveSpec_TheCloseReadsItsOwnRows(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	s.mustMove("Done")
	s.in(tree, func() { s.edit("The shop is open |", "The shop is open at night |") })
	s.accept(tree)
	s.confirmIn(tree, "G1")
	s.flowCloses(tree)

	if got := s.read(tree).Rows[1].Behaviour; got != "The shop is open at night" {
		t.Fatalf("closed with the row %q", got)
	}
}

// Closed again with leave to do without a plan, a spec does not show the rows of
// the close before.
func TestMoveSpec_ClosedAgainWithoutAPlan(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	whole := s.spec()
	s.mustMove("Done")
	s.mustMove("Developer")
	s.cut()
	s.allow(s.ask("plan"))
	s.write(shopCode, "all is new\n")
	s.mustMove("QA")
	s.write(shopSpec, whole)
	s.mustMove("Done")
	s.mustBeClosed(false)

	for _, r := range s.read("").Rows {
		if r.State != api.CheckStale {
			t.Fatalf("%s %s on code that is all new", r.ID, r.State)
		}
	}
}

// A yes given for one plan does not answer for the next, wherever the spec stands.
func TestMoveSpec_NextPlanAfterTheYes(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	if err := s.ready(s.repo); err != nil {
		t.Fatal(err)
	}

	s.edit("The shop is open |", "The shop is open at night |")
	s.accept(s.repo)
	s.edit("step: qa", "step: done")
	wantMissing(t, refusalOf(t, s.ready(s.repo)), "G1 not run")
}

// Let through with no plan, a close shows no rows of a yes that came before.
func TestMoveSpec_ClosedUncheckedAfterAYes(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	if err := s.ready(s.repo); err != nil {
		t.Fatal(err)
	}

	s.cut()
	s.allow(s.ask("plan"))
	s.write(shopCode, "all is new\n")
	s.mustMove("Done")
	s.mustBeClosed(false)
}

// A spec is closed where the flow closed it, though its rows ran in a worktree.
func TestMoveSpec_ClosedInTheProjectsOwnFolder(t *testing.T) {
	t.Parallel()

	for name, end := range map[string]func(*shop){
		"by the flow": func(s *shop) { s.flowCloses(s.repo) },
		"asked again after the hub": func(s *shop) {
			s.mustMove("Done")
			s.flowMoves(s.repo, domain.StatusDone, domain.StatusDoing)
			s.cut()
			s.flowMoves(s.repo, domain.StatusDone, domain.StatusDone)
		},
	} {
		s := confirmed(t)
		tree := s.worktree()

		if now := s.read(""); filepath.Base(now.Folder) != filepath.Base(tree) {
			t.Fatalf("built in %s, read in %s", tree, now.Folder)
		}

		end(s)

		if now := s.read(""); !now.Closed || now.Folder == tree {
			t.Fatalf("%s: closed %v in %s", name, now.Closed, now.Folder)
		}
	}
}

// The report counts a red line of the worktree's log also after a close in the panel.
func TestMoveSpec_ReportOfAPanelClose(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	tree := s.worktree()
	reviews := recordreview.New(s.bus, fakeProjects{s.project}, s.checks, nil)

	if _, err := reviews.Handle(t.Context(), testProject, "INK-7", recordreview.Command{
		Folder: tree, Round: 1, Scope: api.ReviewFull, Model: "opus", Findings: []api.ReviewFinding{},
	}); err != nil {
		t.Fatal(err)
	}

	s.in(tree, func() { s.write(shopSpec, s.spec()+"- 2099-12-24 10:00 — gate red: G1\n") })
	s.mustMove("Done")
	s.write(shopSpec, s.spec()+"- 2099-12-24 10:00 — gate red: gate\n")

	for _, gone := range []bool{false, true} {
		want := []string{"G1", "gate"}

		if gone {
			s.git("worktree", "remove", "--force", tree)

			want = want[1:]
		}

		got, err := reviews.Report(t.Context(), testProject, "INK-7")
		if err != nil {
			t.Fatal(err)
		}

		slices.Sort(got.Missed)

		if !slices.Equal(got.Missed, want) {
			t.Fatalf("missed %v, want %v", got.Missed, want)
		}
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

// giveG1 sends the owner's result for G1 from a form that was drawn on these rows.
func (s *shop) giveG1(shown api.SpecChecks) error {
	s.t.Helper()

	i := slices.IndexFunc(shown.Rows, func(r api.CheckRow) bool { return r.ID == "G1" })
	_, err := s.record.Pass(s.t.Context(), testProject, "INK-7", "G1", api.PassCheckRequest{
		Folder: shown.Folder, Fingerprint: shown.Fingerprint, Identity: shown.Rows[i].Identity, Outcome: api.CheckFailed, Reason: "it is shut",
	})

	return err
}

// A form can stay open while the spec is closed in another copy. A result the owner
// gives in it would change nothing they can see.
func TestPass_NotBehindAClose(t *testing.T) {
	t.Parallel()

	ownFlow := strings.Replace(guardedFlow, `"id":"spec-flow"`, `"id":"shop"`, 1)
	if ownFlow == guardedFlow {
		t.Fatal("the flow has another id")
	}

	for name, shut := range map[string]func(s *shop) api.SpecChecks{
		"by the hub, the worktree at QA": func(s *shop) api.SpecChecks {
			s.worktree()

			shown := s.read("")
			s.mustMove("Done")

			return shown
		},
		"by the hub, the worktree at Done without its last status": func(s *shop) api.SpecChecks {
			tree := s.worktree()
			shown := s.read("")

			s.in(tree, func() { s.edit("step: qa", "step: done") })
			s.mustMove("Done")

			return shown
		},
		"by the flow in a worktree, the form on the project's folder": func(s *shop) api.SpecChecks {
			shown := s.read("")
			s.flowCloses(s.worktree())

			return shown
		},
		"by the hub, to a stage the worktree does not have": func(s *shop) api.SpecChecks {
			s.write(".agentink/workflow.json", ownFlow)
			s.confirm("gate")
			s.confirm("G1")
			s.worktree()

			shown := s.read("")
			s.write(".agentink/workflow.json", strings.NewReplacer(
				`"id":"done"`, `"id":"shipped"`, `"label":"Done"`, `"label":"Shipped"`, `"from":"done"`, `"from":"shipped"`, `"to":"done"`, `"to":"shipped"`,
			).Replace(ownFlow))
			s.mustMove("Shipped")

			return shown
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := confirmed(t)
			shown := shut(s)

			if now := s.read(""); shown.Closed || !now.Closed {
				t.Fatalf("closed %v, then %v in %s", shown.Closed, now.Closed, now.Folder)
			}

			stored := s.count(domain.EventCheckRecorded)
			if err := s.giveG1(shown); err == nil || !strings.Contains(err.Error(), "the spec is closed") || s.count(domain.EventCheckRecorded) != stored {
				t.Fatalf("taken: %v", err)
			}
		})
	}
}

func TestPass_BeforeTheNewPlan(t *testing.T) {
	t.Parallel()

	s := confirmed(t)
	s.worktree()

	shown := s.read("")
	s.mustMove("Done")
	s.mustMove("Developer")

	if err := s.giveG1(shown); err != nil {
		t.Fatal(err)
	}
}

// ink sends a result again when it did not hear that the hub has it.
func TestRecord_SentTwiceStoredOnce(t *testing.T) {
	t.Parallel()

	s := openShop(t, "developer", guardedFlow, shopPlan)
	now := s.read("")
	req := api.RecordCheckRequest{
		ResultID: eventlog.NewID(time.Now()), Folder: s.repo, Identity: now.Rows[0].Identity,
		Basis: api.BasisRan, Outcome: api.CheckConfirmed, Fingerprint: now.Fingerprint,
	}

	for range 2 {
		if row, err := s.record.Handle(t.Context(), testProject, "INK-7", now.Rows[0].ID, req); err != nil || row.State != api.CheckConfirmed {
			t.Fatalf("%+v, %v", row, err)
		}
	}

	if n := s.count(domain.EventCheckRecorded); n != 1 {
		t.Fatalf("stored %d times", n)
	}
}
