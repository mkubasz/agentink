// Package deliveranswer reacts asynchronously to live AnswerConfirmed events
// and wakes active Rex agent sessions carrying ONLY question_id and
// `agentink-cli answer <id> --json` (never owner answer words; security.md §3 #13).
// A question asked on a registered machine goes back to that machine instead,
// as one command for each confirmed round, whose daemon wakes the agent there
// (ADR 0022).
package deliveranswer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/answerflow"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/outbox"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	defaultQueueSize   = 256
	defaultConcurrency = 8
	targetLockStripes  = 64
	defaultCmdTimeout  = 10 * time.Second
	orchestratorRex    = "rex"
	rexBlockIDPrefix   = "block:"
	// OutboxKind names the intents this worker writes (ADR 0053).
	OutboxKind = "answer-delivery"

	lostIntentReason     = "the hub stopped before the agent was woken; send the answer again"
	unknownOutcomeReason = "the hub stopped while the agent was being woken; send the answer again"

	macRexRelPath = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
)

// Delivery worker sentinel errors.
var (
	// ErrRexMissing is emitted in DeliveryFailed when rex cannot be found on disk.
	ErrRexMissing = errors.New("deliveranswer: rex binary not found")
	// ErrRetryAlreadyInFlight rejects duplicate concurrent retry wakes for one question.
	ErrRetryAlreadyInFlight = errors.New("deliveranswer: retry already in flight for question")
	// ErrQueueFull reports that the bounded async wake queue is saturated.
	ErrQueueFull = errors.New("deliveranswer: delivery queue is full")
	// ErrWorkerClosed reports that the delivery worker has already shut down.
	ErrWorkerClosed = errors.New("deliveranswer: worker is closed")
	// ErrNoRexTarget reports that a question has no rex orchestrator target.
	ErrNoRexTarget = errors.New("deliveranswer: question has no rex target")
)

// HostAnswers is one confirmed round of a machine's questions, or one answer: it
// wakes the mission's agent once (ADR 0013, decision 4).
type HostAnswers struct {
	MissionID   string
	RoundID     string
	BatchID     string
	QuestionIDs []string
}

// Hosts puts answers on the link to a registered machine. The machine says later
// how it went, and SettleHost writes that down.
type Hosts interface {
	SendAnswers(ctx context.Context, host string, a HostAnswers) error
}

// SanitizeReason is redact.Reason, for what a DeliveryFailed event carries
// (ADR 0023).
func SanitizeReason(raw string) string { return redact.Reason(raw) }

// Publisher appends delivery events to the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Runner executes one rex CLI invocation.
type Runner func(ctx context.Context, args ...string) error

// Options configures the delivery worker.
type Options struct {
	Bus         Publisher
	Refs        *runtime.Refs
	RexBin      string
	CmdTimeout  time.Duration
	QueueSize   int
	Concurrency int
	Runner      Runner
	Hosts       Hosts // nil: the answers of a machine's questions stay where they are
	// Outbox records each wake of a Rex agent as an intent before it runs and a
	// result after (ADR 0053). Nil keeps the in-memory queue alone. A machine's
	// answers do not use it: the link already resends them on start.
	Outbox *outbox.Executor
	Logger *slog.Logger
	Now    func() time.Time
}

type job struct {
	questionID    string
	questionIDs   []string
	batchID       string
	roundID       string
	project       string
	causationID   string
	intentID      string // the outbox intent this wake carries out; empty without an outbox
	inFlightToken uint64
	ref           runtime.AgentRef
}

// intentPayload is what an intent keeps of a wake: the question ids and the
// round, never the owner's words and never the pane (it is looked up again).
type intentPayload struct {
	QuestionIDs []string `json:"question_ids"`
	BatchID     string   `json:"batch_id,omitempty"`
	RoundID     string   `json:"round_id,omitempty"`
}

// outcomeData is the data of AnswerDelivered and DeliveryFailed. The fields
// are in the order the JSON has always had (contracts/events/agents/v1).
type outcomeData struct {
	BatchID      string `json:"batch_id,omitempty"`
	Orchestrator string `json:"orchestrator"`
	QuestionID   string `json:"question_id"`
	Reason       string `json:"reason,omitempty"`
}

