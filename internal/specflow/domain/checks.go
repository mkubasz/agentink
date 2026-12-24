package domain

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// EventCheckRecorded is one result of a gate row.
const EventCheckRecorded = "CheckRecorded"

// gitLimit bounds what git may take for one question about a checkout.
const gitLimit = 10 * time.Second

// maxChangedFiles is how many files a stale row names.
const maxChangedFiles = 20

// CheckRecordedData is the payload of CheckRecorded.
type CheckRecordedData struct {
	SpecID      string `json:"spec_id"`
	Row         string `json:"row"`
	Identity    string `json:"identity"`
	Command     string `json:"command"`
	ResultID    string `json:"result_id"`
	Basis       string `json:"basis"`
	Outcome     string `json:"outcome"`
	ExitCode    int    `json:"exit_code"`
	Folder      string `json:"folder"`
	Fingerprint string `json:"fingerprint"`
	Tail        string `json:"tail,omitempty"`

	Evidence []api.CheckEvidence `json:"evidence,omitempty"`
}

// checkResult is a recorded result with the hub's time of it.
type checkResult struct {
	CheckRecordedData

	at time.Time
}

// specRecord is what the log holds about one spec's plan and its rows.
type specRecord struct {
	results []checkResult // oldest first
	folder  string        // of the newest result or accepted plan
	plan    *acceptedPlan
	done    *SpecDoneAcceptedData // the newest yes to the last stage
	closed  *closing
	waivers []*waiver     // oldest first
	rounds  []reviewRound // by number
}

// closing is the newest close of a spec. It uses up the plan that the spec had: a
// copy that is not at the end needs a new one, whether it came back or stayed
// behind, and wherever it lies.
type closing struct {
	SpecDoneAcceptedData

	plan *acceptedPlan
	// where is the folder of a close by the flow, while the project's own copy may
	// still stay behind it; empty when the hub closed the spec or took it back.
	where string
}

func (r *specRecord) accept(yes SpecDoneAcceptedData) {
	r.done = &yes
	if yes.Closed && yes.InDone {
		r.closed = &closing{yes, r.plan, yes.Folder}
	}
}

// moved follows the hub's own moves of the spec's file. One that leaves it over,
// where it is or unjudged in another last stage, changes nothing.
func (r *specRecord) moved(to SpecChangedData) {
	over := to.Terminal && strings.EqualFold(to.Status, StatusDone)

	switch {
	case to.WasDone && !over:
		r.takenBack()
	case to.Terminal && (!to.WasDone || to.Checked):
		r.arrived(to)
	}
}

// arrived is a move into a last stage. With another status than done it closes nothing.
func (r *specRecord) arrived(to SpecChangedData) {
	if !to.Checked {
		r.done = nil
	}

	switch {
	case !strings.EqualFold(to.Status, StatusDone):
	case r.done != nil && r.done.Closed:
		r.closed = &closing{*r.done, r.plan, ""}
	default:
		r.closed = &closing{SpecDoneAcceptedData{LetThrough: true}, r.plan, ""}
	}
}

// takenBack is a move after which a spec that was done is not. It may tell of a
// close that the hub was not asked about.
func (r *specRecord) takenBack() {
	switch {
	case r.closed != nil:
		r.closed = &closing{r.closed.SpecDoneAcceptedData, r.closed.plan, ""}
	case r.done != nil && r.done.Closed:
		r.closed = &closing{*r.done, r.plan, ""}
	}
}

// usedUp reports whether there is no new plan since the newest close.
func (r *specRecord) usedUp() bool {
	return r.closed != nil && r.closed.plan == r.plan
}

// Checks is what the hub knows about gate rows, folded from the event log. A
// row's state is not kept: it is a question about the code at the moment.
type Checks struct {
	mu    sync.RWMutex
	specs map[string]*specRecord // by project and spec
	asked map[string]*waiver     // by question
}

// NewChecks is an empty projection.
func NewChecks() *Checks {
	return &Checks{specs: map[string]*specRecord{}, asked: map[string]*waiver{}}
}

