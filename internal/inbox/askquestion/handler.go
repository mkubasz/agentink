// Package askquestion is the slice behind `agentink-cli ask`: validate the question
// against its contract, find its project, emit QuestionAsked (ADR 0001).
package askquestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// ErrNoProject is returned when neither the slug nor the working directory
// names a registered project.
var ErrNoProject = errors.New("askquestion: no project: pass --project or run inside a registered repository")

// ErrSpecPath is returned when the question names a spec file the answer
// writer must never touch: outside the project, or not a plain relative path.
var ErrSpecPath = contracts.ErrSpecPath

// ErrBadID is returned when a machine's question does not carry an id the hub
// can use.
var ErrBadID = errors.New("askquestion: not the id of a question")

// Publisher is the bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug or by working directory.
type Projects interface {
	Get(slug string) (api.Project, error)
	ByCwd(cwd string) (api.Project, error)
}

// Handler asks questions.
type Handler struct {
	bus      Publisher
	projects Projects
	now      func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, now: now}
}

// Handle validates, resolves the project and emits QuestionAsked.
func (h *Handler) Handle(ctx context.Context, req api.AskRequest) (api.AskResponse, error) {
	if err := contracts.CheckQuestion(req.Question); err != nil {
		return api.AskResponse{}, err //nolint:wrapcheck // the contract's own error, as before
	}

	project, err := h.resolve(req)
	if err != nil {
		return api.AskResponse{}, err
	}

	now := h.now()

	return h.publish(ctx, eventlog.NewID(now), now, project.Slug, domain.Asked{Question: req.Question})
}

// HostAsk is a question that an agent on a registered machine asked there: the
// machine gave it its id, also without a link (ADR 0022).
type HostAsk struct {
	ID       string
	Host     string
	Project  string // granted to the machine; the link checked it
	Question json.RawMessage
}

// HandleHost checks a machine's question as the socket checks one and emits
// QuestionAsked under the machine's id, with the machine named in it.
func (h *Handler) HandleHost(ctx context.Context, q HostAsk) (api.AskResponse, error) {
	if !eventlog.ValidID(q.ID) {
		return api.AskResponse{}, ErrBadID
	}

	if err := contracts.CheckQuestion(q.Question); err != nil {
		return api.AskResponse{}, err //nolint:wrapcheck // the contract's own error
	}

	if _, err := h.projects.Get(q.Project); err != nil {
		return api.AskResponse{}, fmt.Errorf("%w: %w", ErrNoProject, err)
	}

	return h.publish(ctx, q.ID, h.now(), q.Project, domain.Asked{Question: q.Question, Host: q.Host})
}

func (h *Handler) publish(ctx context.Context, id string, now time.Time, project string, asked domain.Asked) (api.AskResponse, error) {
	hash, err := domain.ContentHash(asked.Question)
	if err != nil {
		return api.AskResponse{}, err
	}

	asked.ContentHash = hash

	data, err := json.Marshal(asked)
	if err != nil {
		return api.AskResponse{}, fmt.Errorf("askquestion: marshal: %w", err)
	}

	e := eventlog.Envelope{
		ID: id, Type: domain.EventAsked, At: now, Project: project,
		Subject: "question/" + id, Rev: 1, Data: data, CorrelationID: id,
	}

	if err := h.bus.Publish(ctx, e); err != nil {
		return api.AskResponse{}, err
	}

	return api.AskResponse{QuestionID: id, Project: project, Rev: 1, Status: domain.StatusAsked}, nil
}

const (
	scoutGlobalProject   = "scout-global"
	missionGlobalProject = "missions-global"
)

func (h *Handler) resolve(req api.AskRequest) (api.Project, error) {
	if req.Project == scoutGlobalProject {
		return api.Project{Slug: scoutGlobalProject, Name: "Scout"}, nil
	}

	if req.Project == missionGlobalProject {
		return api.Project{Slug: missionGlobalProject, Name: "Missions"}, nil
	}

	if req.Project != "" {
		p, err := h.projects.Get(req.Project)
		if err != nil {
			return api.Project{}, fmt.Errorf("%w: %w", ErrNoProject, err)
		}

		return p, nil
	}

	if req.Cwd != "" {
		if p, err := h.projects.ByCwd(req.Cwd); err == nil {
			return p, nil
		}
	}

	return api.Project{}, ErrNoProject
}