// Worker delivers wake-up notifications asynchronously.
type Worker struct {
	bus        Publisher
	refs       *runtime.Refs
	cmdTimeout time.Duration
	runner     Runner
	rex        bool // a Rex here is to be woken: a binary or a runner was given
	hosts      Hosts
	outbox     *outbox.Executor
	logger     *slog.Logger
	now        func() time.Time

	stateMu sync.Mutex
	latest  map[string]string          // question id -> the newest intent that wakes for it
	settled map[string]map[string]bool // intent id -> question ids whose result is in the log
	inUse   map[string]bool            // project -> the log holds an intent, so the outbox was on
	lost    map[string]lostAnswer      // question id -> a confirmed answer with no intent and no result yet

	mu          sync.Mutex
	closed      bool
	inFlight    map[string]uint64
	inFlightSeq uint64
	targetLocks [targetLockStripes]sync.Mutex

	jobs   chan job
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// ResolveBinary resolves the rex CLI binary path. "auto" searches PATH and
// macOS's Rex Server app bundle; "" and "off" return "".
func ResolveBinary(spec string) string {
	switch strings.TrimSpace(spec) {
	case "", "off":
		return ""
	case "auto":
		if p, err := exec.LookPath("rex"); err == nil {
			return p
		}

		if home, err := os.UserHomeDir(); err == nil {
			candidate := filepath.Join(home, macRexRelPath)
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate
			}
		}

		return ""
	default:
		if p, err := exec.LookPath(spec); err == nil {
			return p
		}

		if st, err := os.Stat(spec); err == nil && !st.IsDir() {
			return spec
		}

		return ""
	}
}

// New starts a bounded asynchronous delivery worker.
func New(opts Options) *Worker {
	timeout := opts.CmdTimeout
	if timeout <= 0 {
		timeout = defaultCmdTimeout
	}

	qsize := opts.QueueSize
	if qsize <= 0 {
		qsize = defaultQueueSize
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	runner := opts.Runner
	rex := runner != nil || !isOff(opts.RexBin)

	if runner == nil {
		bin := ResolveBinary(opts.RexBin)
		if bin != "" {
			runner = execRunner(bin)
		} else {
			runner = func(context.Context, ...string) error { return ErrRexMissing }
		}
	}

	ctx, cancel := context.WithCancel(context.Background())

	w := &Worker{
		bus:        opts.Bus,
		refs:       opts.Refs,
		cmdTimeout: timeout,
		runner:     runner,
		rex:        rex,
		hosts:      opts.Hosts,
		outbox:     opts.Outbox,
		latest:     map[string]string{},
		settled:    map[string]map[string]bool{},
		inUse:      map[string]bool{},
		lost:       map[string]lostAnswer{},
		logger:     logger,
		now:        now,
		inFlight:   map[string]uint64{},
		jobs:       make(chan job, qsize),
		cancel:     cancel,
	}

	w.wg.Add(concurrency)

	for range concurrency {
		go w.loop(ctx)
	}

	return w
}

func isOff(spec string) bool {
	spec = strings.TrimSpace(spec)

	return spec == "" || spec == "off"
}

// takes says whether this worker delivers to ref.
func (w *Worker) takes(ref runtime.AgentRef) bool {
	switch ref.Orchestrator {
	case orchestratorRex:
		return w.rex
	case runtime.OrchestratorHost:
		return w.hosts != nil && ref.Host != ""
	default:
		return false
	}
}

// CanRetry says whether a confirmed question can be delivered once more.
func (w *Worker) CanRetry(qid string) bool {
	if w == nil || w.refs == nil {
		return false
	}

	ref, ok := w.refs.Get(qid)

	return ok && w.takes(ref)
}

func execRunner(bin string) Runner {
	return func(ctx context.Context, args ...string) error {
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // operator-configured rex binary

		var stderr bytes.Buffer

		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			return fmt.Errorf("rex %s: %w (%s)", args[0], err, strings.TrimSpace(stderr.String()))
		}

		return nil
	}
}