// Apply folds one event.
func (c *Checks) Apply(e eventlog.Envelope) error {
	// The log keeps milliseconds, and a restart must not change an answer.
	at := e.At.Truncate(time.Millisecond)

	switch e.Type {
	case EventCheckRecorded:
		return fold(e, func(data CheckRecordedData) {
			c.change(e.Project, data.SpecID, func(r *specRecord) { r.add(checkResult{data, at}) })
		})
	case EventSpecPlanAccepted:
		return fold(e, func(data SpecPlanAcceptedData) {
			c.change(e.Project, data.SpecID, func(r *specRecord) { r.plan, r.done, r.folder = &acceptedPlan{data, at}, nil, data.Folder })
		})
	case EventSpecDoneAccepted:
		return fold(e, func(data SpecDoneAcceptedData) {
			c.change(e.Project, data.SpecID, func(r *specRecord) { r.accept(data) })
		})
	case EventSpecChanged:
		return fold(e, func(data SpecChangedData) {
			if data.Action == "move" {
				c.change(e.Project, data.SpecID, func(r *specRecord) { r.moved(data) })
			}
		})
	case EventCheckWaiverAsked:
		return fold(e, func(data CheckWaiverAskedData) {
			c.change(e.Project, data.SpecID, func(r *specRecord) { c.asked[data.QuestionID] = r.ask(data, at) })
		})
	case EventReviewRoundRecorded:
		return fold(e, func(data ReviewRoundRecordedData) {
			c.change(e.Project, data.SpecID, func(r *specRecord) { r.review(data, at) })
		})
	case eventAnswerConfirmed, eventQuestionWithdrawn:
		return c.answer(e, at)
	}

	return nil
}

// fold hands over the payload of an event that is about a spec.
func fold[T any](e eventlog.Envelope, do func(T)) error {
	var data T
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return fmt.Errorf("specflow: %s %s: %w", e.Type, e.ID, err)
	}

	do(data)

	return nil
}

// ChangesChecks reports whether an event of this type can change what a spec's
// rows show.
func ChangesChecks(event string) bool {
	switch event {
	case EventCheckRecorded, EventCheckWaiverAsked, EventSpecPlanAccepted, EventSpecDoneAccepted, EventReviewRoundRecorded:
		return true
	default:
		return false
	}
}

func (c *Checks) change(project, specID string, do func(*specRecord)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := checksKey(project, specID)
	if c.specs[key] == nil {
		c.specs[key] = &specRecord{}
	}

	do(c.specs[key])
}

func (r *specRecord) add(res checkResult) {
	if r.has(res.ResultID) {
		return
	}

	// Only a wording's newest output is ever shown.
	for i := range r.results {
		if r.results[i].Identity == res.Identity {
			r.results[i].Tail = ""
		}
	}

	r.results, r.folder = append(r.results, res), res.Folder
}

func (r *specRecord) has(resultID string) bool {
	return slices.ContainsFunc(r.results, func(have checkResult) bool { return have.ResultID == resultID })
}

// Has reports whether a result with this id is already recorded for the spec.
func (c *Checks) Has(project, specID, resultID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	r := c.specs[checksKey(project, specID)]

	return r != nil && r.has(resultID)
}

// newest is the newest result that belongs to one of the identities, on the
// given code if there is one.
func (c *Checks) newest(project, specID string, identities []string, fingerprint string) (checkResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var (
		last  checkResult
		found bool
	)

	rec := c.specs[checksKey(project, specID)]
	if rec == nil {
		return last, false
	}

	for _, r := range slices.Backward(rec.results) {
		if !slices.Contains(identities, r.Identity) {
			continue
		}

		if r.Fingerprint == fingerprint {
			return r, true
		}

		if !found {
			last, found = r, true
		}
	}

	return last, found
}

