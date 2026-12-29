// Package recordcheck is the slice behind /v1/projects/{slug}/specs/{id}/checks
// (ADR 0074): it keeps what `agentink-cli check` found about a spec's gate rows and says
// which results still hold for the code in a checkout. It asks the owner when a
// row is to be let go without one. It never runs a command.
package recordcheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/platform/textclip"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

var (
	errBadResult   = errors.New("recordcheck: a result needs an id, a fingerprint, the basis ran or seen and the outcome confirmed or failed")
	errRowEdited   = errors.New("recordcheck: the row was edited in the meantime: read it again")
	errCodeChanged = errors.New("recordcheck: the code changed since it was looked at: look again")
	errNotRun      = errors.New("recordcheck: only a local row with a command is run by ink")

	resultID    = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	fingerprint = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Questions puts a question into the owner's inbox.
type Questions interface {
	Handle(ctx context.Context, req api.AskRequest) (api.AskResponse, error)
}

// Handler records results and answers with the rows' states.
type Handler struct {
	bus      Publisher
	projects Projects
	checks   *domain.Checks
	inbox    Questions
	now      func() time.Time

	recording sync.Mutex // a result sent twice at once is stored once
	asking    sync.Mutex // two agents that ask about one row get one question
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, checks *domain.Checks, inbox Questions, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, checks: checks, inbox: inbox, now: now}
}

// Read is the spec's rows with their states in the checkout in folder.
func (h *Handler) Read(ctx context.Context, project, specID, folder string) (api.SpecChecks, error) {
	at, err := h.open(ctx, project, specID, folder)
	if err != nil {
		return api.SpecChecks{}, err
	}

	return h.checks.View(ctx, at), nil
}

// Handle records one result and returns the row as it stands now.
func (h *Handler) Handle(ctx context.Context, project, specID, row string, cmd Command) (api.CheckRow, error) {
	if !resultID.MatchString(cmd.ResultID) || !fingerprint.MatchString(cmd.Fingerprint) || !isOutcome(cmd.Outcome) ||
		len(cmd.Tail) > specguard.MaxTail {
		return api.CheckRow{}, errBadResult
	}

	at, err := h.open(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.CheckRow{}, err
	}

	i, err := rowOf(at, row, cmd.Identity)
	if err != nil {
		return api.CheckRow{}, err
	}

	data := domain.CheckRecordedData{
		SpecID: specID, Row: row, Identity: cmd.Identity, Command: at.Rows[i].Run, ResultID: cmd.ResultID,
		Basis: cmd.Basis, Outcome: cmd.Outcome, ExitCode: cmd.ExitCode, Folder: at.Root,
		Fingerprint: cmd.Fingerprint,
		Tail:        textclip.Tail(redact.Patterns(cmd.Tail), specguard.MaxTail),
	}

	switch {
	case cmd.Basis == api.BasisSeen:
		if err := seen(ctx, at, at.Rows[i], cmd, &data); err != nil {
			return api.CheckRow{}, err
		}
	case cmd.Basis != api.BasisRan || len(cmd.Evidence) > 0:
		return api.CheckRow{}, errBadResult
	case !at.Rows[i].Runnable():
		return api.CheckRow{}, fmt.Errorf("%w: %s", errNotRun, row)
	}

	if err := h.record(ctx, project, data); err != nil {
		return api.CheckRow{}, err
	}

	return h.checks.States(ctx, at)[i], nil
}

func isOutcome(s string) bool { return s == api.CheckConfirmed || s == api.CheckFailed }

// rowOf is the place of the row in the checkout's gate, when it still reads as
// the one who has a result for it knows it.
func rowOf(at domain.SpecCheckout, id, identity string) (int, error) {
	i := slices.IndexFunc(at.Rows, func(r specguard.Row) bool { return r.ID == id })

	switch {
	case i < 0:
		return 0, fmt.Errorf("%w: %s", domain.ErrNoRow, id)
	case at.Rows[i].Identity() != identity:
		return 0, fmt.Errorf("%w: %s", errRowEdited, id)
	default:
		return i, nil
	}
}

func (h *Handler) record(ctx context.Context, project string, data domain.CheckRecordedData) error {
	h.recording.Lock()
	defer h.recording.Unlock()

	if h.checks.Has(project, data.SpecID, data.ResultID) {
		return nil
	}

	e, err := recorded(project, data, h.now())
	if err != nil {
		return err
	}

	return h.bus.Publish(ctx, e) //nolint:wrapcheck // the bus's own error
}

func (h *Handler) open(ctx context.Context, project, specID, folder string) (domain.SpecCheckout, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return domain.SpecCheckout{}, domain.ErrNotFound
	}

	return h.checks.Open(ctx, proj, folder, specID) //nolint:wrapcheck // the domain's own errors
}

// HandleRead handles GET /v1/projects/{slug}/specs/{id}/checks?folder=.
func (h *Handler) HandleRead(w http.ResponseWriter, r *http.Request) {
	out, err := h.Read(r.Context(), r.PathValue("slug"), r.PathValue("id"), r.URL.Query().Get("folder"))
	answer(w, out, err)
}

// ServeHTTP handles POST /v1/projects/{slug}/specs/{id}/checks/{row}/results.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var cmd Command
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	out, err := h.Handle(r.Context(), r.PathValue("slug"), r.PathValue("id"), r.PathValue("row"), cmd)
	answer(w, out, err)
}

func answer(w http.ResponseWriter, out any, err error) {
	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, out)
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrNoRow):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, errRowEdited), errors.Is(err, errCodeChanged), errors.Is(err, errClosed),
		errors.Is(err, errConfirmed), errors.Is(err, domain.ErrInvalidWorkflow):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrNotACheckout), errors.Is(err, errBadResult), errors.Is(err, errNotRun),
		errors.Is(err, errBadSeen), errors.Is(err, errBadReason), errors.Is(err, contracts.ErrInvalid):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
