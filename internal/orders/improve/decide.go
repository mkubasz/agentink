package improve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const maxReasonRunes = 2000

// HandleAccept writes one proposed change at once.
func (h *Handler) HandleAccept(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, h.accept)
}

// HandleReject keeps the text as it is, with the owner's reason if there is one.
func (h *Handler) HandleReject(w http.ResponseWriter, r *http.Request) {
	var req api.RejectProposalRequest

	if r.ContentLength != 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	}

	reason := strings.TrimSpace(req.Reason)
	if utf8.RuneCountInString(reason) > maxReasonRunes {
		writeError(w, fmt.Errorf("%w: a reason is at most %d characters", domain.ErrValidation, maxReasonRunes))

		return
	}

	h.decide(w, r, func(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (api.ImproveRun, error) {
		return h.reject(ctx, run, p, reason)
	})
}

// decide settles one open change. A decision that has begun is finished also when
// the panel goes away.
func (h *Handler) decide(
	w http.ResponseWriter, r *http.Request,
	do func(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (api.ImproveRun, error),
) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: a change has a number", domain.ErrValidation))

		return
	}

	h.deciding.Lock()
	defer h.deciding.Unlock()

	run, err := h.runs.Run(r.PathValue("id"))
	if err != nil {
		writeError(w, err)

		return
	}

	p, err := domain.OpenProposal(run, n)
	if err != nil {
		writeError(w, err)

		return
	}

	run, err = do(context.WithoutCancel(r.Context()), run, p)
	if run.ID != "" {
		h.changed(run)
	}

	if err != nil {
		writeError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, api.ImproveRunResponse{Run: run})
}

// accept writes the change first: what is written has to be in the run, also when
// the log or the runs' file could not be.
func (h *Handler) accept(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (api.ImproveRun, error) {
	now, version, err := h.write(ctx, run, p)
	if err != nil {
		return api.ImproveRun{}, err
	}

	logErr := h.log(ctx, run, p, domain.DecisionAccepted, "")

	run, err = h.runs.Update(run.ID, func(run *api.ImproveRun) error {
		run.Version = version
		domain.Accept(run, p.N, now)

		return nil
	})
	if err = errors.Join(logErr, err); err != nil {
		return run, fmt.Errorf("the change is written, but not all of it is recorded: %w", err)
	}

	return run, nil
}

// write puts the change into the spec or the prompt and reads the text it has now.
func (h *Handler) write(ctx context.Context, run api.ImproveRun, p api.ImproveProposal) (now domain.Target, version string, err error) {
	if run.Kind == api.ImproveSpec {
		now, err = h.sources.ChangeSpec(ctx, run, p)

		return now, "", err
	}

	order, err := h.orders.ChangePrompt(run.OrderID, run.Hash, run.Version, p)
	if err != nil {
		return domain.Target{}, "", err
	}

	return domain.PromptTarget(order), order.Version, nil
}

func (h *Handler) reject(ctx context.Context, run api.ImproveRun, p api.ImproveProposal, reason string) (api.ImproveRun, error) {
	if err := h.log(ctx, run, p, domain.DecisionRejected, reason); err != nil {
		return api.ImproveRun{}, err
	}

	return h.runs.Update(run.ID, func(run *api.ImproveRun) error {
		domain.Reject(run, p.N, reason)

		return nil
	})
}

func (h *Handler) log(ctx context.Context, run api.ImproveRun, p api.ImproveProposal, decision, reason string) error {
	e, err := decided(run, p, decision, reason, time.Now())
	if err != nil {
		return err
	}

	return h.bus.Publish(ctx, e)
}