// marks read the row's history: it failed once and was confirmed later, and it
// showed both on the same code.
func (c *Checks) marks(at SpecCheckout, row specguard.Row) (caught, unsteady bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rec := c.specs[checksKey(at.Project, at.Spec.Summary.ID)]
	if rec == nil {
		return false, false
	}

	identities, failed, shown := sharing(at.Rows, row), false, map[string]string{}

	for _, r := range rec.results {
		if !slices.Contains(identities, r.Identity) {
			continue
		}

		failed = failed || r.Outcome == api.CheckFailed
		caught = caught || failed && r.Outcome == api.CheckConfirmed

		was, seen := shown[r.Fingerprint]
		unsteady = unsteady || seen && was != r.Outcome
		shown[r.Fingerprint] = r.Outcome
	}

	return caught, unsteady
}

func checksKey(project, specID string) string { return project + "/" + specID }

// SpecCheckout is a spec as one checkout of its project has it.
type SpecCheckout struct {
	Project string
	Spec    ParsedSpec
	Plan    specguard.Plan
	// Rows are the row gate, when the project has one, and those of the plan, or
	// those that were accepted at Done when the spec is there: the close cuts the plan.
	Rows []specguard.Row
	// Workflow is the checkout's own; Settings are its checks, or the registered folder's.
	Workflow api.WorkflowDefinition
	Settings api.WorkflowChecks
	// Root is the checkout; Ignore are the paths in it that are no code.
	Root   string
	Ignore []string
	Tree   gitrepo.Tree
	Commit string // empty before the first one

	// changed are the files that differ from the code of a fingerprint, as asked so far.
	changed map[string]changedFiles
}

// Open reads the spec and the code in folder, a checkout of the project. When
// it is empty, that is the one where the spec was last worked on. The spec is
// looked for in the files there, so the hub need not have seen it.
func (c *Checks) Open(ctx context.Context, proj api.Project, folder, specID string) (SpecCheckout, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	found, err := c.find(ctx, proj, folder, specID)
	if err != nil {
		return SpecCheckout{}, err
	}

	where := found.where
	at := SpecCheckout{Project: proj.Slug, Root: where.Root, Spec: found.spec, Plan: specguard.ReadPlan(found.text), changed: map[string]changedFiles{}}

	if err := at.readSettings(proj, found.dir); err != nil {
		return SpecCheckout{}, err
	}

	if at.Ignore = at.Settings.Ignore; len(at.Ignore) == 0 {
		at.Ignore = []string{where.Prefix + specguard.SpecsDir(proj.SpecsDir) + "/"}
	}

	at.Rows = at.rowsOf(c.held(at, at.done()).done)

	if at.Tree, err = specguard.Fingerprint(ctx, at.Root, at.Ignore); err != nil {
		return SpecCheckout{}, fmt.Errorf("specflow: fingerprint: %w", err)
	}

	if out, err := gitrepo.Output(ctx, at.Root, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		at.Commit = strings.TrimSpace(string(out))
	}

	return at, nil
}

// ReadLog reads the lines of the spec's log in folder, or when it is empty in
// the project's own folder and in the one where the newest result was made: a
// line written in a worktree need not have reached the other.
func (c *Checks) ReadLog(ctx context.Context, proj api.Project, folder, specID string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	folders := []string{folder}
	if folder == "" {
		folders = []string{proj.Path}
		if built := c.builtIn(proj, specID); built != "" && built != proj.Path {
			folders = append(folders, built)
		}
	}

	var (
		lines []string
		first error
		read  bool
	)

	for _, f := range folders {
		found, err := c.find(ctx, proj, f, specID)
		if err != nil {
			if first == nil {
				first = err
			}

			continue
		}

		read = true

		lines = append(lines, found.spec.AgentContext.LogLines...)
	}

	if !read {
		return nil, first
	}

	return lines, nil
}

// foundSpec is a spec's file and the checkout it lies in.
type foundSpec struct {
	where gitrepo.Checkout
	dir   string // the project's folder in the checkout
	text  string
	spec  ParsedSpec
}