// Handle enqueues a live AnswerConfirmed or AnswerBatchConfirmed event for
// async rex delivery without blocking the HTTP confirmation handler.
func (w *Worker) Handle(ctx context.Context, e eventlog.Envelope) error {
	if w.refs == nil {
		return nil
	}

	switch e.Type {
	case runtime.EventConfirmed:
		return w.handleSingleConfirmed(ctx, e)
	case mission.EventBatchConfirmed:
		return w.handleBatchConfirmed(ctx, e)
	default:
		return nil
	}
}

func (w *Worker) handleSingleConfirmed(ctx context.Context, e eventlog.Envelope) error {
	var meta struct {
		DeliveryMode string `json:"delivery_mode"`
	}

	_ = json.Unmarshal(e.Data, &meta)
	if meta.DeliveryMode == "batch" {
		// Suppress per-question wake-up; AnswerBatchConfirmed delivers one grouped wake-up.
		return nil
	}

	qid := questionID(e.Subject)

	ref, ok := w.refs.Get(qid)
	if !ok || !w.takes(ref) {
		return nil
	}

	j := job{
		questionID:  qid,
		project:     e.Project,
		causationID: e.ID,
		ref:         ref,
	}

	if !w.record(ctx, &j, e.ID) {
		return nil
	}

	w.enqueueJob(ctx, j)

	return nil
}

func (w *Worker) handleBatchConfirmed(ctx context.Context, e eventlog.Envelope) error {
	var d struct {
		BatchID     string   `json:"batch_id"`
		RoundID     string   `json:"round_id"`
		QuestionIDs []string `json:"question_ids"`
	}

	if err := json.Unmarshal(e.Data, &d); err != nil || len(d.QuestionIDs) == 0 {
		return nil //nolint:nilerr // ignore malformed batch envelopes without crashing bus
	}

	groups := answerflow.PlanGroups(d.QuestionIDs, func(qid string) (runtime.AgentRef, bool) {
		ref, ok := w.refs.Get(qid)

		// Skip questions nobody here wakes for, unchanged.
		return ref, ok && w.takes(ref)
	})

	for i, g := range groups {
		j := job{
			questionIDs: g.QuestionIDs,
			batchID:     d.BatchID,
			roundID:     d.RoundID,
			project:     e.Project,
			causationID: e.ID,
			ref:         g.Target,
		}

		if w.record(ctx, &j, e.ID+"#"+strconv.Itoa(i)) {
			w.enqueueJob(ctx, j)
		}
	}

	return nil
}

func (w *Worker) enqueueJob(ctx context.Context, j job) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}

	w.inFlightSeq++
	j.inFlightToken = w.inFlightSeq

	select {
	case w.jobs <- j:
		w.markInFlightLocked(j)
		w.mu.Unlock()
	default:
		w.mu.Unlock()
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, "delivery queue full")
		w.complete(ctx, j, outbox.Failed, "delivery queue full")
	}
}

// RetryQuestion enqueues a manual wake-up retry for one confirmed question onto
// the existing bounded async delivery queue without blocking HTTP callers (ADR 0023).
func (w *Worker) RetryQuestion(ctx context.Context, project, qid string) error {
	if w.refs == nil {
		return ErrNoRexTarget
	}

	ref, ok := w.refs.Get(qid)
	if !ok || !w.takes(ref) {
		return ErrNoRexTarget
	}

	j := job{
		questionID: qid,
		project:    project,
		ref:        ref,
	}

	w.mu.Lock()

	if w.closed {
		w.mu.Unlock()

		return ErrWorkerClosed
	}

	if _, busy := w.inFlight[qid]; busy {
		w.mu.Unlock()

		return ErrRetryAlreadyInFlight
	}

	w.inFlightSeq++
	j.inFlightToken = w.inFlightSeq
	w.inFlight[qid] = j.inFlightToken
	w.mu.Unlock()

	// Each manual retry is its own request: its key is new, not an event's.
	w.record(ctx, &j, "retry:"+eventlog.NewID(w.now()))

	w.mu.Lock()

	var err error

	if w.closed {
		err = ErrWorkerClosed
	} else {
		select {
		case w.jobs <- j:
			w.mu.Unlock()

			return nil
		default:
			err = ErrQueueFull
		}
	}

	if w.inFlight[qid] == j.inFlightToken {
		delete(w.inFlight, qid)
	}
	w.mu.Unlock()
	w.complete(ctx, j, outbox.Failed, err.Error())

	return err
}

