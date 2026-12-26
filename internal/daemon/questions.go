package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/contracts"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/questions"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var (
	errNotItsQuestion = errors.New("the question is not of this machine")
	errNotItsMission  = errors.New("the mission is not of this machine")
	errNoProjectHere  = errors.New("no such project on this machine: name one with --project")
	errNotAsked       = errors.New("only a question still awaiting an answer can be withdrawn")
	errNotAnAnswer    = errors.New("the answer is not one of its question")
)

// handleAsk takes a question of an agent on this machine. Its number comes from
// here, so the agent has it without a link; the hub takes the question under it.
func (d *Daemon) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req api.AskRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if err := contracts.CheckQuestion(req.Question); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	var q map[string]json.RawMessage
	if err := json.Unmarshal(req.Question, &q); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	var mission string

	_ = json.Unmarshal(q["mission_id"], &mission)

	project, err := d.projectOf(req, mission)
	switch {
	case errors.Is(err, errNoProjectHere):
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	case err != nil:
		httpapi.WriteError(w, http.StatusNotFound, err)

		return
	}

	now := d.now().UTC()
	id := eventlog.NewID(now)

	delete(q, "agent") // the pane is this machine's: the answer comes back through the daemon
	question, _ := json.Marshal(q)
	q["question_id"], _ = json.Marshal(id)
	payload, _ := json.Marshal(q)

	switch err := d.ask(&questions.Record{ID: id, Project: project, MissionID: mission, Question: question, Status: questions.StatusAsked, AskedAt: now}, payload); {
	case errors.Is(err, spool.ErrTooLarge):
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusCreated, api.AskResponse{QuestionID: id, Project: project, Rev: 1, Status: questions.StatusAsked})
	}
}

// ask writes the question down, then puts it into the spool.
func (d *Daemon) ask(rec *questions.Record, payload []byte) error {
	if err := d.questions.Add(rec); err != nil {
		return err
	}

	seq, err := d.spool.Add(&hostpb.Item{
		Kind: questions.KindQuestion, Project: rec.Project, MissionId: rec.MissionID, At: rec.AskedAt.Format(api.HostTime), Payload: payload,
	}, "")
	if seq == nil {
		d.questions.Forget(rec.ID)

		return err
	}

	if err != nil {
		d.logger.Warn("the spool kept a question but not all it held before", slog.Any("error", err))
	}

	// Unmarked, it is an orphan, as after a crash: the agent gets no number, and the
	// hub, which may take the question, takes it back. Its file stays until the
	// withdrawal is in the spool: the next start puts it there.
	if err := d.questions.Change(rec.ID, func(r *questions.Record) (string, string) {
		r.Spooled = true

		return "", ""
	}); err != nil {
		if d.takeBack(rec) {
			d.questions.Forget(rec.ID)
		} else {
			d.questions.Unload(rec.ID)
		}

		return err
	}

	return nil
}

// takeBack puts into the spool the withdrawal of a question nobody got the number
// of: true when the spool took it. The hub withdraws the question if it took it,
// and has nothing to take back if it never did.
func (d *Daemon) takeBack(rec *questions.Record) bool {
	return questions.TakeBack(d.spool, rec, d.now(), d.logger)
}

// projectOf is the project a question is of: its mission's, which is this
// machine's, or, for a session opened by hand, the one named or the one whose
// directory holds the asking cwd. The answer to a question of no mission wakes
// nobody: `agentink-cli answer` on the machine takes it.
func (d *Daemon) projectOf(req api.AskRequest, mission string) (string, error) {
	if mission != "" {
		m := d.missions.Find(mission)
		if m == nil {
			return "", errNotItsMission
		}

		rec := d.missions.RecordOf(m)
		if req.Project != "" && req.Project != rec.Project {
			return "", errNotItsMission
		}

		return rec.Project, nil
	}

	if req.Project != "" {
		if _, ok := d.projects.All()[req.Project]; ok || d.mayUse(req.Project) {
			return req.Project, nil
		}

		return "", errNoProjectHere
	}

	return d.projectAt(req.Cwd)
}

// projectAt is the project whose directory, the nearest, holds cwd.
func (d *Daemon) projectAt(cwd string) (string, error) {
	best, project := "", ""

	consider := func(slug, dir string) {
		if dir != "" && within(cwd, dir) && len(dir) > len(best) {
			best, project = dir, slug
		}
	}

	for slug, dir := range d.projects.All() {
		consider(slug, dir)
	}

	for _, m := range d.missions.List() {
		rec := d.missions.RecordOf(m)
		consider(rec.Project, rec.Dir)
	}

	if project == "" {
		return "", errNoProjectHere
	}

	return project, nil
}

// mayUse is true for a project the hub last let this machine see.
func (d *Daemon) mayUse(project string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return slices.Contains(d.known.Projects, project)
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return path != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// withdraw puts the withdrawal of an asked question into the spool, then writes it
// down.
func (d *Daemon) withdraw(id, reason string) error {
	rec, ok := d.questions.Get(id)
	if !ok || rec.Status != questions.StatusAsked {
		return errNotAsked
	}

	if _, err := d.spool.Add(questions.Withdrawal(&rec, reason, d.now()), ""); err != nil {
		return err
	}

	withdrawn := false

	err := d.questions.Change(id, func(r *questions.Record) (string, string) {
		if r.Status != questions.StatusAsked {
			return "", "" // answered in between: the hub says so of the withdrawal
		}

		r.Status, withdrawn = questions.StatusWithdrawn, true

		return questions.EventQuestionWithdrawn, ""
	})
	if err == nil && !withdrawn {
		err = errNotAsked
	}

	return err
}

func (d *Daemon) handleQuestion(w http.ResponseWriter, r *http.Request) {
	rec, ok := d.questions.Get(r.PathValue("id"))
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, questions.ErrNoQuestion)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, rec.View())
}

