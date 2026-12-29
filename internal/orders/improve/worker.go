package improve

import (
	"context"
	"errors"
	"fmt"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// attempts is how often a model is asked until its answer can be read.
const attempts = 2

const askAgain = "\n\nYour last answer could not be read: %s. Answer again, with the JSON alone."

var errClosing = errors.New("orders: the hub is closing")

// start stores the run and works on it after the request is answered.
func (h *Handler) start(reqCtx context.Context, todo job) (api.ImproveRun, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return api.ImproveRun{}, errClosing
	}

	run, err := h.runs.Begin(todo.run)
	if err != nil {
		return api.ImproveRun{}, err
	}

	ctx, cancel := context.WithCancelCause(context.WithoutCancel(reqCtx))
	h.cancel[run.ID] = cancel
	todo.run = run
	todo.model = h.completer

	h.wg.Go(func() {
		defer h.stopWork(run.ID, errOver)

		h.finish(ctx, run.ID, h.work(ctx, todo))
	})

	h.changed(run)

	return run, nil
}

func (h *Handler) stopWork(id string, why error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cancel := h.cancel[id]; cancel != nil {
		cancel(why)
		delete(h.cancel, id)
	}
}

// ActiveCount reports how many improvement runs are currently executing.
func (h *Handler) ActiveCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	return len(h.cancel)
}

// Close ends the run that is going, marks it interrupted and waits for it.
func (h *Handler) Close() {
	h.mu.Lock()
	h.closed = true

	for _, cancel := range h.cancel {
		cancel(errClosing)
	}
	h.mu.Unlock()

	h.wg.Wait()
}

// finish records how the work ended, when it did not end by itself.
func (h *Handler) finish(ctx context.Context, id string, err error) {
	if err == nil || errors.Is(err, errOver) {
		return
	}

	saveErr := h.advance(id, func(run *api.ImproveRun) {
		if errors.Is(context.Cause(ctx), errClosing) {
			run.State = api.ImproveInterrupted
		} else {
			run.State, run.Error = api.ImproveFailed, err.Error()
		}
	})
	if saveErr != nil && !errors.Is(saveErr, errOver) {
		h.logger.Error("improvement run not saved", "run", id, "err", saveErr)
	}
}

// advance changes a run that is still going. One the owner stopped stays as it is.
func (h *Handler) advance(id string, fn func(*api.ImproveRun)) error {
	run, err := h.runs.Update(id, func(run *api.ImproveRun) error {
		if run.State != api.ImproveRunning {
			return errOver
		}

		fn(run)

		return nil
	})
	if run.ID != "" {
		h.changed(run)
	}

	return err
}

// work is one run: the judge, the writer, the judge. A prompt's golden tests are
// run before each judgement.
func (h *Handler) work(ctx context.Context, todo job) error {
	before, err := h.judgeBefore(ctx, todo)
	if err != nil {
		return err
	}

	var proposals []api.ImproveProposal

	prompt := domain.AskProposals(todo.run.Kind, todo.target, todo.cases, todo.tests, before, todo.run.Rounds)

	err = h.ask(ctx, todo, todo.run.Writer, domain.WriterPrompt(), prompt, func(raw string) (err error) {
		proposals, err = domain.ReadProposals(raw)

		return err
	})
	if err != nil {
		return fmt.Errorf("the writer: %w", err)
	}

	kept, dropped, after := domain.Sift(todo.run.Kind, todo.target, todo.cases, proposals)

	err = h.advance(todo.run.ID, func(run *api.ImproveRun) {
		run.Step, run.Proposals, run.Dropped = api.ImproveStepAfter, kept, dropped

		if len(kept) == 0 {
			run.State, run.Step = api.ImproveClosed, ""
		}
	})
	if err != nil || len(kept) == 0 {
		return err
	}

	return h.judgeAfter(ctx, todo, before, kept, after)
}

// judgeBefore has the judge read the text as it is.
func (h *Handler) judgeBefore(ctx context.Context, todo job) (domain.Judged, error) {
	if err := h.runTests(ctx, todo, todo.target.Text, "before"); err != nil {
		return domain.Judged{}, err
	}

	before, hits, err := h.judged(ctx, todo, domain.AskBefore(todo.target, todo.cases, todo.tests), todo.target.Text)
	if err != nil {
		return domain.Judged{}, fmt.Errorf("the judge, before: %w", err)
	}

	outputs := domain.Outputs(todo.tests, before.Golden)

	return before, h.advance(todo.run.ID, func(run *api.ImproveRun) {
		run.Step, run.Before = api.ImproveStepWriting, scored(todo.cases, before)

		for i, a := range domain.AnswerAll(todo.cases, before.All) {
			run.Cases[i].Before = &a
		}

		for i, g := range ranTests(run) {
			g.Before = outputs[i]
		}

		if run.HeldBackCheck != nil {
			run.HeldBackCheck.Before = &hits
		}
	})
}

