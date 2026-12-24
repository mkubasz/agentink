package recordcheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

var (
	errBadReason = errors.New("recordcheck: say why")
	errClosed    = errors.New("recordcheck: the spec is closed: its rows stay as they stood then")
)

// Pass records the owner's own result for a row, on the row and the code that
// the panel showed.
func (h *Handler) Pass(ctx context.Context, project, specID, row string, cmd PassCommand) (api.CheckRow, error) {
	if !isOutcome(cmd.Outcome) {
		return api.CheckRow{}, errBadResult
	}

	reason, err := words(cmd.Reason)
	if err != nil {
		return api.CheckRow{}, fmt.Errorf("%w: %w", errBadReason, err)
	}

	at, err := h.openForPass(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.CheckRow{}, err
	}

	i, err := rowOf(at, row, cmd.Identity)
	if err != nil {
		return api.CheckRow{}, err
	}

	if cmd.Fingerprint != at.Tree.ID {
		return api.CheckRow{}, errCodeChanged
	}

	if err := h.record(ctx, project, domain.CheckRecordedData{
		SpecID: specID, Row: row, Identity: cmd.Identity, Command: at.Rows[i].Run, ResultID: eventlog.NewID(h.now()),
		Basis: api.BasisOwner, Outcome: cmd.Outcome, Folder: at.Root, Fingerprint: at.Tree.ID, Tail: reason,
	}); err != nil {
		return api.CheckRow{}, err
	}

	return h.checks.States(ctx, at)[i], nil
}

// openForPass is open for a spec that is not closed.
func (h *Handler) openForPass(ctx context.Context, project, specID, folder string) (domain.SpecCheckout, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return domain.SpecCheckout{}, domain.ErrNotFound
	}

	at, err := h.checks.Open(ctx, proj, folder, specID)
	if err != nil {
		return domain.SpecCheckout{}, err //nolint:wrapcheck // the domain's own errors
	}

	closed, err := h.checks.Closed(ctx, proj, at)
	if err != nil {
		return domain.SpecCheckout{}, err //nolint:wrapcheck // the domain's own errors
	}

	if closed {
		return domain.SpecCheckout{}, errClosed
	}

	return at, nil
}

// HandlePass handles POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass. Only
// the panel's listener has it.
func (h *Handler) HandlePass(w http.ResponseWriter, r *http.Request) {
	var cmd PassCommand
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	out, err := h.Pass(r.Context(), r.PathValue("slug"), r.PathValue("id"), r.PathValue("row"), cmd)
	answer(w, out, err)
}
