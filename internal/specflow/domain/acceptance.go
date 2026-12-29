package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// Events that keep what a guarded move rested on (ADR 0074).
const (
	EventSpecPlanAccepted = "SpecPlanAccepted"
	EventSpecDoneAccepted = "SpecDoneAccepted"
)

// AcceptedRow is a gate row as it read when it was accepted.
type AcceptedRow struct {
	ID        string `json:"id"`
	Behaviour string `json:"behaviour"`
	Where     string `json:"where"`
	Command   string `json:"command"`
}

func acceptedRow(r specguard.Row) AcceptedRow {
	return AcceptedRow{r.ID, r.Behaviour, r.Where, r.Command}
}

func (r AcceptedRow) row() specguard.Row {
	if r.ID == specguard.RowGate {
		return specguard.GateRow(r.Command)
	}

	return specguard.NewRow(r.ID, r.Behaviour, r.Where, r.Command)
}

// SpecPlanAcceptedData is the payload of SpecPlanAccepted: what a spec promised
// before it was built.
type SpecPlanAcceptedData struct {
	SpecID      string        `json:"spec_id"`
	Rows        []AcceptedRow `json:"rows"`
	Tasks       []string      `json:"tasks"`
	GateCommand string        `json:"gate_command,omitempty"`
	Folder      string        `json:"folder"`
	Fingerprint string        `json:"fingerprint"`
	// Dropped are the rows of the plan before that this one no longer has.
	Dropped []string `json:"dropped,omitempty"`
}

type acceptedPlan struct {
	SpecPlanAcceptedData

	at time.Time
}

// dropped are the accepted rows that the table no longer has.
func (p acceptedPlan) dropped(rows []specguard.Row) []specguard.Row {
	var gone []specguard.Row

	for _, was := range p.Rows {
		if !slices.ContainsFunc(rows, func(r specguard.Row) bool { return r.ID == was.ID }) {
			gone = append(gone, was.row())
		}
	}

	return gone
}

// edited reports whether the row was accepted with other words.
func (p acceptedPlan) edited(row specguard.Row) bool {
	return slices.ContainsFunc(p.Rows, func(was AcceptedRow) bool {
		return was.ID == row.ID && was.row().Identity() != row.Identity()
	})
}

// SpecDoneAcceptedData is the payload of SpecDoneAccepted: what each row of the
// gate showed when the spec was let into its last stage.
type SpecDoneAcceptedData struct {
	SpecID      string    `json:"spec_id"`
	Folder      string    `json:"folder"`
	Fingerprint string    `json:"fingerprint"`
	Commit      string    `json:"commit,omitempty"`
	Rows        []DoneRow `json:"rows"`
	// Closed says that the spec ended with it: the status done was asked for.
	Closed bool `json:"closed,omitempty"`
	// InDone says that the spec stood in its last stage already.
	InDone bool `json:"in_done,omitempty"`
	// LetThrough says that no row was judged: the plan is waived, or the spec is exempt.
	LetThrough bool `json:"let_through,omitempty"`
}

// DoneRow is one row of an acceptance with what it rested on.
type DoneRow struct {
	AcceptedRow

	State    string `json:"state"`
	Basis    string `json:"basis,omitempty"`
	ResultID string `json:"result_id,omitempty"`
	// QuestionID is the question by which the owner waived the row.
	QuestionID string     `json:"question_id,omitempty"`
	At         *time.Time `json:"at,omitempty"`
}

func doneRow(row specguard.Row, now api.CheckRow) DoneRow {
	out := DoneRow{AcceptedRow: acceptedRow(row), State: now.State, Basis: now.Basis, ResultID: now.ResultID, At: now.At}
	if now.State == api.CheckWaived {
		out.QuestionID = now.Waiver.QuestionID
	}

	return out
}

// states are the rows as they stood then.
func (d SpecDoneAcceptedData) states() []api.CheckRow {
	rows := make([]api.CheckRow, 0, len(d.Rows))

	for _, r := range d.Rows {
		row := checkRow(r.row())
		row.State, row.Basis, row.ResultID, row.At = r.State, r.Basis, r.ResultID, r.At

		if r.QuestionID != "" {
			row.Waiver = &api.CheckWaiver{Row: r.ID, QuestionID: r.QuestionID, State: api.WaiverGiven, AnsweredAt: r.At}
		}

		rows = append(rows, row)
	}

	return rows
}

