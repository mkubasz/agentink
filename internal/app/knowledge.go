package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	knowledgedomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
	stewarddomain "github.com/mkubasz/agentink/internal/steward/domain"
)

func (a *App) initKnowledge() error {
	store, err := knowledgedomain.OpenStore(filepath.Join(a.cfg.DataDir, "decision-graph.jsonl"))
	if err != nil {
		return err
	}

	reportStore, err := knowledgedomain.OpenReportStore(filepath.Join(a.cfg.DataDir, "business-reports.jsonl"))
	if err != nil {
		return err
	}

	scoutReports := scoutdomain.NewReportStore(a.cfg.DataDir)

	a.knowledgeStore = store
	a.knowledgeHandler = knowledgemanage.New(knowledgemanage.Options{
		Store:       store,
		ReportStore: reportStore,
		Duck:        a.duck,
		Completer: stewardCompleterAdapter{
			vault:   a.stewardVault,
			workDir: a.cfg.DataDir,
		},
		GetProject: func(slug string) (knowledgemanage.ProjectInfo, bool) {
			p, err := a.registry.Get(slug)
			if err != nil {
				return knowledgemanage.ProjectInfo{}, false
			}

			return knowledgemanage.ProjectInfo{Slug: p.Slug, Name: p.Name, Path: p.Path}, true
		},
		ListProject: func() []knowledgemanage.ProjectInfo {
			all := a.registry.List()
			out := make([]knowledgemanage.ProjectInfo, 0, len(all))

			for _, p := range all {
				out = append(out, knowledgemanage.ProjectInfo{Slug: p.Slug, Name: p.Name, Path: p.Path})
			}

			return out
		},
		ListPlans: func(project string) []api.PlanView {
			return a.specstore.ListPlans(project)
		},
		ListSpecs: func(project string) []api.SpecSummary {
			return a.specstore.ListSpecs(specdomain.SpecFilter{Project: project, IncludeArchived: true})
		},
		GetMission: a.missions.Get,
		ListMissions: func(project string) []api.MissionView {
			return a.missions.List(agentsdomain.MissionFilter{Project: project})
		},
		GetMissionActivity: func(missionID string) []api.MissionActivity {
			if a.activity == nil || strings.TrimSpace(missionID) == "" {
				return nil
			}

			recs, err := a.activity.All(missionID)
			if err != nil {
				return nil
			}

			return recs
		},
		GetScout: func(id string) (api.ScoutExpedition, string, bool) {
			if a.scoutExps == nil {
				return api.ScoutExpedition{}, "", false
			}

			exp, ok := a.scoutExps.Get(id)
			if !ok {
				return api.ScoutExpedition{}, "", false
			}

			repMD, _, _ := scoutReports.Load(id)

			return exp, repMD, true
		},
		ListScouts: func(project string) []api.ScoutExpedition {
			if a.scoutExps == nil {
				return nil
			}

			return a.scoutExps.List(scoutdomain.ExpeditionFilter{Project: project})
		},
	})

	a.knowledgeAuto = newKnowledgeAutoWorker(a.knowledgeHandler, a.stewardVault, a.sse, a.logger, a.knowledgeAutoMode())

	return nil
}

func (a *App) knowledgeAutoMode() string {
	if !a.cfg.EnableAgentLaunch && (a.cfg.HTTPListen == "" || a.cfg.HTTPListen == config.HTTPOff) {
		return "heuristic"
	}

	return "auto"
}

const (
	knowledgeAutoQueueSize  = 16
	knowledgeAutoJobTimeout = 45 * time.Second
)

