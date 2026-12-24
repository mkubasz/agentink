// Package recordcheck is the slice behind /v1/projects/{slug}/specs/{id}/checks
// (ADR 0035): it keeps what `ink check` found about a spec's gate rows and says
// which results still hold for the code in a checkout. It never runs a command.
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

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/platform/textclip"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

var (
	errBadResult = errors.New("recordcheck: a result needs an id, a fingerprint, the basis ran and the outcome confirmed or failed")
	errNoRow     = errors.New("recordcheck: the spec has no such row")
	errRowEdited = errors.New("recordcheck: the row was edited since its check started: run it again")
	errNotRun    = errors.New("recordcheck: only a local row with a command is run by ink")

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

// Handler records results and answers with the rows' states.
type Handler struct {
	bus      Publisher
	projects Projects
	checks   *domain.Checks
	now      func() time.Time

	recording sync.Mutex // a result sent twice at once is stored once
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, checks *domain.Checks, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, checks: checks, now: now}
}

// Read is the spec's rows with their states in the checkout in folder.
func (h *Handler) Read(ctx context.Context, project, specID, folder string) (api.SpecChecks, error) {
	at, err := h.open(ctx, project, specID, folder)
	if err != nil {
		return api.SpecChecks{}, err
	}

	return api.SpecChecks{
		Project: project, SpecID: specID, Folder: at.Root, Fingerprint: at.Tree.ID,
		Ignore: at.Ignore, Nested: at.Tree.Nested, Rows: h.checks.States(ctx, at),
	}, nil
}

// Handle records one result and returns the row as it stands now.
func (h *Handler) Handle(ctx context.Context, project, specID, row string, cmd Command) (api.CheckRow, error) {
	if !resultID.MatchString(cmd.ResultID) || !fingerprint.MatchString(cmd.Fingerprint) || cmd.Basis != api.BasisRan ||
		cmd.Outcome != api.CheckConfirmed && cmd.Outcome != api.CheckFailed || len(cmd.Tail) > specguard.MaxTail {
		return api.CheckRow{}, errBadResult
	}

	at, err := h.open(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.CheckRow{}, err
	}

	i := slices.IndexFunc(at.Rows, func(r specguard.Row) bool { return r.ID == row })

	switch {
	case i < 0:
		return api.CheckRow{}, fmt.Errorf("%w: %s", errNoRow, row)
	case at.Rows[i].Identity() != cmd.Identity:
		return api.CheckRow{}, fmt.Errorf("%w: %s", errRowEdited, row)
	case !at.Rows[i].Runnable():
		return api.CheckRow{}, fmt.Errorf("%w: %s", errNotRun, row)
	}

	if err := h.record(ctx, project, domain.CheckRecordedData{
		SpecID: specID, Row: row, Identity: cmd.Identity, Command: at.Rows[i].Run, ResultID: cmd.ResultID,
		Basis: cmd.Basis, Outcome: cmd.Outcome, ExitCode: cmd.ExitCode, Folder: at.Root,
		Fingerprint: cmd.Fingerprint,
		Tail:        textclip.Tail(redact.Patterns(cmd.Tail), specguard.MaxTail),
	}); err != nil {
		return api.CheckRow{}, err
	}

	return h.checks.States(ctx, at)[i], nil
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

	return domain.OpenSpecCheckout(ctx, proj, folder, specID) //nolint:wrapcheck // the domain's own errors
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
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, errNoRow):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, errRowEdited):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrNotACheckout), errors.Is(err, errBadResult), errors.Is(err, errNotRun):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
