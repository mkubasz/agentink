// Package questions keeps the questions that agents asked on a registered
// machine, on its disk and in step with the spool, so that `agentink-cli ask`
// and `agentink-cli answer` work without a link (ADR 0022).
package questions

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// The items of the questions, and where a question asked here stands. The hub
// keeps the Inbox; the machine keeps its own questions.
const (
	KindQuestion = "question"
	KindWithdraw = "withdraw"

	StatusAsked     = "asked"
	StatusRefused   = "refused"
	StatusConfirmed = "confirmed"
	StatusDelivered = "delivered"
	StatusWithdrawn = "withdrawn"

	// The events that `agentink-cli ask --wait` hears on this machine's socket.
	EventAnswerConfirmed   = "AnswerConfirmed"
	EventAnswerDelivered   = "AnswerDelivered"
	EventQuestionWithdrawn = "QuestionWithdrawn"
	EventQuestionRefused   = "QuestionRefused"

	// keepQuestions is how many settled questions stay known here.
	keepQuestions = 1000
)

// ErrNoQuestion is the error of a question that is not on this machine.
var ErrNoQuestion = errors.New("no such question on this machine")

// Record is what the disk knows of a question asked here.
type Record struct {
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

func (r *Record) settled() bool {
	return r.Status != StatusAsked && r.Status != StatusConfirmed
}

// Store holds the questions that agents asked on this machine.
type Store struct {
	dir    string
	now    func() time.Time
	logger *slog.Logger
	Live   *httpapi.SSEBroker

	WriteFile func(path string, raw []byte) error // atomicfile.Write; a test's own fails

	mu  sync.Mutex
	all map[string]*Record
}

// Open reads the questions that the disk holds.
func Open(dataDir string, now func() time.Time, logger *slog.Logger) (*Store, error) {
	q := &Store{
		dir: filepath.Join(dataDir, "host", "questions"), now: now, logger: logger,
		Live: httpapi.NewSSEBroker(), all: map[string]*Record{}, WriteFile: atomicfile.Write,
	}

	if err := os.MkdirAll(q.dir, 0o700); err != nil {
		return nil, fmt.Errorf("daemon: questions: %w", err)
	}

	names, err := filepath.Glob(filepath.Join(q.dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("daemon: questions: %w", err)
	}

	for _, name := range names {
		raw, err := os.ReadFile(name) //nolint:gosec // in the daemon's own data directory
		if err != nil {
			return nil, fmt.Errorf("daemon: questions: %w", err)
		}

		var rec Record
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("daemon: %s: %w", name, err)
		}

		q.all[rec.ID] = &rec
	}

	return q, nil
}

// Get is a copy of a question, if it is here.
func (q *Store) Get(id string) (Record, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.all[id]
	if !ok {
		return Record{}, false
	}

	return *rec, true
}

// Change writes a question down after do, and tells who waits for it.
func (q *Store) Change(id string, do func(*Record) (event, reason string)) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.all[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoQuestion, id)
	}

	was := *rec

	event, reason := do(rec)
	if err := q.write(rec); err != nil {
		*rec = was

		return err
	}

	if event != "" {
		q.Live.Publish(api.EventStreamMessage{
			ID: eventlog.NewID(q.now()), Type: event, Project: rec.Project, Subject: "question/" + rec.ID, At: q.now().UTC(), Reason: reason,
		})
	}

	return nil
}

// Add stores a new question on the disk and then here.
func (q *Store) Add(rec *Record) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if err := q.write(rec); err != nil {
		return err
	}

	q.all[rec.ID] = rec
	q.trim()

	return nil
}

// Unload forgets a question here and keeps its file, for the next start.
func (q *Store) Unload(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	delete(q.all, id)
}

// Forget drops a question that was not asked, and its file.
func (q *Store) Forget(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.drop(id, "a question that was not asked")
}

func (q *Store) write(rec *Record) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("daemon: question: %w", err)
	}

	if err := q.WriteFile(filepath.Join(q.dir, rec.ID+".json"), raw); err != nil {
		return fmt.Errorf("daemon: question: %w", err)
	}

	return nil
}

