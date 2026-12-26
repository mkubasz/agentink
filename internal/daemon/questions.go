package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// The items of the questions, and where a question asked here stands. The hub
// keeps the Inbox; the machine keeps its own questions, so that `agentink-cli ask` and
// `agentink-cli answer` work without a link (ADR 0022).
const (
	kindQuestion = "question"
	kindWithdraw = "withdraw"

	questionAsked     = "asked"
	questionRefused   = "refused"
	questionConfirmed = "confirmed"
	questionDelivered = "delivered"
	questionWithdrawn = "withdrawn"

	// The events that `agentink-cli ask --wait` hears on this machine's socket.
	eventAnswerConfirmed   = "AnswerConfirmed"
	eventAnswerDelivered   = "AnswerDelivered"
	eventQuestionWithdrawn = "QuestionWithdrawn"
	eventQuestionRefused   = "QuestionRefused"

	// keepQuestions is how many settled questions stay known here.
	keepQuestions = 1000
)

var (
	errNoQuestion     = errors.New("no such question on this machine")
	errNotItsQuestion = errors.New("the question is not of this machine")
	errNotItsMission  = errors.New("the mission is not of this machine")
	errNoProjectHere  = errors.New("no such project on this machine: name one with --project")
	errNotAsked       = errors.New("only a question still awaiting an answer can be withdrawn")
	errNotAnAnswer    = errors.New("the answer is not one of its question")
)

// questionRecord is what the disk knows of a question asked here.
type questionRecord struct {
	ID          string          `json:"id"`
	Project     string          `json:"project"`
	MissionID   string          `json:"mission_id,omitempty"`
	Question    json.RawMessage `json:"question"`
	Status      string          `json:"status"`
	Refusal     string          `json:"refusal,omitempty"`
	Answer      json.RawMessage `json:"answer,omitempty"`
	AskedAt     time.Time       `json:"asked_at"`
	ConfirmedAt *time.Time      `json:"confirmed_at,omitempty"`
	// Spooled: its item went into the spool, so the hub hears of it. A question
	// asked without it is one whose `agentink-cli ask` never got its number.
	Spooled bool `json:"spooled,omitempty"`
}

func (r *questionRecord) settled() bool {
	return r.Status != questionAsked && r.Status != questionConfirmed
}

// questions are the questions that agents asked on this machine.
type questions struct {
	dir    string
	now    func() time.Time
	logger *slog.Logger
	live   *httpapi.SSEBroker

	writeFile func(path string, raw []byte) error // atomicfile.Write; a test's own fails

	mu  sync.Mutex
	all map[string]*questionRecord
}

func openQuestions(dataDir string, now func() time.Time, logger *slog.Logger) (*questions, error) {
	q := &questions{
		dir: filepath.Join(dataDir, "host", "questions"), now: now, logger: logger,
		live: httpapi.NewSSEBroker(), all: map[string]*questionRecord{}, writeFile: atomicfile.Write,
	}

	if err := os.MkdirAll(q.dir, 0o700); err != nil {
		return nil, fmt.Errorf("hostd: questions: %w", err)
	}

	names, err := filepath.Glob(filepath.Join(q.dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("hostd: questions: %w", err)
	}

	for _, name := range names {
		raw, err := os.ReadFile(name) //nolint:gosec // in the daemon's own data directory
		if err != nil {
			return nil, fmt.Errorf("hostd: questions: %w", err)
		}

		var rec questionRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("hostd: %s: %w", name, err)
		}

		q.all[rec.ID] = &rec
	}

	return q, nil
}

func (q *questions) get(id string) (questionRecord, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.all[id]
	if !ok {
		return questionRecord{}, false
	}

	return *rec, true
}