// handleWithdraw takes back a question asked here, while it awaits an answer.
func (d *Daemon) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := d.questions.Get(id); !ok {
		httpapi.WriteError(w, http.StatusNotFound, questions.ErrNoQuestion)

		return
	}

	var req api.WithdrawQuestionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	// The spool first: a withdrawal the hub may never hear of is none. A crash after
	// it leaves the question asked with its withdrawal in the spool, and the next
	// start settles it.
	d.withdrawing.Lock()
	err := d.withdraw(id, req.Reason)
	d.withdrawing.Unlock()

	rec, _ := d.questions.Get(id)

	switch {
	case errors.Is(err, errNotAsked):
		httpapi.WriteError(w, http.StatusConflict, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, rec.View())
	}
}

// handleEvents lets `agentink-cli ask --wait` hear of one question asked here.
func (d *Daemon) handleEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutPrefix(r.URL.Query().Get("subject"), "question/")
	if _, mine := d.questions.Get(id); !ok || !mine {
		httpapi.WriteError(w, http.StatusNotFound, questions.ErrNoQuestion)

		return
	}

	d.questions.Live.ServeHTTP(w, r)
}

// answering takes the answers of the questions asked here; the rest goes to the
// executor of the missions.
type answering struct {
	Executor

	d *Daemon
}

func (a answering) Execute(ctx context.Context, c *hostpb.Command) ledger.Outcome {
	if ans := c.GetAnswers(); ans != nil {
		return a.d.answer(ctx, ans)
	}

	if s := c.GetBranchSettled(); s != nil {
		return a.d.branches.Settle(ctx, s)
	}

	return a.Executor.Execute(ctx, c)
}

// answer keeps the owner's answers of one round, then wakes the mission's agent
// once, with the question ids and `agentink-cli answer` only: the answer is data, never an
// instruction (ADR 0013). An answer whose agent was not woken stays with its
// question.
func (d *Daemon) answer(ctx context.Context, c *hostpb.Answers) ledger.Outcome {
	waiting, err := d.waiting(c)
	if err != nil {
		return ledger.Refused(err)
	}

	if len(waiting) == 0 {
		return ledger.Outcome{State: ledger.StateDone} // woken already: this is the same answer again
	}

	for _, a := range c.GetAnswers() {
		if !slices.Contains(waiting, a.GetQuestionId()) {
			continue
		}

		err := d.questions.Change(a.GetQuestionId(), func(r *questions.Record) (string, string) {
			now := d.now().UTC()

			r.Status, r.Refusal, r.Answer, r.ConfirmedAt = questions.StatusConfirmed, "", append(json.RawMessage(nil), a.GetAnswerJson()...), &now

			return questions.EventAnswerConfirmed, ""
		})
		if err != nil {
			return ledger.Outcome{State: ledger.StateUncertain, Reason: err.Error()}
		}
	}

	out := ledger.Outcome{State: ledger.StateDone}
	if c.GetMissionId() != "" {
		out = d.missions.Wake(ctx, c.GetMissionId(), agentruntime.WakePrompt(c.GetBatchId(), c.GetRoundId(), waiting))
	}

	if out.State == ledger.StateDone {
		d.delivered(waiting)
	}

	return out
}

// waiting checks that each answer is one of the mission's questions here, and gives
// the questions whose agent was not woken yet.
func (d *Daemon) waiting(c *hostpb.Answers) ([]string, error) {
	var waiting []string

	for _, a := range c.GetAnswers() {
		id := a.GetQuestionId()

		rec, ok := d.questions.Get(id)
		if !ok || rec.MissionID != c.GetMissionId() {
			return nil, fmt.Errorf("%w: %s", errNotItsQuestion, id)
		}

		var got struct {
			ID string `json:"question_id"`
		}

		if contracts.Validate(contracts.Answer, a.GetAnswerJson()) != nil || json.Unmarshal(a.GetAnswerJson(), &got) != nil || got.ID != id {
			return nil, fmt.Errorf("%w: %s", errNotAnAnswer, id)
		}

		if rec.Status != questions.StatusDelivered {
			waiting = append(waiting, id)
		}
	}

	return waiting, nil
}

// delivered marks the questions whose agent was woken.
func (d *Daemon) delivered(ids []string) {
	for _, id := range ids {
		err := d.questions.Change(id, func(r *questions.Record) (string, string) {
			r.Status = questions.StatusDelivered

			return questions.EventAnswerDelivered, ""
		})
		if err != nil {
			d.logger.Warn("a delivered answer is not stored as delivered", slog.String("question", id), slog.Any("error", err))
		}
	}
}

// closeQuestions ends the streams of `agentink-cli ask --wait`.
func (d *Daemon) closeQuestions() {
	if d.questions != nil {
		d.questions.Live.Close()
	}
}
