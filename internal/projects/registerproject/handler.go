// Package registerproject is the slice that adds a project to the hub:
// validate, refuse a conflicting re-registration, emit ProjectRegistered.
package registerproject

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
)

// ErrConflict is returned when the slug is taken by a different path.
var ErrConflict = errors.New("registerproject: slug already registered with another path")

// Publisher is the bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Handler registers projects.
type Handler struct {
	bus      Publisher
	registry *domain.Registry
	now      func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, registry *domain.Registry, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, registry: registry, now: now}
}

// Handle registers a project. Registering the same slug and path again with no
// metadata changes is a no-op that returns the existing project; providing new
// metadata (name, specs_dir, orchestrator, type or tags) updates it.
func (h *Handler) Handle(ctx context.Context, req api.RegisterProjectRequest) (api.Project, error) {
	d := domain.Registered{
		Slug: req.Slug, Name: req.Name, Path: req.Path, SpecsDir: req.SpecsDir,
		Orchestrator: req.Orchestrator, Type: req.Type, Tags: req.Tags, Place: req.Place,
	}
	if err := d.Validate(); err != nil {
		return api.Project{}, err
	}

	if existing, err := h.registry.Get(d.Slug); err == nil {
		if existing.Path != d.Path {
			return api.Project{}, fmt.Errorf("%w: %s is %s", ErrConflict, d.Slug, existing.Path)
		}

		merged, changed := mergeUpdate(existing, req, d)
		if !changed {
			return existing, nil
		}

		d = merged
	}

	data, err := json.Marshal(d)
	if err != nil {
		return api.Project{}, fmt.Errorf("registerproject: marshal: %w", err)
	}

	now := h.now()
	e := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: domain.EventRegistered, At: now,
		Project: d.Slug, Subject: "project/" + d.Slug, Rev: 1, Data: data,
	}
	e.CorrelationID = e.ID

	if err := h.bus.Publish(ctx, e); err != nil {
		return api.Project{}, err
	}

	return h.registry.Get(d.Slug)
}

func mergeUpdate(existing api.Project, req api.RegisterProjectRequest, normalized domain.Registered) (domain.Registered, bool) {
	out := domain.Registered{
		Slug:         existing.Slug,
		Name:         existing.Name,
		Path:         existing.Path,
		SpecsDir:     existing.SpecsDir,
		Orchestrator: existing.Orchestrator,
		Type:         existing.Type,
		Tags:         append([]string(nil), existing.Tags...),
		Place:        existing.Place,
	}
	changed := false

	if req.Name != "" && normalized.Name != existing.Name {
		out.Name = normalized.Name
		changed = true
	}

	if req.SpecsDir != "" && normalized.SpecsDir != existing.SpecsDir {
		out.SpecsDir = normalized.SpecsDir
		changed = true
	}

	if req.Orchestrator != "" && normalized.Orchestrator != existing.Orchestrator {
		out.Orchestrator = normalized.Orchestrator
		changed = true
	}

	if req.Type != "" && normalized.Type != existing.Type {
		out.Type = normalized.Type
		changed = true
	}

	if len(req.Tags) > 0 && !slices.Equal(normalized.Tags, existing.Tags) {
		out.Tags = normalized.Tags
		changed = true
	}

	if req.Place != "" && normalized.Place != existing.Place {
		out.Place = normalized.Place
		changed = true
	}

	return out, changed
}
