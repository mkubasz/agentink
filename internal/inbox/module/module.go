// Package module wires the inbox context: its two projections and the question
// routes (ADR 0052). It is the only package of the context that knows which
// slices exist; the slices stay unaware of each other.
package module

import (
	"context"
	"net/http"

	"github.com/mkubasz/agentink/internal/inbox/askquestion"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/getquestion"
	"github.com/mkubasz/agentink/internal/inbox/listinbox"
	"github.com/mkubasz/agentink/internal/inbox/withdrawquestion"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Publisher is the bus the slices emit to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Deps is what the inbox needs from the rest of the hub. Each field is the
// narrowest thing the module uses, so tests pass fakes.
type Deps struct {
	Bus      Publisher
	Projects askquestion.Projects
	// PlanLookup resolves plan_id from (project, spec_id); nil leaves it empty.
	PlanLookup domain.PlanLookup
	// CanRetry says whether a manual wake is possible for a question; nil means never.
	CanRetry func(questionID string) bool
	// Query is the indexed inbox query; nil or an error falls back to memory.
	Query listinbox.QueryFunc
}

// Module is the inbox context.
type Module struct {
	inbox     *domain.Inbox
	questions *domain.Questions
	ask       *askquestion.Handler
	confirm   *confirmanswer.Handler
	withdraw  *withdrawquestion.Handler
	list      http.Handler
	get       http.Handler
}

// New builds the projections and the slices.
func New(d Deps) *Module {
	m := &Module{inbox: domain.NewInbox(), questions: domain.NewQuestions()}

	m.ask = askquestion.New(d.Bus, d.Projects, nil)
	m.confirm = confirmanswer.New(d.Bus, m.questions, nil)
	m.withdraw = withdrawquestion.New(d.Bus, m.questions, nil)

	listOpts := []listinbox.Option{listinbox.WithQuestions(m.questions)}
	getOpts := []getquestion.Option{}

	if d.PlanLookup != nil {
		listOpts = append(listOpts, listinbox.WithPlanLookup(d.PlanLookup))
		getOpts = append(getOpts, getquestion.WithPlanLookup(d.PlanLookup))
	}

	if d.CanRetry != nil {
		listOpts = append(listOpts, listinbox.WithRetryCheck(d.CanRetry))
		getOpts = append(getOpts, getquestion.WithRetryCheck(d.CanRetry))
	}

	if d.Query != nil {
		listOpts = append(listOpts, listinbox.WithQuery(d.Query))
	}

	m.list = listinbox.New(m.inbox, listOpts...)
	m.get = getquestion.New(m.questions, getOpts...)

	return m
}

// Inbox is the read model of the owner's inbox rows.
func (m *Module) Inbox() *domain.Inbox { return m.inbox }

// Questions is the read model of every question and its answer.
func (m *Module) Questions() *domain.Questions { return m.questions }

// Ask is the slice the host link also calls for a question from a registered machine.
func (m *Module) Ask() *askquestion.Handler { return m.ask }

// Confirm is the slice behind POST /v1/questions/{id}/answer, which the session channel also calls.
func (m *Module) Confirm() *confirmanswer.Handler { return m.confirm }

// Withdraw is the slice the host link also calls to withdraw a question.
func (m *Module) Withdraw() *withdrawquestion.Handler { return m.withdraw }

// RegisterProjections subscribes both read models.
func (m *Module) RegisterProjections(b *bus.Bus) {
	b.Subscribe("inbox.projection", func(_ context.Context, e eventlog.Envelope) error { return m.inbox.Apply(e) })
	b.Subscribe("inbox.questions", func(_ context.Context, e eventlog.Envelope) error { return m.questions.Apply(e) })
}

// RegisterReactions is empty: delivery of an answer is a reaction of agents.
func (m *Module) RegisterReactions(*bus.Bus) {}

// RegisterRoutes adds the question and inbox routes.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /v1/questions", m.ask)
	mux.Handle("GET /v1/inbox", m.list)
	mux.Handle("GET /v1/questions/{id}", m.get)
	mux.Handle("POST /v1/questions/{id}/answer", m.confirm)
	mux.Handle("POST /v1/questions/confirm-batch", http.HandlerFunc(m.confirm.HandleBatch))
	mux.Handle("POST /v1/questions/{id}/withdraw", m.withdraw)
}

// Close has nothing to release: the inbox starts no worker.
func (m *Module) Close() error { return nil }