// knowledgeAutoWorker runs bounded, opt-in background Knowledge Graph
// enrichment when missions finish or specs move to Done.
type knowledgeAutoWorker struct {
	handler *knowledgemanage.Handler
	vault   *stewarddomain.Vault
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

func newKnowledgeAutoWorker(
	handler *knowledgemanage.Handler,
	vault *stewarddomain.Vault,
	sse *httpapi.SSEBroker,
	logger *slog.Logger,
	mode string,
) *knowledgeAutoWorker {
	ctx, cancel := context.WithCancel(context.Background())
	w := &knowledgeAutoWorker{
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

func (w *knowledgeAutoWorker) Handle(_ context.Context, e eventlog.Envelope) error {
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
	case agentsdomain.EventMissionFinished:
		var d agentsdomain.MissionFinishedData

		_ = json.Unmarshal(e.Data, &d)

		mid := strings.TrimSpace(d.MissionID)
		if mid == "" {
			mid = strings.TrimPrefix(e.Subject, "mission/")
		}

		if mid == "" {
			return api.KnowledgeEnrichRequest{}, false
		}

		proj := e.Project
		if proj == agentsdomain.GlobalMissionProject {
			proj = ""
		}

		return api.KnowledgeEnrichRequest{
			Project:   proj,
			ScopeKind: knowledgedomain.ScopeMission,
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
			ScopeKind: knowledgedomain.ScopeSpec,
			SpecID:    strings.TrimSpace(d.SpecID),
			Mode:      mode,
			Limit:     40,
		}, true

	default:
		return api.KnowledgeEnrichRequest{}, false
	}
}

func (w *knowledgeAutoWorker) loop(ctx context.Context) {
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

func (w *knowledgeAutoWorker) Close() {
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

func (a *App) registerKnowledgeRoutes(mux *http.ServeMux, guard bool) {
	wrap := func(h http.HandlerFunc) http.Handler {
		if guard {
			return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h)
		}

		return h
	}

	mux.Handle("GET /v1/knowledge/graph", http.HandlerFunc(a.knowledgeHandler.HandleGetGraph))
	mux.Handle("GET /v1/knowledge/reports", http.HandlerFunc(a.knowledgeHandler.HandleListReports))
	mux.Handle("POST /v1/knowledge/enrich", wrap(a.knowledgeHandler.HandleEnrich))
	mux.Handle("POST /v1/knowledge/report", wrap(a.knowledgeHandler.HandleGenerateReport))
	mux.Handle("POST /v1/knowledge/duckpgq/install", wrap(a.knowledgeHandler.HandleInstallDuckPGQ))
}

// stewardCompleterAdapter bridges internal/knowledge/domain.Completer to
// internal/steward/domain.AIProvider inside the composition root (ADR 0001).
type stewardCompleterAdapter struct {
	vault   *stewarddomain.Vault
	workDir string
}

func (s stewardCompleterAdapter) Complete(
	ctx context.Context,
	providerID, model, systemPrompt, userPrompt string,
) (output, usedProvider, usedModel string, err error) {
	if s.vault == nil {
		return "", "", "", errors.New("steward provider vault unavailable")
	}

	cfg, err := s.resolveCheapestProvider(providerID)
	if err != nil {
		return "", "", "", err
	}

	if !cfg.Enabled {
		return "", "", "", fmt.Errorf("provider %q is disabled", cfg.ID)
	}

	chosenModel := strings.TrimSpace(model)
	if chosenModel == "" {
		chosenModel = cheapestModelForProvider(cfg)
	}

	effort := cfg.Effort
	if strings.TrimSpace(model) == "" && cfg.Kind == api.ProviderKindCLI {
		effort = "low"
	}

	provider, err := stewarddomain.BuildProvider(cfg, stewarddomain.ProviderFactoryOptions{
		WorkDir: s.workDir,
	})
	if err != nil {
		return "", "", "", err
	}

	temp := 0.1

	var sb strings.Builder

	err = provider.StreamChat(ctx, stewarddomain.ChatRequest{
		Model:        chosenModel,
		Effort:       effort,
		SystemPrompt: systemPrompt,
		Temperature:  &temp,
		Messages: []api.StewardMessage{
			{Role: "user", Content: userPrompt},
		},
	}, func(chunk api.StewardStreamChunk) error {
		if chunk.Type == "text_delta" {
			sb.WriteString(chunk.Text)
		}

		return nil
	})
	if err != nil {
		return "", cfg.ID, chosenModel, err
	}

	return sb.String(), cfg.ID, chosenModel, nil
}

// resolveCheapestProvider picks the explicit providerID when requested, or
// automatically selects the cheapest ready provider from Steward's vault
// (preferring cheap configured HTTP APIs or cheap local CLIs over unavailable ones).
func (s stewardCompleterAdapter) resolveCheapestProvider(providerID string) (stewarddomain.ProviderConfig, error) {
	if strings.TrimSpace(providerID) != "" {
		cfg, _, err := s.vault.ResolveProvider(providerID)

		return cfg, err
	}

	pub := s.vault.Public()
	avail := make(map[string]api.StewardProviderPublic, len(pub.Providers))
	for _, p := range pub.Providers {
		if p.Enabled && p.Available {
			avail[p.ID] = p
		}
	}

	// Prefer cheapest ready providers in cost-first order; fall back to active_provider.
	cheapestOrder := []string{
		"gemini-api",
		"openrouter",
		"cloudflare",
		"openai",
		"gemini-cli",
		"pi-cli",
		"agy-cli",
		"claude-cli",
		"codex-cli",
	}

	// If the owner explicitly configured an API-key HTTP provider or active cheap CLI, pick the cheapest ready one.
	for _, id := range cheapestOrder {
		p, ok := avail[id]
		if !ok {
			continue
		}

		// Only pick HTTP API providers automatically when they have an API key configured.
		if p.Kind == api.ProviderKindOpenAI && !p.HasAPIKey {
			continue
		}

		cfg, _, err := s.vault.ResolveProvider(id)
		if err == nil {
			return cfg, nil
		}
	}

	// Fall back to the active provider (including local Ollama if active).
	cfg, _, err := s.vault.ResolveProvider("")

	return cfg, err
}

func cheapestModelForProvider(cfg stewarddomain.ProviderConfig) string {
	switch strings.ToLower(strings.TrimSpace(cfg.ID)) {
	case "claude-cli":
		return "haiku"
	case "agy-cli":
		return "gemini-4-carbon-low"
	case "pi-cli":
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		return "gemini-3.5-flash-lite"
	case "gemini-cli":
		return "gemini-2.5-flash-lite"
	case "codex-cli":
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		return "gpt-4.1-mini"
	default:
		if strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}

		if len(cfg.Models) > 0 {
			return cfg.Models[0]
		}

		return ""
	}
}
