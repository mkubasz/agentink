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
	req.Project, req.SpecID, req.OrderID = strings.TrimSpace(req.Project), strings.TrimSpace(req.SpecID), strings.TrimSpace(req.OrderID)

	if req.Project == "" {
		return job{}, fmt.Errorf("%w: a run needs the project whose decisions it is held against", domain.ErrValidation)
	}

	pair, strategy, err := h.pair(req)
	if err != nil {
		return job{}, err
	}

	judge, err := h.orders.Judge()
	if err != nil {
		return job{}, err
	}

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
		Title: target.Title, Folder: target.Folder, File: target.File, Text: target.Text, Hash: target.Hash,
		Strategy: strategy, Writer: pair.Writer, Judge: pair.Judge,
		LeftOut: chosen.LeftOut, HeldBack: chosen.HeldBack, Rounds: book.Rounds(),
	}

	for _, c := range chosen.Cases {
		run.Cases = append(run.Cases, domain.ShownCase(c))
	}

	todo := job{target: target, cases: chosen.Cases, judge: judge}
	todo.tests, run.Golden = domain.PickTests(target.Tests)

	if req.OrderID == domain.JudgeOrderID {
		held := book.HeldBack()
		todo.held, run.HeldBackCheck = held.Cases, domain.HeldBackCheck(held)
	}

	todo.run = run

	return todo, nil
}

// pair is who writes and who judges: the strategy's, or for this run the ones asked
// for. Both have to be there; nobody takes the place of a missing one.
func (h *Handler) pair(req api.StartImproveRequest) (domain.Pair, string, error) {
	strategy := domain.StrategyClaudePair

	pair, err := domain.StrategyPair(strategy)
	if err != nil {
		return domain.Pair{}, "", err
	}

	usual := pair
	pair.Writer = *cmp.Or(req.Writer, &pair.Writer)
	pair.Judge = *cmp.Or(req.Judge, &pair.Judge)

	if !sameModel(pair.Writer, usual.Writer) || !sameModel(pair.Judge, usual.Judge) {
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

func sameModel(a, b api.ImproveModel) bool { return a.Provider == b.Provider && a.Model == b.Model }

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