func (c *Checks) find(ctx context.Context, proj api.Project, folder, specID string) (foundSpec, error) {
	if folder == "" {
		folder = cmp.Or(c.lastFolder(proj, specID), proj.Path)
	}

	if !filepath.IsAbs(folder) {
		return foundSpec{}, fmt.Errorf("%w: %q is not an absolute path", ErrNotACheckout, folder)
	}

	where, err := gitrepo.CheckoutOf(ctx, folder, proj.Path)
	if err != nil {
		return foundSpec{}, fmt.Errorf("%w: %w", ErrNotACheckout, err)
	}

	dir := filepath.Join(where.Root, filepath.FromSlash(where.Prefix))

	rel, text, err := specguard.FindSpec(dir, specguard.SpecsDir(proj.SpecsDir), specID)
	if errors.Is(err, specguard.ErrNoSpec) {
		return foundSpec{}, fmt.Errorf("%w: %s in %s", ErrNotFound, specID, dir)
	} else if err != nil {
		return foundSpec{}, fmt.Errorf("specflow: %w", err)
	}

	spec, _ := ParseSpecFile(proj.Slug, rel, []byte(text), false)

	return foundSpec{where: where, dir: dir, text: text, spec: spec}, nil
}

// lastFolder is where the spec's newest result was made or its plan accepted, and
// after a close where it was closed, until there is a new plan or the hub takes it
// back. It is empty for the project's own folder.
func (c *Checks) lastFolder(proj api.Project, specID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	r := c.specs[checksKey(proj.Slug, specID)]

	switch {
	case r == nil:
		return proj.Path
	case r.usedUp():
		return existing(r.closed.where)
	default:
		return existing(r.folder)
	}
}

// builtIn is the folder where the spec's newest result was made, empty when there
// is none or it is gone.
func (c *Checks) builtIn(proj api.Project, specID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	r := c.specs[checksKey(proj.Slug, specID)]
	if r == nil || len(r.results) == 0 {
		return ""
	}

	return existing(r.results[len(r.results)-1].Folder)
}

// existing is the folder, or nothing when it is gone.
func existing(folder string) string {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return ""
	}

	return folder
}

func (at *SpecCheckout) readSettings(proj api.Project, dir string) error {
	var err error

	if at.Workflow, _, err = LoadProjectWorkflow(dir); err != nil {
		return err
	}

	settings := at.Workflow.Checks

	if settings == nil {
		registered, _, err := LoadProjectWorkflow(proj.Path)
		if err != nil {
			return err
		}

		settings = registered.Checks
	}

	if settings != nil {
		at.Settings = *settings
	}

	return nil
}

// done reports whether the spec stands at the end of the checkout's workflow.
func (at SpecCheckout) done() bool {
	st, ok := workflowkit.StageOf(at.Workflow, at.Spec.Summary.Step, at.Spec.Summary.Status)

	return ok && st.Terminal
}

// ended reports whether the spec's own status says that it is over.
func (at SpecCheckout) ended() bool { return strings.EqualFold(at.Spec.Summary.Status, StatusDone) }

// rowsOf are the row gate with the rows of the plan, or with those of an acceptance.
func (at SpecCheckout) rowsOf(done *SpecDoneAcceptedData) []specguard.Row {
	var rows []specguard.Row

	if at.Settings.GateCommand != "" {
		rows = append(rows, specguard.GateRow(at.Settings.GateCommand))
	}

	if done == nil {
		return append(rows, at.Plan.Rows...)
	}

	for _, r := range done.Rows {
		if r.ID != specguard.RowGate {
			rows = append(rows, r.row())
		}
	}

	return rows
}

// Closed reports whether the spec is closed for the checkout: its copy shows what
// it was closed with, or stayed behind a close that the project's own copy shows.
func (c *Checks) Closed(ctx context.Context, proj api.Project, at SpecCheckout) (bool, error) {
	held := c.held(at, at.done())
	if held.closed || held.ended == nil {
		return held.closed, nil
	}

	own, err := c.find(ctx, proj, proj.Path, at.Spec.Summary.ID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}

	at.Spec, at.Root = own.spec, own.where.Root

	return c.held(at, at.done()).closed, nil
}

