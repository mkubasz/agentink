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
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	defaultQueueSize   = 256
	defaultConcurrency = 8
	targetLockStripes  = 64
	defaultCmdTimeout  = 10 * time.Second
	orchestratorRex    = "rex"
	rexBlockIDPrefix   = "block:"
	macRexRelPath      = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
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
	Logger      *slog.Logger
	Now         func() time.Time
}

type job struct {
	questionID  string
	questionIDs []string
	batchID     string
	roundID     string
	project     string
	causationID string
	ref         runtime.AgentRef
}

// Worker delivers wake-up notifications asynchronously.
type Worker struct {
	bus        Publisher
	refs       *runtime.Refs
	cmdTimeout time.Duration
	runner     Runner
	rex        bool // a Rex here is to be woken: a binary or a runner was given
	hosts      Hosts
	logger     *slog.Logger
	now        func() time.Time

	mu          sync.Mutex
	closed      bool
	inFlight    map[string]struct{}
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
		logger:     logger,
		now:        now,
		inFlight:   map[string]struct{}{},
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

	w.enqueueJob(ctx, job{
		questionID:  qid,
		project:     e.Project,
		causationID: e.ID,
		ref:         ref,
	})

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

	type refGroup struct {
		ref runtime.AgentRef
		ids []string
	}

	groups := make([]*refGroup, 0)
	byRef := map[runtime.AgentRef]*refGroup{}

	for _, qid := range d.QuestionIDs {
		ref, ok := w.refs.Get(qid)
		if !ok || !w.takes(ref) {
			// Skip questions nobody here wakes for, unchanged.
			continue
		}

		g, exists := byRef[ref]
		if !exists {
			g = &refGroup{ref: ref}
			byRef[ref] = g
			groups = append(groups, g)
		}

		g.ids = append(g.ids, qid)
	}

	for _, g := range groups {
		w.enqueueJob(ctx, job{
			questionIDs: g.ids,
			batchID:     d.BatchID,
			roundID:     d.RoundID,
			project:     e.Project,
			causationID: e.ID,
			ref:         g.ref,
		})
	}

	return nil
}

func (w *Worker) enqueueJob(ctx context.Context, j job) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}

	select {
	case w.jobs <- j:
		w.markInFlightLocked(j)
		w.mu.Unlock()
	default:
		w.mu.Unlock()
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, "delivery queue full")
	}
}

// RetryQuestion enqueues a manual wake-up retry for one confirmed question onto
// the existing bounded async delivery queue without blocking HTTP callers (ADR 0023).
func (w *Worker) RetryQuestion(_ context.Context, project, qid string) error {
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
	defer w.mu.Unlock()

	if w.closed {
		return ErrWorkerClosed
	}

	if _, busy := w.inFlight[qid]; busy {
		return ErrRetryAlreadyInFlight
	}

	select {
	case w.jobs <- j:
		w.inFlight[qid] = struct{}{}

		return nil
	default:
		return ErrQueueFull
	}
}

func (w *Worker) markInFlightLocked(j job) {
	if len(j.questionIDs) > 0 {
		for _, id := range j.questionIDs {
			w.inFlight[id] = struct{}{}
		}

		return
	}

	if j.questionID != "" {
		w.inFlight[j.questionID] = struct{}{}
	}
}

func (w *Worker) clearInFlight(j job) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(j.questionIDs) > 0 {
		for _, id := range j.questionIDs {
			delete(w.inFlight, id)
		}

		return
	}

	delete(w.inFlight, j.questionID)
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
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, err.Error())

		return
	}

	cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
	defer cancel()

	if err := w.runner(cmdCtx, sendArgs...); err != nil {
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, err.Error())

		return
	}

	if err := w.runner(cmdCtx, keyArgs...); err != nil {
		w.emitJobOutcome(ctx, j, runtime.EventDeliveryFailed, err.Error())

		return
	}

	w.emitJobOutcome(ctx, j, runtime.EventDelivered, "")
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

	payload := map[string]string{
		"orchestrator": cmp.Or(j.ref.Orchestrator, orchestratorRex),
		"question_id":  qid,
	}
	if j.batchID != "" {
		payload["batch_id"] = j.batchID
	}

	if reason != "" {
		payload["reason"] = SanitizeReason(reason)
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