func (w *Worker) markInFlightLocked(j job) {
	if len(j.questionIDs) > 0 {
		for _, id := range j.questionIDs {
			w.inFlight[id] = j.inFlightToken
		}

		return
	}

	if j.questionID != "" {
		w.inFlight[j.questionID] = j.inFlightToken
	}
}

func (w *Worker) clearInFlight(j job) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(j.questionIDs) > 0 {
		for _, id := range j.questionIDs {
			if w.inFlight[id] == j.inFlightToken {
				delete(w.inFlight, id)
			}
		}

		return
	}

	if w.inFlight[j.questionID] == j.inFlightToken {
		delete(w.inFlight, j.questionID)
	}
}

// Close closes the queue, waits for queued deliveries to finish (bounded by
// command timeout), and cancels the worker context.
func (w *Worker) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}

	w.closed = true
	close(w.jobs)
	w.mu.Unlock()

	done := make(chan struct{})

	go func() {
		w.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(w.cmdTimeout + 2*time.Second):
		w.cancel()
		<-done
	}

	w.cancel()
}

func (w *Worker) loop(ctx context.Context) {
	defer w.wg.Done()

	for j := range w.jobs {
		w.deliverSerialized(ctx, j)
	}
}

func (w *Worker) deliverSerialized(ctx context.Context, j job) {
	defer w.clearInFlight(j)

	lock := w.targetLock(j.ref)
	lock.Lock()
	defer lock.Unlock()

	// The attempt is written before the effect. An intent that was begun or
	// completed already (a duplicate, a recovery that raced) is not run again,
	// and one whose attempt cannot be written waits for the next start.
	if j.intentID != "" && w.outbox != nil {
		ok, err := w.outbox.Begin(ctx, j.intentID)
		if err != nil {
			w.logger.Warn("deliveranswer: attempt not recorded, wake left for recovery", "intent", j.intentID, "err", err)

			return
		}

		if !ok {
			return
		}
	}

	w.deliver(ctx, j)
}

func (w *Worker) targetLock(ref runtime.AgentRef) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(ref.RexServer))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.RexSession))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.RexBlock))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.Host))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.MissionID))

	return &w.targetLocks[h.Sum32()%targetLockStripes]
}

func (w *Worker) deliver(ctx context.Context, j job) {
	if j.ref.Orchestrator == runtime.OrchestratorHost {
		w.deliverToHost(ctx, j)

		return
	}

	var (
		sendArgs, keyArgs []string
		err               error
	)

	if len(j.questionIDs) > 0 {
		sendArgs, keyArgs, err = buildRexBatchArgs(j.ref, j.batchID, j.roundID, j.questionIDs)
	} else {
		sendArgs, keyArgs, err = buildRexArgs(j.ref, j.questionID)
	}

	if err != nil {
		w.fail(ctx, j, err.Error())

		return
	}

	cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
	defer cancel()

	for _, args := range [][]string{sendArgs, keyArgs} {
		if err := w.runner(cmdCtx, args...); err != nil {
			w.fail(ctx, j, err.Error())

			return
		}
	}

	w.emitJobOutcome(ctx, j, runtime.EventDelivered, "")
	w.clearInFlight(j) // before the bookkeeping: the owner may send it again as soon as the result is out
	w.complete(ctx, j, outbox.Done, "")
}

// fail writes DeliveryFailed for every question of the job, then closes its intent.
func (w *Worker) fail(ctx context.Context, j job, reason string) {
	w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, reason)
	w.clearInFlight(j) // before the bookkeeping: the owner may retry as soon as the failure is out
	w.complete(ctx, j, outbox.Failed, SanitizeReason(reason))
}

// deliverToHost puts the answers on the link. Only the machine knows whether its
// agent was woken: SettleHost hears it when the command ends.
func (w *Worker) deliverToHost(ctx context.Context, j job) {
	ids := j.questionIDs
	if len(ids) == 0 {
		ids = []string{j.questionID}
	}

	a := HostAnswers{MissionID: j.ref.MissionID, RoundID: j.roundID, BatchID: j.batchID, QuestionIDs: ids}
	if err := w.hosts.SendAnswers(ctx, j.ref.Host, a); err != nil {
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, err.Error())
	}
}

