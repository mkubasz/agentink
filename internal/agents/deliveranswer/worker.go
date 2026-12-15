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
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	defaultQueueSize  = 32
	defaultCmdTimeout = 10 * time.Second
	macRexRelPath     = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
)

// ErrRexMissing is emitted in DeliveryFailed when rex cannot be found on disk.
var ErrRexMissing = errors.New("deliveranswer: rex binary not found")

// Publisher appends delivery events to the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Runner executes one rex CLI invocation.
type Runner func(ctx context.Context, args ...string) error

// Options configures the delivery worker.
type Options struct {
	Bus        Publisher
	Refs       *domain.Refs
	RexBin     string
	CmdTimeout time.Duration
	QueueSize  int
	Runner     Runner
	Logger     *slog.Logger
	Now        func() time.Time
}

type job struct {
	questionID  string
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

	mu     sync.Mutex
	closed bool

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
		jobs:       make(chan job, qsize),
		cancel:     cancel,
	}

	w.wg.Add(1)

	go w.loop(ctx)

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

// Handle enqueues a live AnswerConfirmed event for async rex delivery without
// blocking the HTTP confirmation handler.
func (w *Worker) Handle(ctx context.Context, e eventlog.Envelope) error {
	if e.Type != domain.EventConfirmed || w.refs == nil {
		return nil
	}

	qid := questionID(e.Subject)

	ref, ok := w.refs.Get(qid)
	if !ok || ref.Orchestrator != "rex" {
		return nil
	}

	j := job{
		questionID:  qid,
		project:     e.Project,
		causationID: e.ID,
		ref:         ref,
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return nil
	}

	select {
	case w.jobs <- j:
		w.mu.Unlock()
	default:
		w.mu.Unlock()
		w.emit(ctx, j, domain.EventDeliveryFailed, "delivery queue full")
	}

	return nil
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
		w.deliver(ctx, j)
	}
}

func (w *Worker) deliver(ctx context.Context, j job) {
	sendArgs, keyArgs, err := buildRexArgs(j.ref, j.questionID)
	if err != nil {
		w.emit(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
	defer cancel()

	if err := w.runner(cmdCtx, sendArgs...); err != nil {
		w.emit(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	if err := w.runner(cmdCtx, keyArgs...); err != nil {
		w.emit(ctx, j, domain.EventDeliveryFailed, err.Error())

		return
	}

	w.emit(ctx, j, domain.EventDelivered, "")
}

func buildRexArgs(ref domain.AgentRef, qid string) ([]string, []string, error) {
	for _, v := range []string{ref.RexBlock, ref.RexSession, ref.RexServer} {
		if err := domain.ValidateTarget(v); err != nil {
			return nil, nil, err
		}
	}

	if ref.RexBlock == "" && ref.RexSession == "" {
		return nil, nil, domain.ErrNoTarget
	}

	// Answer-as-data guardrail (security.md §3 #13): never include owner answer words.
	prompt := fmt.Sprintf("AgentInk answer confirmed for question %s. Retrieve it with: ink answer %s --json", qid, qid)

	base := []string{"--autostart=false"}
	if ref.RexServer != "" {
		base = append(base, "--server", ref.RexServer)
	}

	if ref.RexBlock != "" {
		base = append(base, "--block", ref.RexBlock)
	} else {
		base = append(base, "--session", ref.RexSession)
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

func (w *Worker) emit(ctx context.Context, j job, eventType, reason string) {
	if w.bus == nil {
		return
	}

	payload := map[string]string{
		"orchestrator": "rex",
		"question_id":  j.questionID,
	}
	if reason != "" {
		payload["reason"] = reason
	}

	data, _ := json.Marshal(payload)
	now := w.now().UTC()
	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       j.project,
		Subject:       "question/" + j.questionID,
		Rev:           1,
		CausationID:   j.causationID,
		CorrelationID: j.questionID,
		Data:          data,
	}

	if err := w.bus.Publish(ctx, env); err != nil {
		w.logger.Warn("deliveranswer: failed to publish delivery event", "type", eventType, "question", j.questionID, "err", err)
	}
}

func questionID(subject string) string {
	const prefix = "question/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
}