// trim forgets the questions settled first. The caller holds q.mu.
func (q *Store) trim() {
	var settled []*Record

	for _, rec := range q.all {
		if rec.settled() {
			settled = append(settled, rec)
		}
	}

	if len(settled) <= keepQuestions {
		return
	}

	slices.SortFunc(settled, func(a, b *Record) int { return a.AskedAt.Compare(b.AskedAt) })

	for _, rec := range settled[:len(settled)-keepQuestions] {
		if err := os.Remove(filepath.Join(q.dir, rec.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			q.logger.Warn("an old question stays", slog.String("question", rec.ID), slog.Any("error", err))

			continue
		}

		delete(q.all, rec.ID)
	}
}

// Reconcile settles, at start, what a crash left between the questions and their
// items in the spool: a withdrawal or a refusal that the spool holds counts, and a
// question that never reached the spool goes, since its `agentink-cli ask` got no number.
// A question whose item the hub took leaves nothing in the spool: it stays.
func (q *Store) Reconcile(s *spool.Spool) {
	for _, rec := range q.settle(spoolViewOf(s)) {
		// The hub's refusal of it goes too: sent again, it would ask the owner a
		// question nobody waits for. Until it is gone, the question stays.
		if err := s.DropRefused(KindQuestion, func(item *hostpb.Item) bool { return OfItem(item) == rec.ID }); err != nil {
			q.logger.Warn("a refused question nobody got the number of stays", slog.String("question", rec.ID), slog.Any("error", err))

			continue
		}

		// The hub may have taken it: it is taken back, and forgotten once that is in
		// the spool; else the next start tries again.
		if TakeBack(s, rec, q.now(), q.logger) {
			q.Forget(rec.ID)
		}
	}
}

// settle brings the questions to what the spool says of them, and gives those
// whose number nobody got.
func (q *Store) settle(v spoolView) []*Record {
	q.mu.Lock()
	defer q.mu.Unlock()

	var orphans []*Record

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

	s.Each([]string{KindQuestion, KindWithdraw}, func(item *hostpb.Item, refusal string) {
		id := OfItem(item)

		switch {
		case id == "":
		case item.GetKind() == KindWithdraw && refusal == "":
			v.withdrawing[id] = true
		case item.GetKind() == KindQuestion && refusal == "":
			v.pending[id] = true
		case item.GetKind() == KindQuestion:
			v.refused[id] = refusal
		}
	})

	return v
}

// orphan is true for a question asked and not marked as in the spool: the agent
// got no number for it, whether its item reached the spool or not.
func (v spoolView) orphan(rec *Record) bool {
	return rec.Status == StatusAsked && !rec.Spooled
}

// settle brings a question to what the spool says of it: true when it changed.
func (v spoolView) settle(rec *Record) bool {
	was := *rec
	pending, refused := v.pending[rec.ID], v.refused[rec.ID]

	switch {
	case rec.Status == StatusAsked && v.withdrawing[rec.ID]:
		rec.Status = StatusWithdrawn
	case rec.Status == StatusRefused && pending:
		rec.Status, rec.Refusal = StatusAsked, ""
	case rec.Status == StatusAsked && !pending && refused != "":
		rec.Status, rec.Refusal = StatusRefused, refused
	}

	rec.Spooled = rec.Spooled || pending || refused != ""

	return rec.Status != was.Status || rec.Spooled != was.Spooled
}

// drop forgets a question and its file. The caller holds q.mu.
func (q *Store) drop(id, what string) {
	if err := os.Remove(filepath.Join(q.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		q.logger.Warn(what+" stays on the disk", slog.String("question", id), slog.Any("error", err))

		return
	}

	delete(q.all, id)
}

// OfItem is the question an item of the spool is about.
func OfItem(item *hostpb.Item) string {
	var p struct {
		ID string `json:"question_id"`
	}

	_ = json.Unmarshal(item.GetPayload(), &p)

	return p.ID
}

// Told hears what became of a question's item: the hub refused it, with the
// reason, or the owner sent it again (reason ""). The spool calls it under its
// lock.
func (q *Store) Told(item *hostpb.Item, reason string) {
	if item.GetKind() != KindQuestion {
		return
	}

	id := OfItem(item)
	if id == "" {
		return
	}

	err := q.Change(id, func(r *Record) (string, string) {
		r.Spooled = true // its item was in the spool

		if reason == "" {
			if r.Status == StatusRefused {
				r.Status, r.Refusal = StatusAsked, ""
			}

			return "", ""
		}

		if r.Status != StatusAsked {
			return "", ""
		}

		r.Status, r.Refusal = StatusRefused, reason

		return EventQuestionRefused, reason
	})
	if err != nil && !errors.Is(err, ErrNoQuestion) {
		q.logger.Warn("the state of a question is not stored", slog.String("question", id), slog.Any("error", err))
	}
}

// View shows a question to `agentink-cli` on this machine.
func (r Record) View() api.Question {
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

// TakeBack puts into the spool the withdrawal of a question nobody got the number
// of: true when the spool took it.
func TakeBack(s *spool.Spool, rec *Record, now time.Time, logger *slog.Logger) bool {
	seq, err := s.Add(Withdrawal(rec, ReasonUnasked, now), "")
	if seq == nil {
		logger.Warn("a question nobody got the number of is not taken back yet", slog.String("question", rec.ID), slog.Any("error", err))

		return false
	}

	return true
}

// ReasonUnasked is why a question nobody got the number of is taken back.
const ReasonUnasked = "the machine lost the question before its agent got its number"

// Withdrawal is the item that takes a question back at the hub.
func Withdrawal(rec *Record, reason string, at time.Time) *hostpb.Item {
	payload, _ := json.Marshal(map[string]string{"question_id": rec.ID, "reason": reason})

	return &hostpb.Item{Kind: KindWithdraw, Project: rec.Project, MissionId: rec.MissionID, At: at.UTC().Format(api.HostTime), Payload: payload}
}