// SettleHost writes down how a machine's answers command ended for one of its
// questions: delivered, or why not. An answer that was not delivered stays with
// its question, and the owner can send it again.
func (w *Worker) SettleHost(ctx context.Context, project, qid, batchID, reason string, delivered bool) {
	j := job{questionID: qid, batchID: batchID, project: project, ref: runtime.AgentRef{Orchestrator: runtime.OrchestratorHost}}

	if delivered {
		w.emit(ctx, j, qid, runtime.EventDelivered, "")

		return
	}

	w.emit(ctx, j, qid, runtime.EventDeliveryFailed, cmp.Or(reason, "the machine did not wake the agent"))
}

func (w *Worker) emitJobOutcome(ctx context.Context, j job, eventType, reason string) {
	if len(j.questionIDs) == 0 {
		w.emit(ctx, j, j.questionID, eventType, reason)

		return
	}

	for _, qid := range j.questionIDs {
		w.emit(ctx, j, qid, eventType, reason)
	}
}

func buildRexBatchArgs(ref runtime.AgentRef, batchID, roundID string, qids []string) ([]string, []string, error) {
	// Answer-as-data guardrail (security.md §3 #13): never include owner answer words or notes.
	return buildRexPromptArgs(ref, runtime.WakePrompt(batchID, roundID, qids))
}

func buildRexArgs(ref runtime.AgentRef, qid string) ([]string, []string, error) {
	// Answer-as-data guardrail (security.md §3 #13): never include owner answer words.
	return buildRexPromptArgs(ref, runtime.WakePrompt("", "", []string{qid}))
}

func buildRexPromptArgs(ref runtime.AgentRef, prompt string) ([]string, []string, error) {
	for _, v := range []string{ref.RexBlock, ref.RexSession, ref.RexServer} {
		if err := runtime.ValidateTarget(v); err != nil {
			return nil, nil, err
		}
	}

	if ref.RexBlock == "" && ref.RexSession == "" {
		return nil, nil, runtime.ErrNoTarget
	}

	base := []string{"--autostart=false"}
	if ref.RexServer != "" {
		base = append(base, "--server", ref.RexServer)
	}

	if session := rexSession(ref); session != "" {
		base = append(base, "--session", session)
	}

	if ref.RexBlock != "" {
		base = append(base, "--block", ref.RexBlock)
	}

	sendArgs := make([]string, 0, len(base)+3)
	sendArgs = append(sendArgs, "send")
	sendArgs = append(sendArgs, base...)
	sendArgs = append(sendArgs, "--", prompt)

	keyArgs := make([]string, 0, len(base)+2)
	keyArgs = append(keyArgs, "send-key")
	keyArgs = append(keyArgs, base...)
	keyArgs = append(keyArgs, "enter")

	return sendArgs, keyArgs, nil
}

// rexSession names the session to look for the pane in. Without it, and while
// agentinkd's own REX_BLOCK is a live pane, rex searches only that pane's session.
// Rex takes a full block id for the session that holds the block now, which
// stays right when the pane has moved.
func rexSession(ref runtime.AgentRef) string {
	if strings.HasPrefix(ref.RexBlock, rexBlockIDPrefix) {
		return ref.RexBlock
	}

	return ref.RexSession
}

func (w *Worker) emit(ctx context.Context, j job, qid, eventType, reason string) {
	if w.bus == nil {
		return
	}

	payload := outcomeData{
		BatchID:      j.batchID,
		Orchestrator: cmp.Or(j.ref.Orchestrator, orchestratorRex),
		QuestionID:   qid,
	}
	if reason != "" {
		payload.Reason = SanitizeReason(reason)
	}

	data, _ := json.Marshal(payload)
	now := w.now().UTC()
	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       j.project,
		Subject:       "question/" + qid,
		Rev:           1,
		CausationID:   j.causationID,
		CorrelationID: qid,
		Data:          data,
	}

	if err := w.bus.Publish(ctx, env); err != nil {
		w.logger.Warn("deliveranswer: failed to publish delivery event", "type", eventType, "question", qid, "err", err)
	}
}

