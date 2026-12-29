// Package registerspec is the slice behind POST /v1/projects/{slug}/specs
// (INK-8 R13): /spec-new writes the spec file from its one template, and
// `agentink-cli spec new <path>` makes the hub read it at once and announce it as
// SpecChanged{action: created}. The hub never writes a spec file here.
package registerspec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// defaultSpecsDir is where specs live when the project names no folder.
const defaultSpecsDir = "docs/specs"

// ErrNotASpec means the path is not a spec file in the project's specs folder.
var ErrNotASpec = errors.New("registerspec: not a spec file in the project's specs folder")

// ErrIDTaken means the board already holds the file's id for another file.
var ErrIDTaken = errors.New("registerspec: the spec id belongs to another file on the board")

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Refresher reads one spec from disk into the hub's projections (the
// workspace scanner).
type Refresher interface {
	RefreshSpec(ctx context.Context, project, specID string) (api.SpecDetail, error)
}

// Handler registers spec files.
type Handler struct {
	bus       Publisher
	projects  Projects
	refresher Refresher
	now       func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, refresher Refresher, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, refresher: refresher, now: now}
}

// Handle reads the spec at cmd.Path (relative to the project root, inside its
// specs folder), refreshes it into the projections and emits created.
func (h *Handler) Handle(ctx context.Context, project string, cmd Command) (api.SpecDetail, error) {
	if err := domain.ValidateOrigin(cmd.Origin); err != nil {
		return api.SpecDetail{}, err
	}

	proj, err := h.projects.Get(project)
	if err != nil {
		return api.SpecDetail{}, domain.ErrNotFound
	}

	id, rel, err := specID(proj, cmd.Path)
	if err != nil {
		return api.SpecDetail{}, err
	}

	detail, err := h.refresher.RefreshSpec(ctx, project, id)
	if err != nil {
		return api.SpecDetail{}, fmt.Errorf("registerspec: %w", err)
	}

	if filepath.ToSlash(filepath.Clean(detail.Path)) != rel {
		return api.SpecDetail{}, fmt.Errorf("%w: %s is %s", ErrIDTaken, id, detail.Path)
	}

	if err := h.publish(ctx, project, detail, cmd.Origin); err != nil {
		return api.SpecDetail{}, err
	}

	return detail, nil
}

// specID reads the id of the spec file at rel, which must be a .md file in
// the project's specs folder, resolving inside the project; it returns the
// cleaned path beside it.
func specID(proj api.Project, rel string) (string, string, error) {
	dir := proj.SpecsDir
	if dir == "" {
		dir = defaultSpecsDir
	}

	clean := filepath.ToSlash(filepath.Clean(rel))
	if filepath.IsAbs(rel) || filepath.Ext(clean) != ".md" || !strings.HasPrefix(clean, strings.TrimSuffix(dir, "/")+"/") {
		return "", "", ErrNotASpec
	}

	abs, err := domain.SafeFilePath(proj.Path, clean)
	if err != nil {
		return "", "", err //nolint:wrapcheck // the domain's own sentinel
	}

	data, err := os.ReadFile(abs) //nolint:gosec // verified by SafeFilePath
	if err != nil {
		return "", "", errors.Join(ErrNotASpec, err)
	}

	sp, ok := domain.ParseSpecFile(proj.Slug, clean, data, false)
	if !ok || sp.Summary.ID == "" {
		return "", "", ErrNotASpec
	}

	return sp.Summary.ID, clean, nil
}

func (h *Handler) publish(ctx context.Context, project string, d api.SpecDetail, origin string) error {
	payload, err := json.Marshal(domain.SpecChangedData{
		SpecID:   d.ID,
		Title:    d.Title,
		Path:     d.Path,
		Vault:    d.AgentContext.Vault,
		Step:     d.Step,
		Status:   d.Status,
		Column:   d.Column,
		Branch:   d.Branch,
		Updated:  d.Updated,
		SpecHash: d.SpecHash,
		Action:   ActionCreated,
		Origin:   origin,
	})
	if err != nil {
		return fmt.Errorf("registerspec: marshal event: %w", err)
	}

	now := h.now()
	id := eventlog.NewID(now)

	return h.bus.Publish(ctx, eventlog.Envelope{ //nolint:wrapcheck // the bus's own error
		ID: id, SchemaVersion: domain.SpecChangedSchemaVersion, Type: domain.EventSpecChanged, At: now.UTC(), Project: project,
		Subject: "spec/" + d.ID, Rev: 1, CorrelationID: id, Data: payload,
	})
}

// ServeHTTP handles POST /v1/projects/{slug}/specs.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var cmd Command
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	detail, err := h.Handle(r.Context(), r.PathValue("slug"), cmd)

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, detail)
	case errors.Is(err, ErrNotASpec), errors.Is(err, domain.ErrBadOrigin), errors.Is(err, domain.ErrPathEscape):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrIDTaken):
		httpapi.WriteError(w, http.StatusConflict, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