// change writes a question down after do, and tells who waits for it.
func (q *questions) change(id string, do func(*questionRecord) (event, reason string)) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.all[id]
	if !ok {
		return fmt.Errorf("%w: %s", errNoQuestion, id)
	}

	was := *rec

	event, reason := do(rec)
	if err := q.write(rec); err != nil {
		*rec = was

		return err
	}

	if event != "" {
		q.live.Publish(api.EventStreamMessage{
			ID: eventlog.NewID(q.now()), Type: event, Project: rec.Project, Subject: "question/" + rec.ID, At: q.now().UTC(), Reason: reason,
		})
	}

	return nil
}

func (q *questions) add(rec *questionRecord) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if err := q.write(rec); err != nil {
		return err
	}

	q.all[rec.ID] = rec
	q.trim()

	return nil
}

// unload forgets a question here and keeps its file, for the next start.
func (q *questions) unload(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	delete(q.all, id)
}

func (q *questions) forget(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.drop(id, "a question that was not asked")
}

func (q *questions) write(rec *questionRecord) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("hostd: question: %w", err)
	}

	if err := q.writeFile(filepath.Join(q.dir, rec.ID+".json"), raw); err != nil {
		return fmt.Errorf("hostd: question: %w", err)
	}

	return nil
}

// trim forgets the questions settled first. The caller holds q.mu.
func (q *questions) trim() {
	var settled []*questionRecord

	for _, rec := range q.all {
		if rec.settled() {
			settled = append(settled, rec)
		}
	}

	if len(settled) <= keepQuestions {
		return
	}

	slices.SortFunc(settled, func(a, b *questionRecord) int { return a.AskedAt.Compare(b.AskedAt) })

	for _, rec := range settled[:len(settled)-keepQuestions] {
		if err := os.Remove(filepath.Join(q.dir, rec.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			q.logger.Warn("an old question stays", slog.String("question", rec.ID), slog.Any("error", err))

			continue
		}

		delete(q.all, rec.ID)
	}
}

// reconcile settles, at start, what a crash left between the questions and their
// items in the spool: a withdrawal or a refusal that the spool holds counts, and a
// question that never reached the spool goes, since its `agentink-cli ask` got no number.
// A question whose item the hub took leaves nothing in the spool: it stays.
func (q *questions) reconcile(s *spool.Spool) {
	for _, rec := range q.settle(spoolViewOf(s)) {
		// The hub's refusal of it goes too: sent again, it would ask the owner a
		// question nobody waits for. Until it is gone, the question stays.
		if err := s.DropRefused(kindQuestion, func(item *hostpb.Item) bool { return questionOfItem(item) == rec.ID }); err != nil {
			q.logger.Warn("a refused question nobody got the number of stays", slog.String("question", rec.ID), slog.Any("error", err))

			continue
		}

		// The hub may have taken it: it is taken back, and forgotten once that is in
		// the spool; else the next start tries again.
		if takeBack(s, rec, q.now(), q.logger) {
			q.forget(rec.ID)
		}
	}
}

// settle brings the questions to what the spool says of them, and gives those
// whose number nobody got.
func (q *questions) settle(v spoolView) []*questionRecord {
	q.mu.Lock()
	defer q.mu.Unlock()

	var orphans []*questionRecord

	for id, rec := range q.all {
		if v.orphan(rec) {
			orphans = append(orphans, rec)

			continue
		}

		was := *rec
		if !v.settle(rec) {
			continue
		}

		if err := q.write(rec); err != nil {
			*rec = was

			q.logger.Warn("a question stays as a crash left it", slog.String("question", id), slog.Any("error", err))
		}
	}

	return orphans
}

// spoolView is what the spool holds of the questions: the items still to go, and
// those the hub refused, with why.
type spoolView struct {
	pending, withdrawing map[string]bool
	refused              map[string]string
}

func spoolViewOf(s *spool.Spool) spoolView {
	v := spoolView{pending: map[string]bool{}, withdrawing: map[string]bool{}, refused: map[string]string{}}

	s.Each([]string{kindQuestion, kindWithdraw}, func(item *hostpb.Item, refusal string) {
		id := questionOfItem(item)

		switch {
		case id == "":
		case item.GetKind() == kindWithdraw && refusal == "":
			v.withdrawing[id] = true
		case item.GetKind() == kindQuestion && refusal == "":
			v.pending[id] = true
		case item.GetKind() == kindQuestion:
			v.refused[id] = refusal
		}
	})

	return v
}

// orphan is true for a question asked and not marked as in the spool: the agent
// got no number for it, whether its item reached the spool or not.
func (v spoolView) orphan(rec *questionRecord) bool {
	return rec.Status == questionAsked && !rec.Spooled
}

// settle brings a question to what the spool says of it: true when it changed.
func (v spoolView) settle(rec *questionRecord) bool {
	was := *rec
	pending, refused := v.pending[rec.ID], v.refused[rec.ID]

	switch {
	case rec.Status == questionAsked && v.withdrawing[rec.ID]:
		rec.Status = questionWithdrawn
	case rec.Status == questionRefused && pending:
		rec.Status, rec.Refusal = questionAsked, ""
	case rec.Status == questionAsked && !pending && refused != "":
		rec.Status, rec.Refusal = questionRefused, refused
	}

	rec.Spooled = rec.Spooled || pending || refused != ""

	return rec.Status != was.Status || rec.Spooled != was.Spooled
}

// drop forgets a question and its file. The caller holds q.mu.
func (q *questions) drop(id, what string) {
	if err := os.Remove(filepath.Join(q.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		q.logger.Warn(what+" stays on the disk", slog.String("question", id), slog.Any("error", err))

		return
	}

	delete(q.all, id)
}

// questionOfItem is the question an item of the spool is about.
func questionOfItem(item *hostpb.Item) string {
	var p struct {
		ID string `json:"question_id"`
	}

	_ = json.Unmarshal(item.GetPayload(), &p)

	return p.ID
}

// told hears what became of a question's item: the hub refused it, with the
// reason, or the owner sent it again (reason ""). The spool calls it under its
// lock.
func (q *questions) told(item *hostpb.Item, reason string) {
	if item.GetKind() != kindQuestion {
		return
	}

	id := questionOfItem(item)
	if id == "" {
		return
	}

	err := q.change(id, func(r *questionRecord) (string, string) {
		r.Spooled = true // its item was in the spool

		if reason == "" {
			if r.Status == questionRefused {
				r.Status, r.Refusal = questionAsked, ""
			}

			return "", ""
		}

		if r.Status != questionAsked {
			return "", ""
		}

		r.Status, r.Refusal = questionRefused, reason

		return eventQuestionRefused, reason
	})
	if err != nil && !errors.Is(err, errNoQuestion) {
		q.logger.Warn("the state of a question is not stored", slog.String("question", id), slog.Any("error", err))
	}
}

// view shows a question to `agentink-cli` on this machine.
func (r questionRecord) view() api.Question {
	var f struct {
		Kind     string   `json:"kind"`
		Title    string   `json:"title"`
		Critical bool     `json:"critical"`
		SpecID   string   `json:"spec_id"`
		RoundID  string   `json:"round_id"`
		PlanID   string   `json:"plan_id"`
		Area     string   `json:"area"`
		Tags     []string `json:"tags"`
	}

	_ = json.Unmarshal(r.Question, &f)

	var a struct {
		Words string `json:"words"`
	}

	_ = json.Unmarshal(r.Answer, &a)

	return api.Question{
		QuestionID: r.ID, Project: r.Project, Rev: 1, Kind: f.Kind, Title: f.Title, Critical: f.Critical, Status: r.Status,
		SpecID: f.SpecID, MissionID: r.MissionID, RoundID: f.RoundID, PlanID: f.PlanID, Area: f.Area, Tags: f.Tags,
		Question: r.Question, AskedAt: r.AskedAt, Answer: r.Answer, Words: a.Words, ConfirmedAt: r.ConfirmedAt, Refusal: r.Refusal,
	}
}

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

	switch err := d.ask(&questionRecord{ID: id, Project: project, MissionID: mission, Question: question, Status: questionAsked, AskedAt: now}, payload); {
	case errors.Is(err, spool.ErrTooLarge):
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusCreated, api.AskResponse{QuestionID: id, Project: project, Rev: 1, Status: questionAsked})
	}
}