func questionID(subject string) string {
	const prefix = "question/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
}

// record writes the intent of a wake of a Rex agent before it runs, keyed by
// the event that asked for it. It returns false when that event was seen
// already: a second delivery of it must not wake the agent again. Without an
// outbox, for a machine's answers, and when the intent cannot be written, the
// wake goes on as it always did.
func (w *Worker) record(ctx context.Context, j *job, key string) bool {
	if w.outbox == nil || j.ref.Orchestrator == runtime.OrchestratorHost {
		return true
	}

	ids := j.questionIDs
	if len(ids) == 0 {
		ids = []string{j.questionID}
	}

	payload, err := json.Marshal(intentPayload{QuestionIDs: ids, BatchID: j.batchID, RoundID: j.roundID})
	if err != nil {
		return true
	}

	in, fresh, err := w.outbox.Record(ctx, outbox.Request{
		Key: key, Project: j.project, Target: orchestratorRex, Payload: payload, CausationID: j.causationID,
	})
	if err != nil {
		w.logger.Warn("deliveranswer: intent not recorded, waking without it", "key", key, "err", err)

		return true
	}

	if !fresh {
		return false
	}

	j.intentID = in.ID

	return true
}

// complete closes the job's intent with how the wake went.
func (w *Worker) complete(ctx context.Context, j job, out outbox.Outcome, reason string) {
	if j.intentID == "" || w.outbox == nil {
		return
	}

	if err := w.outbox.Complete(ctx, j.intentID, out, reason); err != nil {
		w.logger.Warn("deliveranswer: intent not closed", "intent", j.intentID, "err", err)
	}
}

// Apply is the worker's replay-safe view of the log: which question an
// intent wakes for, and whether the result of that wake is written. Subscribe
// it to outbox.EventIntent, AnswerDelivered and DeliveryFailed before the replay.
func (w *Worker) Apply(e eventlog.Envelope) error {
	switch e.Type {
	case outbox.EventIntent:
		var d struct {
			Kind    string        `json:"kind"`
			Payload intentPayload `json:"payload"`
		}

		if err := json.Unmarshal(e.Data, &d); err != nil || d.Kind != OutboxKind {
			return nil
		}

		w.stateMu.Lock()
		defer w.stateMu.Unlock()

		w.inUse[e.Project] = true

		for _, qid := range d.Payload.QuestionIDs {
			w.latest[qid] = e.ID
			delete(w.lost, qid)
		}
	case runtime.EventConfirmed, mission.EventBatchConfirmed:
		w.noteConfirmed(e)
	case runtime.EventDelivered, runtime.EventDeliveryFailed:
		qid := questionID(e.Subject)

		w.stateMu.Lock()
		defer w.stateMu.Unlock()

		delete(w.lost, qid)

		if id := w.latest[qid]; id != "" {
			if w.settled[id] == nil {
				w.settled[id] = map[string]bool{}
			}

			w.settled[id][qid] = true
		}
	}

	return nil
}

// lostAnswer is a confirmed answer the log shows no intent and no result for.
type lostAnswer struct {
	project string
	batchID string
}

// noteConfirmed remembers an answer that was confirmed after the project began
// using the outbox. An intent or a result for the question forgets it again, so
// what is left after the replay is an answer whose process died between
// AnswerConfirmed and its intent. Earlier answers belong to a log that
// predates the outbox and are never reported.
func (w *Worker) noteConfirmed(e eventlog.Envelope) {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()

	if !w.inUse[e.Project] {
		return
	}

	if e.Type == runtime.EventConfirmed {
		var meta struct {
			DeliveryMode string `json:"delivery_mode"`
		}

		_ = json.Unmarshal(e.Data, &meta)
		if meta.DeliveryMode != "batch" { // a batch answer is woken by its AnswerBatchConfirmed
			w.lost[questionID(e.Subject)] = lostAnswer{project: e.Project}
		}

		return
	}

	var d struct {
		BatchID     string   `json:"batch_id"`
		QuestionIDs []string `json:"question_ids"`
	}

	if json.Unmarshal(e.Data, &d) != nil {
		return
	}

	for _, qid := range d.QuestionIDs {
		w.lost[qid] = lostAnswer{project: e.Project, batchID: d.BatchID}
	}
}