func (d SpecDoneAcceptedData) equal(other SpecDoneAcceptedData) bool {
	return d.Folder == other.Folder && d.Fingerprint == other.Fingerprint &&
		d.Closed == other.Closed && d.InDone == other.InDone &&
		slices.EqualFunc(d.Rows, other.Rows, func(a, b DoneRow) bool {
			return a.AcceptedRow == b.AcceptedRow && a.State == b.State && a.Basis == b.Basis && a.QuestionID == b.QuestionID
		})
}

// accepted is what holds for a copy of a spec of what was accepted.
type accepted struct {
	plan *acceptedPlan
	done *SpecDoneAcceptedData
	// closed says that done is what the spec was closed with.
	closed bool
	// ended is the close that used the plan up.
	ended *closing
}

// held is what holds for a copy of the spec in its last stage or before it.
func (c *Checks) held(at SpecCheckout, done bool) accepted {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rec := c.specs[checksKey(at.Project, at.Spec.Summary.ID)]

	switch {
	case rec == nil:
		return accepted{}
	case !done && rec.usedUp():
		return accepted{ended: rec.closed}
	case !done:
		return accepted{plan: rec.plan}
	case !at.ended():
		return accepted{plan: rec.plan, done: rec.done}
	case rec.inOneGo(at.Root):
		return accepted{plan: rec.plan, done: rec.done, closed: true}
	case rec.closed == nil || rec.closed.LetThrough:
		return accepted{plan: rec.plan}
	default:
		return accepted{plan: rec.closed.plan, done: &rec.closed.SpecDoneAcceptedData, closed: true}
	}
}

// inOneGo reports whether the copy came to its end with the yes to leave the stage
// before, so that the hub was not asked for the last move.
func (r *specRecord) inOneGo(root string) bool {
	return r.done != nil && r.done.Closed && !r.usedUp() && (r.closed == nil || r.done.Folder == root)
}

// kept reports whether the same yes is the newest one already.
func (c *Checks) kept(at SpecCheckout, yes SpecDoneAcceptedData) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rec := c.specs[checksKey(at.Project, at.Spec.Summary.ID)]
	if rec == nil {
		return false
	}

	return rec.done != nil && rec.done.equal(yes)
}

// CheckRefusedError says what a move or a plan lacks and how to get it.
type CheckRefusedError struct{ Refusal api.CheckRefusal }

func (e *CheckRefusedError) Error() string { return e.Refusal.Error }

// Acceptance is what a guarded move rests on, to be stored before the move is
// made: nothing, a plan or an acceptance of Done.
type Acceptance struct {
	kind   string
	specID string
	data   any
	// Closing says that the rows were judged for the last stage, and not let through.
	Closing bool
}

// Stored is the type of the event that keeps it; empty when there is nothing new to keep.
func (a Acceptance) Stored() string { return a.kind }

// Event is the event that keeps it.
func (a Acceptance) Event(project string, now time.Time) (eventlog.Envelope, error) {
	payload, err := json.Marshal(a.data)
	if err != nil {
		return eventlog.Envelope{}, fmt.Errorf("specflow: %s: %w", a.kind, err)
	}

	id := eventlog.NewID(now)

	return eventlog.Envelope{
		ID: id, Type: a.kind, At: now.UTC(), Project: project,
		Subject: "spec/" + a.specID, Rev: 1, CorrelationID: id, Data: payload,
	}, nil
}

// AcceptPlan accepts the plan that the checkout has, or says what it lacks.
// Before the stage that needs one a new plan replaces the last one.
func (c *Checks) AcceptPlan(at SpecCheckout) (Acceptance, error) {
	return c.acceptPlan(at, workflowkit.BeforePlan(at.Workflow, at.Spec.Summary.Step, at.Spec.Summary.Status),
		c.newRefusal(at, "accepted plan", workflowkit.GuardAcceptedPlan))
}

func (c *Checks) acceptPlan(at SpecCheckout, replaces bool, no *refusal) (Acceptance, error) {
	data := SpecPlanAcceptedData{
		SpecID: at.Spec.Summary.ID, GateCommand: at.Settings.GateCommand, Folder: at.Root, Fingerprint: at.Tree.ID,
	}

	for _, r := range at.Plan.Rows {
		data.Rows = append(data.Rows, acceptedRow(r))
	}

	for _, t := range at.Plan.Tasks {
		data.Tasks = append(data.Tasks, t.Name())
	}

	no.gaps(at)

	last := c.held(at, false).plan
	if last != nil {
		gone := last.dropped(at.Plan.Rows)
		for _, r := range gone {
			data.Dropped = append(data.Dropped, r.ID)
		}

		if !replaces {
			c.refuseDropped(no, at, gone)
		}
	}

	if err := no.err(); err != nil {
		return Acceptance{}, err
	}

	if last != nil && slices.Equal(last.Rows, data.Rows) && slices.Equal(last.Tasks, data.Tasks) && last.GateCommand == data.GateCommand {
		return Acceptance{}, nil
	}

	return Acceptance{kind: EventSpecPlanAccepted, specID: data.SpecID, data: data}, nil
}