// ask writes the question down, then puts it into the spool.
func (d *Daemon) ask(rec *questionRecord, payload []byte) error {
	if err := d.questions.add(rec); err != nil {
		return err
	}

	seq, err := d.spool.Add(&hostpb.Item{
		Kind: kindQuestion, Project: rec.Project, MissionId: rec.MissionID, At: rec.AskedAt.Format(api.HostTime), Payload: payload,
	}, "")
	if seq == nil {
		d.questions.forget(rec.ID)

		return err
	}

	if err != nil {
		d.logger.Warn("the spool kept a question but not all it held before", slog.Any("error", err))
	}

	// Unmarked, it is an orphan, as after a crash: the agent gets no number, and the
	// hub, which may take the question, takes it back. Its file stays until the
	// withdrawal is in the spool: the next start puts it there.
	if err := d.questions.change(rec.ID, func(r *questionRecord) (string, string) {
		r.Spooled = true

		return "", ""
	}); err != nil {
		if d.takeBack(rec) {
			d.questions.forget(rec.ID)
		} else {
			d.questions.unload(rec.ID)
		}

		return err
	}

	return nil
}

// takeBack puts into the spool the withdrawal of a question nobody got the number
// of: true when the spool took it. The hub withdraws the question if it took it,
// and has nothing to take back if it never did.
func (d *Daemon) takeBack(rec *questionRecord) bool {
	return takeBack(d.spool, rec, d.now(), d.logger)
}

