package improve

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// job is a run that may start: its record, and what the models are given.
type job struct {
	run    api.ImproveRun
	target domain.Target
	cases  []domain.Case
	tests  []domain.GoldenTest
	// judge is the judge's instructions. A run on them has the cases kept from it.
	judge string
	held  []domain.Case
	model domain.Completer
}

// prepare reads all that a run needs and calls no model.
func (h *Handler) prepare(ctx context.Context, req api.StartImproveRequest) (job, error) {
	req, err := named(req)
	if err != nil {
		return job{}, err
	}

	pair, strategy, err := h.pair(req)
	if err != nil {
		return job{}, err
	}

	judge, err := h.judgeInstructions()
	if err != nil {
		return job{}, err
	}

	todo, err := h.material(ctx, req)
	if err != nil {
		return job{}, err
	}

	todo.judge = judge
	todo.run.Strategy, todo.run.Writer, todo.run.Judge = strategy, pair.Writer, pair.Judge

	return todo, nil
}

// judgeInstructions are the prompt of the judge's Order, which the first run makes.
func (h *Handler) judgeInstructions() (string, error) {
	_, there := h.orders.Get(domain.JudgeOrderID)

	judge, err := h.orders.Judge()
	if err == nil && !there && h.onOrderMade != nil {
		h.onOrderMade(domain.JudgeOrderID)
	}

	return judge, err
}

func named(req api.StartImproveRequest) (api.StartImproveRequest, error) {
	req.Project, req.SpecID, req.OrderID = strings.TrimSpace(req.Project), strings.TrimSpace(req.SpecID), strings.TrimSpace(req.OrderID)

	if req.Project == "" {
		return req, fmt.Errorf("%w: a run needs the project whose decisions it is held against", domain.ErrValidation)
	}

	return req, nil
}

// material is the run as far as it does not depend on the models: the text, the
// cases and the golden tests.
func (h *Handler) material(ctx context.Context, req api.StartImproveRequest) (job, error) {
	target, err := h.target(ctx, req)
	if err != nil {
		return job{}, err
	}

	if err := target.Check(req.Kind); err != nil {
		return job{}, err
	}

	book, err := h.sources.Cases(ctx, req.Project)
	if err != nil {
		return job{}, err
	}

	chosen := book.Select(req.SpecID)
	if len(chosen.Cases) == 0 && chosen.HeldBack > 0 {
		return job{}, fmt.Errorf("%w: the decisions of %s so far are kept to check the judge", domain.ErrConflict, req.Project)
	}

	if len(chosen.Cases) == 0 {
		return job{}, fmt.Errorf("%w: %s has no decision of yours to judge by yet", domain.ErrConflict, req.Project)
	}

	run := api.ImproveRun{
		Kind: req.Kind, Project: req.Project, SpecID: req.SpecID, OrderID: req.OrderID,
		Title: target.Title, Folder: target.Folder, File: target.File, ExtraFile: target.ExtraFile, Text: target.Text, Hash: target.Hash,
		LeftOut: chosen.LeftOut, HeldBack: chosen.HeldBack, Rounds: book.Rounds(),
	}

	for _, c := range chosen.Cases {
		run.Cases = append(run.Cases, domain.ShownCase(c))
	}

	todo := job{target: target, cases: chosen.Cases}
	todo.tests, run.Golden = domain.PickTests(target.Tests)

	if req.OrderID == domain.JudgeOrderID {
		held := book.HeldBack()
		todo.held, run.HeldBackCheck = held.Cases, domain.HeldBackCheck(held)
	}

	todo.run = run

	return todo, nil
}

// preview is what a run would work on. What stands in its way is told as a
// problem, beside the folders of which another may do.
func (h *Handler) preview(ctx context.Context, req api.StartImproveRequest) (api.ImprovePreview, error) {
	out := api.ImprovePreview{Folders: []api.ImproveFolder{}}

	req, err := named(req)
	if err != nil {
		return out, err
	}

	if req.Kind == api.ImproveSpec && req.SpecID != "" {
		folders, err := h.sources.Folders(ctx, req.Project, req.SpecID)
		if err != nil {
			return out, err
		}

		if len(folders) > 0 {
			out.Folders, req.Folder = folders, cmp.Or(req.Folder, folders[0].Folder)
		}
	}

	out.Folder = req.Folder

	todo, err := h.material(ctx, req)

	if len(out.Folders) > 0 || errors.Is(err, domain.ErrConflict) {
		for _, kind := range []error{domain.ErrConflict, domain.ErrValidation, domain.ErrNotFound} {
			if errors.Is(err, kind) {
				out.Problem = strings.TrimPrefix(err.Error(), kind.Error()+": ")

				return out, nil
			}
		}
	}

	if err != nil {
		return out, err
	}

	out.Title, out.Folder, out.File, out.ExtraFile = todo.run.Title, todo.run.Folder, todo.run.File, todo.run.ExtraFile
	out.Cases, out.LeftOut, out.HeldBack, out.Rounds = len(todo.cases), todo.run.LeftOut, todo.run.HeldBack, todo.run.Rounds
	out.Golden, out.GoldenOut = len(todo.tests), len(todo.run.Golden)-len(todo.tests)
	out.Calls, out.MaxCalls = todo.calls()

	return out, nil
}

// calls is how often the job asks a model, and how often when every answer that has
// to be read is asked for twice.
func (j job) calls() (usual, most int) {
	read := 3 // the judge, the writer, the judge
	if len(j.held) > 0 {
		read += 2
	}

	tests := 2 * len(j.tests)

	return read + tests, read*attempts + tests
}

// pair is who writes and who judges: the strategy's, or for this run the ones asked
// for. Both have to be there; nobody takes the place of a missing one.
func (h *Handler) pair(req api.StartImproveRequest) (domain.Pair, string, error) {
	strategy := h.runs.Strategy()

	pair, err := domain.StrategyPair(strategy)
	if err != nil {
		return domain.Pair{}, "", err
	}

	usual := pair
	pair.Writer = *cmp.Or(req.Writer, &pair.Writer)
	pair.Judge = *cmp.Or(req.Judge, &pair.Judge)

	if !domain.SameModel(pair.Writer, usual.Writer) || !domain.SameModel(pair.Judge, usual.Judge) {
		strategy = "" // a pair for this run only
	}

	offered, ok := h.offered()
	if !ok {
		return domain.Pair{}, "", domain.ErrNoModel
	}

	if pair.Writer, err = domain.FindModel(offered, pair.Writer); err != nil {
		return domain.Pair{}, "", err
	}

	if pair.Judge, err = domain.FindModel(offered, pair.Judge); err != nil {
		return domain.Pair{}, "", err
	}

	return pair, strategy, nil
}

func (h *Handler) target(ctx context.Context, req api.StartImproveRequest) (domain.Target, error) {
	switch {
	case req.Kind == api.ImproveSpec && req.SpecID != "" && req.OrderID == "":
		return h.sources.Spec(ctx, req.Project, req.SpecID, req.Folder)
	case req.Kind == api.ImprovePrompt && req.OrderID != "" && req.SpecID == "":
		order, ok := h.orders.Get(req.OrderID)
		if !ok {
			return domain.Target{}, fmt.Errorf("%w: %q", domain.ErrNotFound, req.OrderID)
		}

		return domain.PromptTarget(order), nil
	default:
		return domain.Target{}, fmt.Errorf("%w: a run improves a %s with a spec_id, or a %s with an order_id",
			domain.ErrValidation, api.ImproveSpec, api.ImprovePrompt)
	}
}

var errOver = errors.New("orders: the improvement run is over")