// Decide says whether a spec may make the move, judged by the plan and the code
// in the checkout, and what has to be stored when it may.
func (c *Checks) Decide(ctx context.Context, at SpecCheckout, x workflowkit.Crossing) (Acceptance, error) {
	specID := at.Spec.Summary.ID

	if x.Guard == "" {
		return Acceptance{}, nil
	}

	if c.waived(at, planRow()) {
		return c.letThrough(at, x), nil
	}

	no := c.newRefusal(at, x.ToLabel, x.Guard)

	if x.Guard == workflowkit.GuardAcceptedPlan {
		return c.acceptPlan(at, x.Forward, no)
	}

	held := c.held(at, x.FromDone)

	if held.plan == nil {
		if slices.Contains(at.Settings.Exempt, specID) {
			return c.letThrough(at, x), nil
		}

		why, fix := held.ended.noPlan(at)

		return Acceptance{}, &CheckRefusedError{api.CheckRefusal{
			Error: no.what + " needs an accepted plan", Guard: x.Guard,
			Missing: []api.CheckMissing{{Row: specguard.RowPlan, Why: why, QuestionID: no.planQuestion}},
			Fix:     no.planFix(fix),
		}}
	}

	at.Rows = at.rowsOf(held.done)

	if at.Settings.GateCommand == "" {
		no.plan("the project has no verification", "name it in .agentink/workflow.json: checks.gate_command")
	}

	if !x.ToDone {
		no.gaps(at)
		no.tasks(at.Plan.Tasks, held.plan.Tasks)

		no.rows(specID, c.gate(ctx, at))

		return Acceptance{}, no.err()
	}

	if held.done == nil {
		no.gaps(at)
		c.refuseDropped(no, at, held.plan.dropped(at.Plan.Rows))
	}

	states := c.States(ctx, at)
	no.rows(specID, states)

	if err := no.err(); err != nil {
		return Acceptance{}, err
	}

	data := SpecDoneAcceptedData{
		SpecID: specID, Folder: at.Root, Fingerprint: at.Tree.ID, Commit: at.Commit, Closed: x.Closes, InDone: x.FromDone,
	}

	for i, s := range states {
		data.Rows = append(data.Rows, doneRow(at.Rows[i], s))
	}

	if c.kept(at, data) {
		return Acceptance{Closing: true}, nil
	}

	return Acceptance{kind: EventSpecDoneAccepted, specID: specID, data: data, Closing: true}, nil
}

// noPlan says why there is no accepted plan and the way out. The close is nil for
// a spec that was never closed.
func (r *closing) noPlan(at SpecCheckout) (why, fix string) {
	fix = "ink check plan " + at.Spec.Summary.ID + " --accept"

	switch {
	case r == nil || r.plan == nil:
		return "no plan is accepted", fix
	case r.where == "":
		return "the accepted plan ended when the spec was closed", fix
	case at.done():
		return "the spec is closed in " + r.where + ", and this copy stayed behind", "merge that folder's branch: the card moves with the spec's file"
	default:
		return "the accepted plan ended when the spec was closed in " + r.where, fix
	}
}

// letThrough keeps that the flow closed a spec whose rows nobody judged.
func (c *Checks) letThrough(at SpecCheckout, x workflowkit.Crossing) Acceptance {
	if !x.FromDone || !x.Closes {
		return Acceptance{}
	}

	data := SpecDoneAcceptedData{
		SpecID: at.Spec.Summary.ID, Folder: at.Root, Fingerprint: at.Tree.ID, Commit: at.Commit, Rows: []DoneRow{},
		Closed: true, InDone: true, LetThrough: true,
	}
	if c.kept(at, data) {
		return Acceptance{}
	}

	return Acceptance{kind: EventSpecDoneAccepted, specID: data.SpecID, data: data}
}

// gate is the state of the project's own verification, judged among all the
// rows: one with the same command answers for it.
func (c *Checks) gate(ctx context.Context, at SpecCheckout) []api.CheckRow {
	i := slices.IndexFunc(at.Rows, func(r specguard.Row) bool { return r.ID == specguard.RowGate })
	if i < 0 {
		return nil
	}

	return []api.CheckRow{c.state(ctx, at, at.Rows[i])}
}

// refusal gathers what a move lacks.
type refusal struct {
	what     string
	guard    string
	missing  []api.CheckMissing
	fix      []string
	results  int
	problems int // of the plan
	// planQuestion is the open question whether the spec may do without a plan.
	planQuestion string
}