// View is what is known about the spec's rows for the checkout. A closed spec
// shows what it was closed with.
func (c *Checks) View(ctx context.Context, at SpecCheckout) api.SpecChecks {
	out := api.SpecChecks{
		Project: at.Project, SpecID: at.Spec.Summary.ID, Folder: at.Root, Fingerprint: at.Tree.ID,
		Ignore: at.Ignore, Nested: at.Tree.Nested, Settings: at.Settings,
	}

	held := c.held(at, at.done())
	if held.plan != nil {
		out.AcceptedAt, out.Dropped = &held.plan.at, held.plan.Dropped
	}

	if held.closed {
		out.Closed = true
		out.Rows = held.done.states()

		return out
	}

	if w, ok := c.standing(at, planRow()); ok {
		out.PlanWaiver = w.view()
	}

	out.Rows = c.States(ctx, at)

	for i, row := range at.Rows {
		out.Rows[i].Edited = held.plan != nil && held.plan.edited(row)
		out.Rows[i].Caught, out.Rows[i].Unsteady = c.marks(at, row)
	}

	return out
}

// States are the spec's rows judged by the code in the checkout.
func (c *Checks) States(ctx context.Context, at SpecCheckout) []api.CheckRow {
	rows := make([]api.CheckRow, 0, len(at.Rows))
	for _, row := range at.Rows {
		rows = append(rows, c.state(ctx, at, row))
	}

	return rows
}

func (c *Checks) state(ctx context.Context, at SpecCheckout, row specguard.Row) api.CheckRow {
	out := c.result(ctx, at, row)
	if out.State == api.CheckConfirmed {
		return out
	}

	w, asked := c.standing(at, row)
	if !asked {
		return out
	}

	if w.state == api.WaiverGiven {
		out = checkRow(row)
		out.State, out.Last, out.At = api.CheckWaived, w.State, w.answeredAt
		changedSince(ctx, at, w.Fingerprint, &out)
	}

	out.Waiver = w.view()

	return out
}

// result is the row as its newest result has it.
func (c *Checks) result(ctx context.Context, at SpecCheckout, row specguard.Row) api.CheckRow {
	out := checkRow(row)

	last, found := c.newest(at.Project, at.Spec.Summary.ID, sharing(at.Rows, row), at.Tree.ID)
	if !found {
		return out
	}

	out.State, out.Basis, out.ResultID, out.Folder = last.Outcome, last.Basis, last.ResultID, last.Folder
	out.At, out.ExitCode, out.Tail = &last.at, last.ExitCode, last.Tail
	out.Evidence = last.Evidence

	if last.Fingerprint != at.Tree.ID {
		out.State, out.Last = api.CheckStale, last.Outcome
		changedSince(ctx, at, last.Fingerprint, &out)
	}

	return out
}

type changedFiles struct {
	files []string
	known bool
}

// changedSince names in the row the files that changed since the code of a fingerprint.
func changedSince(ctx context.Context, at SpecCheckout, fingerprint string, out *api.CheckRow) {
	if fingerprint == at.Tree.ID {
		return
	}

	was, asked := at.changed[fingerprint]
	if !asked {
		ctx, cancel := context.WithTimeout(ctx, gitLimit)
		defer cancel()

		was.files, was.known = specguard.Changed(ctx, at.Root, fingerprint, at.Tree.ID)
		at.changed[fingerprint] = was
	}

	files := was.files
	out.ChangedUnknown = !was.known

	if len(files) > maxChangedFiles {
		out.ChangedMore = len(files) - maxChangedFiles
		files = files[:maxChangedFiles]
	}

	out.ChangedFiles = files
}

func checkRow(row specguard.Row) api.CheckRow {
	return api.CheckRow{
		ID: row.ID, Behaviour: row.Behaviour, Where: row.Where, Place: row.Place, Command: row.Command,
		Run: row.Run, Runnable: row.Runnable(), Identity: row.Identity(), State: api.CheckNotRun,
	}
}

// sharing are the identities whose results count for the row: its own, and
// those of the rows that run the same command at the same place.
func sharing(rows []specguard.Row, row specguard.Row) []string {
	ids := []string{row.Identity()}

	for _, other := range rows {
		if row.Run != "" && other.Run == row.Run && other.Place == row.Place {
			ids = append(ids, other.Identity())
		}
	}

	return ids
}