// judgeAfter has the judge read the text with the kept changes, together and one by one.
func (h *Handler) judgeAfter(ctx context.Context, todo job, before domain.Judged, kept []api.ImproveProposal, after string) error {
	if err := h.runTests(ctx, todo, after, "after"); err != nil {
		return err
	}

	judged, hits, err := h.judged(ctx, todo, domain.AskAfter(todo.target, todo.cases, kept, after, todo.tests), after)
	if err != nil {
		return fmt.Errorf("the judge, after: %w", err)
	}

	outputs := domain.Outputs(todo.tests, judged.Golden)

	return h.advance(todo.run.ID, func(run *api.ImproveRun) {
		run.State, run.Step, run.After = api.ImproveWaiting, "", scored(todo.cases, judged)

		for i, a := range domain.AnswerAll(todo.cases, judged.All) {
			run.Cases[i].After = &a
		}

		for i, p := range run.Proposals {
			run.Proposals[i].Checks = domain.SmallTest(p, before.All, judged.Alone[p.N])
		}

		for i, g := range ranTests(run) {
			g.After = outputs[i]
		}

		if run.HeldBackCheck != nil {
			run.HeldBackCheck.After = &hits
		}
	})
}

// judged asks the judge. In a run on the judge's own prompt it is then given text,
// that prompt, and has to name what the owner chose in the cases kept from it.
func (h *Handler) judged(ctx context.Context, todo job, prompt, text string) (said domain.Judged, hits int, err error) {
	err = h.ask(ctx, todo, todo.run.Judge, todo.judge, prompt, func(raw string) (err error) {
		said, err = domain.ReadJudged(raw, todo.cases, todo.tests)

		return err
	})
	if err != nil || len(todo.held) == 0 {
		return said, 0, err
	}

	err = h.ask(ctx, todo, todo.run.Judge, text, domain.AskPrediction(todo.cases, todo.held), func(raw string) (err error) {
		hits, err = domain.ReadPrediction(raw, todo.held)

		return err
	})
	if err != nil {
		return said, 0, fmt.Errorf("on the decisions kept from it: %w", err)
	}

	return said, hits, nil
}

// runTests gives the golden tests to the writer's model with this prompt.
func (h *Handler) runTests(ctx context.Context, todo job, prompt, when string) error {
	for i, g := range todo.tests {
		err := h.ask(ctx, todo, todo.run.Writer, prompt, g.Input, func(raw string) error {
			todo.tests[i].Output = domain.CutOutput(raw)

			return nil
		})
		if err != nil {
			return fmt.Errorf("the golden test %q, %s: %w", g.ID, when, err)
		}
	}

	return nil
}

// ranTests are the golden tests of a run that are run, in their order.
func ranTests(run *api.ImproveRun) []*api.ImproveGolden {
	var out []*api.ImproveGolden

	for i := range run.Golden {
		if !run.Golden[i].NotRun {
			out = append(out, &run.Golden[i])
		}
	}

	return out
}

func scored(cases []domain.Case, j domain.Judged) *api.ImproveScore {
	s := domain.Score(cases, j.All)

	return &s
}

// ask calls a model until read takes its answer, twice at most.
func (h *Handler) ask(
	ctx context.Context, todo job, who api.ImproveModel, system, prompt string, read func(raw string) error,
) error {
	var unread error

	for range attempts {
		if err := h.advance(todo.run.ID, func(run *api.ImproveRun) { run.Calls++ }); err != nil {
			return err
		}

		again := ""
		if unread != nil {
			again = fmt.Sprintf(askAgain, unread)
		}

		raw, err := h.call(ctx, todo.model, who, system, prompt+again)
		if err != nil {
			return err
		}

		if unread = read(raw); unread == nil {
			return nil
		}
	}

	return fmt.Errorf("%s gave no answer that can be read, twice: %w", who.Model, unread)
}

func (h *Handler) call(ctx context.Context, model domain.Completer, who api.ImproveModel, system, prompt string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, h.callTimeout)
	defer cancel()

	raw, _, _, err := model.Complete(callCtx, who.Provider, who.Model, system, prompt)

	switch {
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case errors.Is(callCtx.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("%s did not answer in %s", who.Model, h.callTimeout)
	case err != nil:
		return "", fmt.Errorf("%s: %w", who.Model, err)
	case len(raw) > domain.MaxAnswerBytes:
		return "", fmt.Errorf("%s answered with more than %d KB", who.Model, domain.MaxAnswerBytes>>10)
	default:
		return raw, nil
	}
}
