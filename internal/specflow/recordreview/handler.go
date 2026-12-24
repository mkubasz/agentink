// Package recordreview is the slice behind POST …/specs/{id}/review-rounds and
// GET …/specs/{id}/review-report (ADR 0035): the agent that builds hands over
// what each review round said, and the hub counts what the reviews were worth.
// It calls no model and stops nothing.
package recordreview

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// What one round may hold.
const (
	maxFindings = 200
	maxName     = 100 // a model, an id
	maxText     = 500 // a title, a place
)

var errBadRound = errors.New("recordreview: not a review round")

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Handler records review rounds and reports on them.
type Handler struct {
	bus      Publisher
	projects Projects
	checks   *domain.Checks
	now      func() time.Time

	recording sync.Mutex // a round sent twice at once is stored once
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, checks *domain.Checks, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, checks: checks, now: now}
}

// Handle records one round and returns the report with it.
func (h *Handler) Handle(ctx context.Context, project, specID string, cmd Command) (api.ReviewReport, error) {
	if err := check(cmd); err != nil {
		return api.ReviewReport{}, err
	}

	spec, err := h.read(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.ReviewReport{}, err
	}

	data := domain.ReviewRoundRecordedData{
		SpecID: specID, Round: cmd.Round, Scope: cmd.Scope, Model: redact.Patterns(cmd.Model), Findings: cmd.Findings,
	}
	for i := range data.Findings {
		data.Findings[i].ID = redact.Patterns(data.Findings[i].ID)
		data.Findings[i].Title = redact.Patterns(data.Findings[i].Title)
		data.Findings[i].Where = redact.Patterns(data.Findings[i].Where)
	}

	if err := h.record(ctx, project, data); err != nil {
		return api.ReviewReport{}, err
	}

	return h.checks.ReviewReport(project, specID, spec.AgentContext.LogLines), nil
}

// Report counts what the rounds handed over so far were worth.
func (h *Handler) Report(ctx context.Context, project, specID string) (api.ReviewReport, error) {
	spec, err := h.read(ctx, project, specID, "")
	if err != nil {
		return api.ReviewReport{}, err
	}

	return h.checks.ReviewReport(project, specID, spec.AgentContext.LogLines), nil
}

func (h *Handler) read(ctx context.Context, project, specID, folder string) (domain.ParsedSpec, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return domain.ParsedSpec{}, domain.ErrNotFound
	}

	return h.checks.ReadSpec(ctx, proj, folder, specID) //nolint:wrapcheck // the domain's own errors
}

func (h *Handler) record(ctx context.Context, project string, data domain.ReviewRoundRecordedData) error {
	h.recording.Lock()
	defer h.recording.Unlock()

	if h.checks.HasRound(project, data) {
		return nil
	}

	e, err := recorded(project, data, h.now())
	if err != nil {
		return err
	}

	return h.bus.Publish(ctx, e) //nolint:wrapcheck // the bus's own error
}

// check names what is wrong with a round, so the file can be mended.
func check(cmd Command) error {
	switch {
	case cmd.Round < 1:
		return fmt.Errorf("%w: rounds are counted from 1", errBadRound)
	case cmd.Scope != api.ReviewFull && cmd.Scope != api.ReviewDelta:
		return fmt.Errorf("%w: scope %q is neither %s nor %s", errBadRound, cmd.Scope, api.ReviewFull, api.ReviewDelta)
	case strings.TrimSpace(cmd.Model) == "":
		return fmt.Errorf("%w: model names who reviewed", errBadRound)
	case utf8.RuneCountInString(cmd.Model) > maxName:
		return fmt.Errorf("%w: model has more than %d characters", errBadRound, maxName)
	case cmd.Findings == nil:
		return fmt.Errorf("%w: findings is missing; a round that found nothing says []", errBadRound)
	case len(cmd.Findings) > maxFindings:
		return fmt.Errorf("%w: %d findings, and at most %d fit in one", errBadRound, len(cmd.Findings), maxFindings)
	}

	seen := make(map[string]bool, len(cmd.Findings))

	for i, f := range cmd.Findings {
		if err := checkFinding(i+1, f); err != nil {
			return err
		}

		if seen[f.ID] {
			return fmt.Errorf("%w: finding %s is there twice", errBadRound, f.ID)
		}

		seen[f.ID] = true
	}

	return nil
}

func checkFinding(n int, f api.ReviewFinding) error {
	if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.Title) == "" {
		return fmt.Errorf("%w: finding %d needs an id and a title", errBadRound, n)
	}

	if utf8.RuneCountInString(f.ID) > maxName || utf8.RuneCountInString(f.Title) > maxText || utf8.RuneCountInString(f.Where) > maxText {
		return fmt.Errorf("%w: finding %d is too long: an id has at most %d characters, a title and a where %d", errBadRound, n, maxName, maxText)
	}

	if err := oneOf(f.ID, "severity", f.Severity, api.SeverityBlocks, api.SeverityShould, api.SeverityNote); err != nil {
		return err
	}

	return oneOf(f.ID, "outcome", f.Outcome, api.FindingFixed, api.FindingAcceptedRisk, api.FindingFollowUp,
		api.FindingNotReal, api.FindingSpecConflict, api.FindingOpen)
}

func oneOf(id, field, value string, known ...string) error {
	if slices.Contains(known, value) {
		return nil
	}

	return fmt.Errorf("%w: finding %s has the %s %q; it is one of %s", errBadRound, id, field, value, strings.Join(known, ", "))
}

// ServeHTTP handles POST /v1/projects/{slug}/specs/{id}/review-rounds.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var cmd Command
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	out, err := h.Handle(r.Context(), r.PathValue("slug"), r.PathValue("id"), cmd)
	answer(w, out, err)
}

// ServeReport handles GET /v1/projects/{slug}/specs/{id}/review-report.
func (h *Handler) ServeReport(w http.ResponseWriter, r *http.Request) {
	out, err := h.Report(r.Context(), r.PathValue("slug"), r.PathValue("id"))
	answer(w, out, err)
}

func answer(w http.ResponseWriter, out api.ReviewReport, err error) {
	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, out)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, errBadRound), errors.Is(err, domain.ErrNotACheckout):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