// answered says whether every question of the intent has its result in the log.
func (w *Worker) answered(intentID string, ids []string) bool {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()

	for _, qid := range ids {
		if !w.settled[intentID][qid] {
			return false
		}
	}

	return true
}

// Recover runs after the log was replayed. A wake whose effect never started
// runs once; a wake that was attempted is not repeated (a prompt cannot be
// typed twice safely), and its questions get DeliveryFailed so the owner can
// send them again. It returns how many intents it acted on.
func (w *Worker) Recover(ctx context.Context) (int, error) {
	if w.outbox == nil {
		return 0, nil
	}

	n, err := w.outbox.Recover(ctx, outbox.Handlers{Redo: w.redo, Unknown: w.settleUnknown})

	return n + w.settleLost(ctx), err
}

// settleLost tells the owner about the answers that have no intent: the hub
// stopped after writing the answer and before the wake was decided. The wake is
// not run now: the agent may have been woken by an older binary, and a prompt
// cannot be typed twice safely. A question nobody here wakes for is left alone.
func (w *Worker) settleLost(ctx context.Context) int {
	w.stateMu.Lock()
	lost := w.lost
	w.lost = map[string]lostAnswer{}
	w.stateMu.Unlock()

	n := 0

	for qid, l := range lost {
		if w.refs == nil {
			break
		}

		// Only Rex wakes record outbox intents; host wakes do not use the outbox,
		// so a confirmed host answer with no intent is not a lost Rex wake.
		if ref, ok := w.refs.Get(qid); !ok || ref.Orchestrator != orchestratorRex || !w.takes(ref) {
			continue
		}

		j := job{project: l.project, batchID: l.batchID, ref: runtime.AgentRef{Orchestrator: orchestratorRex}}
		w.emit(ctx, j, qid, runtime.EventDeliveryFailed, lostIntentReason)

		n++
	}

	return n
}

func (w *Worker) payloadOf(in outbox.Intent) (intentPayload, bool) {
	var p intentPayload
	if err := json.Unmarshal(in.Payload, &p); err != nil || len(p.QuestionIDs) == 0 {
		return p, false
	}

	return p, true
}

func (w *Worker) redo(ctx context.Context, in outbox.Intent) {
	p, ok := w.payloadOf(in)
	j := job{project: in.Project, causationID: in.CausationID, intentID: in.ID, batchID: p.BatchID, roundID: p.RoundID}

	if !ok {
		w.complete(ctx, j, outbox.Failed, "the intent has no questions")

		return
	}

	if answerflow.DecideRecovery(answerflow.Requested, w.answered(in.ID, p.QuestionIDs)) == answerflow.CloseAsDone {
		w.complete(ctx, j, outbox.Done, "answered before the restart")

		return
	}

	if len(p.QuestionIDs) == 1 && p.BatchID == "" {
		j.questionID = p.QuestionIDs[0]
	} else {
		j.questionIDs = p.QuestionIDs
	}

	ref, found := runtime.AgentRef{}, false
	if w.refs != nil {
		ref, found = w.refs.Get(p.QuestionIDs[0])
	}

	if !found || !w.takes(ref) {
		w.fail(ctx, j, ErrNoRexTarget.Error())

		return
	}

	j.ref = ref
	w.enqueueJob(ctx, j)
}

func (w *Worker) settleUnknown(ctx context.Context, in outbox.Intent) (outbox.Outcome, string) {
	p, ok := w.payloadOf(in)
	if !ok {
		return outbox.Failed, "the intent has no questions"
	}

	if answerflow.DecideRecovery(answerflow.Attempting, w.answered(in.ID, p.QuestionIDs)) == answerflow.CloseAsDone {
		return outbox.Done, "answered before the restart"
	}

	for _, qid := range p.QuestionIDs {
		if w.answered(in.ID, []string{qid}) {
			continue
		}

		j := job{project: in.Project, causationID: in.CausationID, batchID: p.BatchID, ref: runtime.AgentRef{Orchestrator: orchestratorRex}}
		w.emit(ctx, j, qid, runtime.EventDeliveryFailed, unknownOutcomeReason)
	}

	return outbox.Unknown, unknownOutcomeReason
}
