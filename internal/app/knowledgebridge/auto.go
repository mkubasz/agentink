// Package knowledgebridge holds the two adapters the composition root wires
// into the knowledge context: the background auto-enrichment worker that
// reacts to finished missions and closed specs, and the completer that lends
// Steward's providers to knowledge and orders (ADR 0001, INK-69).
package knowledgebridge

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	knowledgescope "github.com/mkubasz/agentink/internal/knowledge/domain/scope"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

const (
	knowledgeAutoQueueSize  = 16
	knowledgeAutoJobTimeout = 45 * time.Second
)

// AutoWorker runs bounded, opt-in background Knowledge Graph
// enrichment when missions finish or specs move to Done.
type AutoWorker struct {
	handler *knowledgemanage.Handler
	vault   *stewardvault.Vault
	sse     *httpapi.SSEBroker
	logger  *slog.Logger
	mode    string

	mu        sync.Mutex
	closed    bool
	jobs      chan api.KnowledgeEnrichRequest
	cancel    context.CancelFunc
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// NewAutoWorker starts the worker; Close stops it.
func NewAutoWorker(
	handler *knowledgemanage.Handler,
	vault *stewardvault.Vault,
	sse *httpapi.SSEBroker,
	logger *slog.Logger,
	mode string,
) *AutoWorker {
	ctx, cancel := context.WithCancel(context.Background())
	w := &AutoWorker{
		handler: handler,
		vault:   vault,
		sse:     sse,
		logger:  logger,
		mode:    mode,
		jobs:    make(chan api.KnowledgeEnrichRequest, knowledgeAutoQueueSize),
		cancel:  cancel,
	}
	w.wg.Add(1)

	go w.loop(ctx)

	return w
}

// Handle queues an enrichment for a finished mission or a closed spec.
func (w *AutoWorker) Handle(_ context.Context, e eventlog.Envelope) error {
	if w == nil || w.vault == nil || !w.vault.KnowledgeAutoEnrich() {
		return nil
	}

	req, ok := buildAutoEnrichRequest(e, w.mode)
	if !ok {
		return nil
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}

	select {
	case w.jobs <- req:
	default:
		if w.logger != nil {
			w.logger.Warn("knowledge auto-enrich queue full, dropping event", "type", e.Type, "subject", e.Subject)
		}
	}

	return nil
}

func buildAutoEnrichRequest(e eventlog.Envelope, mode string) (api.KnowledgeEnrichRequest, bool) {
	switch e.Type {
	case mission.EventMissionFinished:
		var d mission.FinishedData

		_ = json.Unmarshal(e.Data, &d)

		mid := strings.TrimSpace(d.MissionID)
		if mid == "" {
			mid = strings.TrimPrefix(e.Subject, "mission/")
		}

		if mid == "" {
			return api.KnowledgeEnrichRequest{}, false
		}

		proj := e.Project
		if proj == mission.GlobalMissionProject {
			proj = ""
		}

		return api.KnowledgeEnrichRequest{
			Project:   proj,
			ScopeKind: knowledgescope.ScopeMission,
			MissionID: mid,
			Mode:      mode,
			Limit:     40,
		}, true

	case specdomain.EventSpecChanged:
		var d specdomain.SpecChangedData
		if err := json.Unmarshal(e.Data, &d); err != nil || strings.TrimSpace(d.SpecID) == "" {
			return api.KnowledgeEnrichRequest{}, false
		}

		if !d.Terminal && !strings.EqualFold(d.Status, specdomain.StatusDone) && !strings.EqualFold(d.Column, specdomain.ColDone) {
			return api.KnowledgeEnrichRequest{}, false
		}

		return api.KnowledgeEnrichRequest{
			Project:   e.Project,
			ScopeKind: knowledgescope.ScopeSpec,
			SpecID:    strings.TrimSpace(d.SpecID),
			Mode:      mode,
			Limit:     40,
		}, true

	default:
		return api.KnowledgeEnrichRequest{}, false
	}
}

func (w *AutoWorker) loop(ctx context.Context) {
	defer w.wg.Done()

	for req := range w.jobs {
		if ctx.Err() != nil {
			return
		}

		jobCtx, cancel := context.WithTimeout(ctx, knowledgeAutoJobTimeout)
		res, err := w.handler.Enrich(jobCtx, req)

		cancel()

		if err != nil {
			if w.logger != nil && ctx.Err() == nil {
				w.logger.Warn("knowledge auto-enrich failed", "scope", req.ScopeKind, "project", req.Project, "err", err)
			}

			continue
		}

		if res.Processed > 0 && w.sse != nil {
			now := time.Now().UTC()
			w.sse.Publish(api.EventStreamMessage{
				ID:      eventlog.NewID(now),
				Type:    "KnowledgeUpdated",
				Project: req.Project,
				Subject: req.ScopeKind + "/" + firstNonEmptyStr(req.MissionID, req.SpecID, req.Project),
				At:      now,
			})
		}
	}
}

// Close drains and stops the worker; it is safe to call twice.
func (w *AutoWorker) Close() {
	if w == nil {
		return
	}

	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.jobs)
		w.mu.Unlock()
		w.cancel()
		w.wg.Wait()
	})
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}

	return ""
}
