// Package deliveranswer reacts asynchronously to live AnswerConfirmed events
// and wakes active Rex agent sessions carrying ONLY question_id and
// `ink answer <id> --json` (never owner answer words; security.md §3 #13).
package deliveranswer

import (
	"bytes"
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
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	defaultQueueSize       = 256
	defaultConcurrency     = 8
	targetLockStripes      = 64
	defaultCmdTimeout      = 10 * time.Second
	maxDeliveryReasonBytes = 512
	orchestratorRex        = "rex"
	rexBlockIDPrefix       = "block:"
	macRexRelPath          = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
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

// SanitizeReason masks known secret patterns and caps DeliveryFailed reasons to
// 512 UTF-8 bytes before writing to events.jsonl or SSE (ADR 0023).
func SanitizeReason(raw string) string {
	s := strings.TrimSpace(redact.Patterns(raw))
	if len(s) <= maxDeliveryReasonBytes {
		return s
	}

	cut := maxDeliveryReasonBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return strings.TrimSpace(s[:cut])
}

// Publisher appends delivery events to the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Runner executes one rex CLI invocation.
type Runner func(ctx context.Context, args ...string) error

// Options configures the delivery worker.
type Options struct {
	Bus         Publisher
	Refs        *domain.Refs
	RexBin      string
	CmdTimeout  time.Duration
	QueueSize   int
	Concurrency int
	Runner      Runner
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
	ref         domain.AgentRef
}

// Worker delivers wake-up notifications asynchronously.
type Worker struct {
	bus        Publisher
	refs       *domain.Refs
	cmdTimeout time.Duration
	runner     Runner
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
	case domain.EventConfirmed:
		return w.handleSingleConfirmed(ctx, e)
	case domain.EventBatchConfirmed:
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
	if !ok || ref.Orchestrator != orchestratorRex {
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
		ref domain.AgentRef
		ids []string
	}

	groups := make([]*refGroup, 0)
	byRef := map[domain.AgentRef]*refGroup{}

	for _, qid := range d.QuestionIDs {
		ref, ok := w.refs.Get(qid)
		if !ok || ref.Orchestrator != orchestratorRex {
			// Skip non-rex questions unchanged.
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
		w.emitJobOutcome(ctx, j, domain.EventDeliveryFailed, "delivery queue full")
	}
}

// RetryQuestion enqueues a manual wake-up retry for one confirmed question onto
// the existing bounded async delivery queue without blocking HTTP callers (ADR 0023).
func (w *Worker) RetryQuestion(_ context.Context, project, qid string) error {
	if w.refs == nil {
		return ErrNoRexTarget
	}

	ref, ok := w.refs.Get(qid)
	if !ok || ref.Orchestrator != orchestratorRex {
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

func (w *Worker) targetLock(ref domain.AgentRef) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(ref.RexServer))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.RexSession))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(ref.RexBlock))

	return &w.targetLocks[h.Sum32()%targetLockStripes]
}

func (w *Worker) deliver(ctx context.Context, j job) {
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
		w.emitJobOutcome(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
	defer cancel()

	if err := w.runner(cmdCtx, sendArgs...); err != nil {
		w.emitJobOutcome(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	if err := w.runner(cmdCtx, keyArgs...); err != nil {
		w.emitJobOutcome(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	w.emitJobOutcome(ctx, j, domain.EventDelivered, "")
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

func buildRexBatchArgs(ref domain.AgentRef, batchID, roundID string, qids []string) ([]string, []string, error) {
	// Answer-as-data guardrail (security.md §3 #13): never include owner answer words or notes.
	cmds := make([]string, 0, len(qids))
	for _, id := range qids {
		cmds = append(cmds, fmt.Sprintf("ink answer %s --json", id))
	}

	header := "batch " + batchID
	if roundID != "" {
		header = fmt.Sprintf("round %s (batch %s)", roundID, batchID)
	}

	prompt := fmt.Sprintf(
		"AgentInk %s confirmed %d answer(s) [%s]. Retrieve with: %s",
		header, len(qids), strings.Join(qids, ", "), strings.Join(cmds, " && "),
	)

	return buildRexPromptArgs(ref, prompt)
}

func buildRexArgs(ref domain.AgentRef, qid string) ([]string, []string, error) {
	// Answer-as-data guardrail (security.md §3 #13): never include owner answer words.
	prompt := fmt.Sprintf("AgentInk answer confirmed for question %s. Retrieve it with: ink answer %s --json", qid, qid)

	return buildRexPromptArgs(ref, prompt)
}

func buildRexPromptArgs(ref domain.AgentRef, prompt string) ([]string, []string, error) {
	for _, v := range []string{ref.RexBlock, ref.RexSession, ref.RexServer} {
		if err := domain.ValidateTarget(v); err != nil {
			return nil, nil, err
		}
	}

	if ref.RexBlock == "" && ref.RexSession == "" {
		return nil, nil, domain.ErrNoTarget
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
// inkd's own REX_BLOCK is a live pane, rex searches only that pane's session.
// Rex takes a full block id for the session that holds the block now, which
// stays right when the pane has moved.
func rexSession(ref domain.AgentRef) string {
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
		"orchestrator": orchestratorRex,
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