func takeBack(s *spool.Spool, rec *questionRecord, now time.Time, logger *slog.Logger) bool {
	seq, err := s.Add(withdrawal(rec, reasonUnasked, now), "")
	if seq == nil {
		logger.Warn("a question nobody got the number of is not taken back yet", slog.String("question", rec.ID), slog.Any("error", err))

		return false
	}

	return true
}

// reasonUnasked is why a question nobody got the number of is taken back.
const reasonUnasked = "the machine lost the question before its agent got its number"

// withdrawal is the item that takes a question back at the hub.
func withdrawal(rec *questionRecord, reason string, at time.Time) *hostpb.Item {
	payload, _ := json.Marshal(map[string]string{"question_id": rec.ID, "reason": reason})

	return &hostpb.Item{Kind: kindWithdraw, Project: rec.Project, MissionId: rec.MissionID, At: at.UTC().Format(api.HostTime), Payload: payload}
}

// projectOf is the project a question is of: its mission's, which is this
// machine's, or, for a session opened by hand, the one named or the one whose
// directory holds the asking cwd. The answer to a question of no mission wakes
// nobody: `agentink-cli answer` on the machine takes it.
func (d *Daemon) projectOf(req api.AskRequest, mission string) (string, error) {
	if mission != "" {
		m := d.missions.find(mission)
		if m == nil {
			return "", errNotItsMission
		}

		rec := d.missions.record(m)
		if req.Project != "" && req.Project != rec.Project {
			return "", errNotItsMission
		}

		return rec.Project, nil
	}

	if req.Project != "" {
		if _, ok := d.projects.all()[req.Project]; ok || d.mayUse(req.Project) {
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

	for slug, dir := range d.projects.all() {
		consider(slug, dir)
	}

	for _, m := range d.missions.list() {
		rec := d.missions.record(m)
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
	rec, ok := d.questions.get(id)
	if !ok || rec.Status != questionAsked {
		return errNotAsked
	}

	if _, err := d.spool.Add(withdrawal(&rec, reason, d.now()), ""); err != nil {
		return err
	}

	withdrawn := false

	err := d.questions.change(id, func(r *questionRecord) (string, string) {
		if r.Status != questionAsked {
			return "", "" // answered in between: the hub says so of the withdrawal
		}

		r.Status, withdrawn = questionWithdrawn, true

		return eventQuestionWithdrawn, ""
	})
	if err == nil && !withdrawn {
		err = errNotAsked
	}

	return err
}

func (d *Daemon) handleQuestion(w http.ResponseWriter, r *http.Request) {
	rec, ok := d.questions.get(r.PathValue("id"))
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, errNoQuestion)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, rec.view())
}

// handleWithdraw takes back a question asked here, while it awaits an answer.
func (d *Daemon) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := d.questions.get(id); !ok {
		httpapi.WriteError(w, http.StatusNotFound, errNoQuestion)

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

	rec, _ := d.questions.get(id)

	switch {
	case errors.Is(err, errNotAsked):
		httpapi.WriteError(w, http.StatusConflict, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, rec.view())
	}
}

// handleEvents lets `agentink-cli ask --wait` hear of one question asked here.
func (d *Daemon) handleEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutPrefix(r.URL.Query().Get("subject"), "question/")
	if _, mine := d.questions.get(id); !ok || !mine {
		httpapi.WriteError(w, http.StatusNotFound, errNoQuestion)

		return
	}

	d.questions.live.ServeHTTP(w, r)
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
		return a.d.branches.settle(ctx, s)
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
		return refused(err)
	}

	if len(waiting) == 0 {
		return ledger.Outcome{State: ledger.StateDone} // woken already: this is the same answer again
	}

	for _, a := range c.GetAnswers() {
		if !slices.Contains(waiting, a.GetQuestionId()) {
			continue
		}

		err := d.questions.change(a.GetQuestionId(), func(r *questionRecord) (string, string) {
			now := d.now().UTC()

			r.Status, r.Refusal, r.Answer, r.ConfirmedAt = questionConfirmed, "", append(json.RawMessage(nil), a.GetAnswerJson()...), &now

			return eventAnswerConfirmed, ""
		})
		if err != nil {
			return ledger.Outcome{State: ledger.StateUncertain, Reason: err.Error()}
		}
	}

	out := ledger.Outcome{State: ledger.StateDone}
	if c.GetMissionId() != "" {
		out = d.missions.wake(ctx, c.GetMissionId(), domain.WakePrompt(c.GetBatchId(), c.GetRoundId(), waiting))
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

		rec, ok := d.questions.get(id)
		if !ok || rec.MissionID != c.GetMissionId() {
			return nil, fmt.Errorf("%w: %s", errNotItsQuestion, id)
		}

		var got struct {
			ID string `json:"question_id"`
		}

		if contracts.Validate(contracts.Answer, a.GetAnswerJson()) != nil || json.Unmarshal(a.GetAnswerJson(), &got) != nil || got.ID != id {
			return nil, fmt.Errorf("%w: %s", errNotAnAnswer, id)
		}

		if rec.Status != questionDelivered {
			waiting = append(waiting, id)
		}
	}

	return waiting, nil
}

// delivered marks the questions whose agent was woken.
func (d *Daemon) delivered(ids []string) {
	for _, id := range ids {
		err := d.questions.change(id, func(r *questionRecord) (string, string) {
			r.Status = questionDelivered

			return eventAnswerDelivered, ""
		})
		if err != nil {
			d.logger.Warn("a delivered answer is not stored as delivered", slog.String("question", id), slog.Any("error", err))
		}
	}
}

// closeQuestions ends the streams of `agentink-cli ask --wait`.
func (d *Daemon) closeQuestions() {
	if d.questions != nil {
		d.questions.live.Close()
	}
}
