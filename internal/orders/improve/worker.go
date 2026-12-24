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
	model := h.completer

	h.wg.Go(func() {
		defer h.stopWork(run.ID, errOver)

		h.finish(ctx, run.ID, h.work(ctx, model, todo))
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

// work is one run: the judge, the writer, the judge.
func (h *Handler) work(ctx context.Context, model domain.Completer, todo job) error {
	id := todo.run.ID

	var before domain.Judged

	err := h.ask(ctx, model, id, todo.run.Judge, domain.JudgePrompt(), domain.AskBefore(todo.target, todo.cases), func(raw string) (err error) {
		before, err = domain.ReadJudged(raw, todo.cases)

		return err
	})
	if err != nil {
		return fmt.Errorf("the judge, before: %w", err)
	}

	err = h.advance(id, func(run *api.ImproveRun) {
		run.Step, run.Before = api.ImproveStepWriting, scored(todo.cases, before)

		for i, a := range domain.AnswerAll(todo.cases, before.All) {
			run.Cases[i].Before = &a
		}
	})
	if err != nil {
		return err
	}

	var proposals []api.ImproveProposal

	prompt := domain.AskProposals(todo.run.Kind, todo.target, todo.cases, before.All, todo.run.Rounds)

	err = h.ask(ctx, model, id, todo.run.Writer, domain.WriterPrompt(), prompt, func(raw string) (err error) {
		proposals, err = domain.ReadProposals(raw)

		return err
	})
	if err != nil {
		return fmt.Errorf("the writer: %w", err)
	}

	kept, dropped, after := domain.Sift(todo.run.Kind, todo.target, todo.cases, proposals)

	err = h.advance(id, func(run *api.ImproveRun) {
		run.Step, run.Proposals, run.Dropped = api.ImproveStepAfter, kept, dropped

		if len(kept) == 0 {
			run.State, run.Step = api.ImproveClosed, ""
		}
	})
	if err != nil || len(kept) == 0 {
		return err
	}

	return h.test(ctx, model, todo, before, kept, after)
}

// test has the judge read the text with the kept changes, together and one by one.
func (h *Handler) test(ctx context.Context, model domain.Completer, todo job, before domain.Judged, kept []api.ImproveProposal, after string) error {
	var judged domain.Judged

	prompt := domain.AskAfter(todo.target, todo.cases, kept, after)

	err := h.ask(ctx, model, todo.run.ID, todo.run.Judge, domain.JudgePrompt(), prompt, func(raw string) (err error) {
		judged, err = domain.ReadJudged(raw, todo.cases)

		return err
	})
	if err != nil {
		return fmt.Errorf("the judge, after: %w", err)
	}

	return h.advance(todo.run.ID, func(run *api.ImproveRun) {
		run.State, run.Step, run.After = api.ImproveWaiting, "", scored(todo.cases, judged)

		for i, a := range domain.AnswerAll(todo.cases, judged.All) {
			run.Cases[i].After = &a
		}

		for i, p := range run.Proposals {
			run.Proposals[i].Checks = domain.SmallTest(p, before.All, judged.Alone[p.N])
		}
	})
}

func scored(cases []domain.Case, j domain.Judged) *api.ImproveScore {
	s := domain.Score(cases, j.All)

	return &s
}

// ask calls a model until read takes its answer, twice at most.
func (h *Handler) ask(
	ctx context.Context, model domain.Completer, id string, who api.ImproveModel, system, prompt string, read func(raw string) error,
) error {
	var unread error

	for range attempts {
		if err := h.advance(id, func(run *api.ImproveRun) { run.Calls++ }); err != nil {
			return err
		}

		again := ""
		if unread != nil {
			again = fmt.Sprintf(askAgain, unread)
		}

		raw, err := h.call(ctx, model, who, system, prompt+again)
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