func (c *Checks) newRefusal(at SpecCheckout, to, guard string) *refusal {
	return &refusal{what: at.Spec.Summary.ID + " -> " + to, guard: guard, planQuestion: c.waiting(at, planRow())}
}

func (r *refusal) err() error {
	if len(r.missing) == 0 {
		return nil
	}

	var needs []string

	if r.problems > 0 {
		needs = append(needs, count(r.problems, "plan correction"))
	}

	if r.results > 0 {
		needs = append(needs, count(r.results, "more result"))
	}

	return &CheckRefusedError{api.CheckRefusal{
		Error: r.what + " needs " + strings.Join(needs, " and "), Guard: r.guard, Missing: r.missing, Fix: r.fix,
	}}
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}

	return strconv.Itoa(n) + " " + what + "s"
}

func (r *refusal) plan(why, fix string) {
	r.problems++
	r.missing = append(r.missing, api.CheckMissing{Row: specguard.RowPlan, Why: why, QuestionID: r.planQuestion})
	r.fix = append(r.fix, fix)

	if r.problems == 1 {
		r.fix = r.planFix(r.fix...)
	}
}

// planFix puts the open question about the plan before the other ways out.
func (r *refusal) planFix(fix ...string) []string {
	if r.planQuestion == "" {
		return fix
	}

	return append([]string{answerFirst(specguard.RowPlan, r.planQuestion)}, fix...)
}

func (r *refusal) gaps(at SpecCheckout) {
	for _, g := range at.Plan.Gaps(at.Settings.OwnerPlaces) {
		where := "line " + strconv.Itoa(g.Line) + ": "
		r.plan(where+g.Problem, where+g.Fix)
	}
}

// refuseDropped refuses for each accepted row that is gone without the owner's leave.
func (c *Checks) refuseDropped(r *refusal, at SpecCheckout, gone []specguard.Row) {
	for _, row := range gone {
		if c.waived(at, row) {
			continue
		}

		question := c.waiting(at, row)

		r.problems++
		r.missing = append(r.missing, api.CheckMissing{
			Row: row.ID, Why: "it was accepted and is no longer in the table", QuestionID: question,
		})

		if question != "" {
			r.fix = append(r.fix, answerFirst(row.ID, question))
		} else {
			r.fix = append(r.fix, fmt.Sprintf("put row %s back, or ask the owner: ink check waive %s %s --why \"…\"", row.ID, at.Spec.Summary.ID, row.ID))
		}
	}
}

func answerFirst(row, question string) string {
	return fmt.Sprintf("the owner answers the question about %s: ink answer %s --wait 5m", row, question)
}

func (r *refusal) tasks(now []specguard.Task, was []string) {
	for _, name := range was {
		if !slices.ContainsFunc(now, func(t specguard.Task) bool { return t.Name() == name }) {
			r.plan("task "+name+" was accepted and is no longer there", "put task "+name+" back")
		}
	}

	for _, t := range now {
		if !t.Done {
			r.plan(fmt.Sprintf("line %d: task %s is not ticked", t.Line, t.Name()), "finish task "+t.Name()+" and tick it")
		}
	}
}

func (r *refusal) rows(specID string, rows []api.CheckRow) {
	var (
		run  []string
		rest []string
	)

	for _, row := range rows {
		if row.State == api.CheckConfirmed || row.State == api.CheckWaived {
			continue
		}

		question := ""
		if row.Waiver != nil && row.Waiver.State == api.WaiverWaiting {
			question = row.Waiver.QuestionID
		}

		r.results++
		r.missing = append(r.missing, api.CheckMissing{
			Row: row.ID, State: row.State, Last: row.Last, At: row.At,
			ChangedFiles: row.ChangedFiles, ChangedMore: row.ChangedMore, ChangedUnknown: row.ChangedUnknown,
			QuestionID: question,
		})

		switch {
		case question != "":
			rest = append(rest, answerFirst(row.ID, question))
		case row.Runnable:
			run = append(run, row.ID)
		case row.Place == specguard.PlaceLocal || row.Place == specguard.PlaceBrowser:
			rest = append(rest, fmt.Sprintf("ink check seen %s %s --saw \"…\" --evidence <file>", specID, row.ID))
		default:
			rest = append(rest, fmt.Sprintf("the owner starts %s (%s) and passes it in the panel", row.ID, row.Where))
		}
	}

	if len(run) > 0 {
		r.fix = append(r.fix, "ink check run "+specID+" "+strings.Join(run, " "))
	}

	r.fix = append(r.fix, rest...)
}
