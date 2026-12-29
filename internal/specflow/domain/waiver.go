package domain

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/specguard"
)

// EventCheckWaiverAsked says that the hub asked the owner to let a spec go on
// without one row's result.
const EventCheckWaiverAsked = "CheckWaiverAsked"

// The inbox's events that answer such a question.
const (
	eventAnswerConfirmed   = "AnswerConfirmed"
	eventQuestionWithdrawn = "QuestionWithdrawn"
)

// The options of the hub's question; only the second one waives.
const (
	WaiverKeep = "A"
	WaiverGive = "B"
)

// CheckWaiverAskedData is the payload of CheckWaiverAsked.
type CheckWaiverAskedData struct {
	SpecID     string `json:"spec_id"`
	Row        string `json:"row"`
	Identity   string `json:"identity"`
	QuestionID string `json:"question_id"`
	Why        string `json:"why"`
	// State is what the question told the owner about the row.
	State       string `json:"state"`
	Fingerprint string `json:"fingerprint"`
}

// waiver is such a question with the owner's answer.
type waiver struct {
	CheckWaiverAskedData

	at    time.Time
	state string // one of api.Waiver…, empty when it was withdrawn

	answeredAt *time.Time

	// How many results the spec had when it was asked and when it was answered.
	asked, answered int
}

func (w waiver) view() *api.CheckWaiver {
	return &api.CheckWaiver{
		Row: w.Row, QuestionID: w.QuestionID, State: w.state, Why: w.Why, AskedAt: &w.at, AnsweredAt: w.answeredAt,
	}
}

func (r *specRecord) ask(data CheckWaiverAskedData, at time.Time) *waiver {
	w := &waiver{CheckWaiverAskedData: data, at: at, state: api.WaiverWaiting, asked: len(r.results)}
	r.waivers = append(r.waivers, w)

	return w
}

// answer folds what became of a question; one that the hub did not ask about a
// row changes nothing.
func (c *Checks) answer(e eventlog.Envelope, at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	w := c.asked[strings.TrimPrefix(e.Subject, "question/")]
	if w == nil || w.state != api.WaiverWaiting {
		return nil
	}

	if e.Type == eventQuestionWithdrawn {
		w.state = ""

		return nil
	}

	var data struct {
		Fields map[string]struct {
			Value any `json:"value"`
		} `json:"fields"`
	}

	if err := json.Unmarshal(e.Data, &data); err != nil {
		return fmt.Errorf("specflow: %s %s: %w", e.Type, e.ID, err)
	}

	w.state, w.answeredAt = api.WaiverRefused, &at
	w.answered = len(c.specs[checksKey(e.Project, w.SpecID)].results)

	if data.Fields["choice"].Value == WaiverGive {
		w.state = api.WaiverGiven
	}

	return nil
}

// standing is the newest question about this wording of the row, while its
// answer waits or holds. A refusal holds as long as the code is the same.
func (c *Checks) standing(at SpecCheckout, row specguard.Row) (waiver, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rec := c.specs[checksKey(at.Project, at.Spec.Summary.ID)]
	if rec == nil {
		return waiver{}, false
	}

	for _, w := range slices.Backward(rec.waivers) {
		if w.Identity != row.Identity() {
			continue
		}

		switch w.state {
		case api.WaiverWaiting:
			return *w, true
		case api.WaiverRefused:
			return *w, w.Fingerprint == at.Tree.ID
		case api.WaiverGiven:
			return *w, (row.ID != specguard.RowGate || w.Fingerprint == at.Tree.ID) && !rec.overtook(w, sharing(at.Rows, row))
		default:
			return waiver{}, false
		}
	}

	return waiver{}, false
}

// overtook reports whether a result ended the waiver: one made after the answer,
// or one before it that showed something else than the owner was told.
func (r *specRecord) overtook(w *waiver, identities []string) bool {
	for i, res := range r.results[w.asked:] {
		if slices.Contains(identities, res.Identity) && (w.asked+i >= w.answered || res.Outcome != w.State) {
			return true
		}
	}

	return false
}

func (c *Checks) waived(at SpecCheckout, row specguard.Row) bool {
	w, ok := c.standing(at, row)

	return ok && w.state == api.WaiverGiven
}

// waiting is the id of the question about the row that the owner has not answered.
func (c *Checks) waiting(at SpecCheckout, row specguard.Row) string {
	if w, ok := c.standing(at, row); ok && w.state == api.WaiverWaiting {
		return w.QuestionID
	}

	return ""
}

// planRow stands for the promise of a spec as a whole: its accepted plan.
func planRow() specguard.Row {
	return specguard.Row{ID: specguard.RowPlan, Behaviour: "The spec has an accepted plan with its gate rows"}
}

// WaiverCase is a row as the owner is asked about it.
type WaiverCase struct {
	Row api.CheckRow
	// Dropped says that the row was accepted and is no longer in the table.
	Dropped bool
	// Standing is the question that needs no second one; nil when there is none.
	Standing *api.CheckWaiver
}

// WaiverCase finds what a waiver of the row would be about: a row of the gate,
// the plan as a whole, or an accepted row that the table no longer has.
func (c *Checks) WaiverCase(ctx context.Context, at SpecCheckout, id string) (WaiverCase, error) {
	var out WaiverCase

	row := planRow()
	out.Row = checkRow(row)

	if held := c.held(at, at.done()); held.done != nil || held.plan != nil && len(at.Plan.Gaps(at.Settings.OwnerPlaces)) == 0 {
		out.Row.State = api.CheckConfirmed
	}

	if i := slices.IndexFunc(at.Rows, func(r specguard.Row) bool { return r.ID == id }); i >= 0 {
		row = at.Rows[i]
		out.Row = c.state(ctx, at, row)
	} else if id != specguard.RowPlan {
		var ok bool
		if row, ok = c.acceptedRow(at, id); !ok {
			return out, fmt.Errorf("%w: %s", ErrNoRow, id)
		}

		out.Row, out.Dropped = checkRow(row), true
	}

	if w, ok := c.standing(at, row); ok {
		out.Standing = w.view()
	}

	return out, nil
}

func (c *Checks) acceptedRow(at SpecCheckout, id string) (specguard.Row, bool) {
	plan := c.held(at, at.done()).plan
	if plan == nil {
		return specguard.Row{}, false
	}

	i := slices.IndexFunc(plan.Rows, func(r AcceptedRow) bool { return r.ID == id })
	if i < 0 {
		return specguard.Row{}, false
	}

	return plan.Rows[i].row(), true
}

// CheckWaiverAsked is the payload for a question asked about the case.
func (w WaiverCase) CheckWaiverAsked(at SpecCheckout, questionID, why string) CheckWaiverAskedData {
	return CheckWaiverAskedData{
		SpecID: at.Spec.Summary.ID, Row: w.Row.ID, Identity: w.Row.Identity, QuestionID: questionID, Why: why,
		State: cmp.Or(w.Row.Last, w.Row.State), Fingerprint: at.Tree.ID,
	}
}
