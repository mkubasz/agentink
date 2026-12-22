package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// Completer abstracts cheap LLM text completion (wired from internal/steward in
// internal/app so internal/knowledge remains decoupled per ADR 0001).
type Completer interface {
	Complete(ctx context.Context, providerID, model, systemPrompt, userPrompt string) (output, usedProvider, usedModel string, err error)
}

// BatchTagger classifies decisions in batches into the 4-axis group tag taxonomy
// and semantic edges using either the cheapest configured AI provider or a
// deterministic zero-LLM heuristic fallback.
type BatchTagger struct {
	store     *Store
	completer Completer
	now       func() time.Time
}

// NewBatchTagger creates a BatchTagger backed by store and optional completer.
func NewBatchTagger(store *Store, completer Completer, now func() time.Time) *BatchTagger {
	if now == nil {
		now = time.Now
	}

	return &BatchTagger{store: store, completer: completer, now: now}
}

// CandidateContentHash computes a stable digest of a decision's text and answer
// so unchanged decisions do not need re-tagging unless Force is set.
func CandidateContentHash(c duckindex.EnrichmentCandidate) string {
	payload := strings.Join([]string{
		c.Title, c.Status, c.AnswerChoice, c.AnswerLabel, c.AnswerWords, c.Area, strings.Join(c.Tags, ","),
	}, "\x1f")
	sum := sha256.Sum256([]byte(payload))

	return hex.EncodeToString(sum[:12])
}

// Enrich classifies unprocessed (or forced) candidates in batches, saves them to
// the durable JSONL store, and returns the updated enrichment records.
func (b *BatchTagger) Enrich(
	ctx context.Context,
	candidates []duckindex.EnrichmentCandidate,
	knownComponents []string,
	req api.KnowledgeEnrichRequest,
) (api.KnowledgeEnrichResponse, []api.DecisionEnrichment, error) {
	return b.EnrichWithSpec(ctx, candidates, knownComponents, req, nil)
}

// EnrichWithSpec classifies and clusters candidates for a specific spec (using
// both the decisions and spec markdown context), saves them to the durable JSONL
// store, and returns the updated enrichment records.
func (b *BatchTagger) EnrichWithSpec(
	ctx context.Context,
	candidates []duckindex.EnrichmentCandidate,
	knownComponents []string,
	req api.KnowledgeEnrichRequest,
	specCtx *SpecContext,
) (api.KnowledgeEnrichResponse, []api.DecisionEnrichment, error) {
	return b.EnrichWithScope(ctx, candidates, knownComponents, req, NewSpecScopeContext(specCtx))
}

// EnrichWithScope classifies and clusters candidates for any Knowledge Base
// scope (project, plan, spec, mission, scout), saves them to the durable JSONL
// store, and returns the updated enrichment records.
func (b *BatchTagger) EnrichWithScope(
	ctx context.Context,
	candidates []duckindex.EnrichmentCandidate,
	knownComponents []string,
	req api.KnowledgeEnrichRequest,
	scopeCtx *ScopeContext,
) (api.KnowledgeEnrichResponse, []api.DecisionEnrichment, error) {
	mode := normalizeEnrichMode(req.Mode)
	focusedScope := scopeCtx != nil && scopeCtx.Kind != "" && scopeCtx.Kind != ScopeProject
	batchSize := resolveBatchSize(req.BatchSize, focusedScope)
	limit := resolveEnrichLimit(req.Limit)

	toProcess, skipped := b.selectCandidatesToProcess(candidates, req.Force, focusedScope, limit)
	if len(toProcess) == 0 {
		return buildEmptyEnrichResponse(req, mode, skipped), nil, nil
	}

	if mode == enrichModeLLM && b.completer == nil {
		return api.KnowledgeEnrichResponse{}, nil, errors.New("knowledge: no AI provider configured for LLM batch tagging")
	}

	produced, meta, err := b.classifyBatch(ctx, mode, toProcess, candidates, knownComponents, req, scopeCtx, batchSize)
	if err != nil {
		return api.KnowledgeEnrichResponse{}, nil, err
	}

	if err := b.store.UpsertBatch(produced); err != nil {
		return api.KnowledgeEnrichResponse{}, nil, err
	}

	return buildEnrichResponse(req, skipped, meta, produced), produced, nil
}

type enrichRunMeta struct {
	mode           string
	providerID     string
	model          string
	fallbackUsed   bool
	fallbackReason string
}

func (b *BatchTagger) classifyBatch(
	ctx context.Context,
	mode string,
	toProcess []duckindex.EnrichmentCandidate,
	allCandidates []duckindex.EnrichmentCandidate,
	knownComponents []string,
	req api.KnowledgeEnrichRequest,
	scopeCtx *ScopeContext,
	batchSize int,
) ([]api.DecisionEnrichment, enrichRunMeta, error) {
	meta := enrichRunMeta{mode: enrichModeHeuristic}

	if (mode == enrichModeLLM || mode == enrichModeAuto) && b.completer != nil {
		llmItems, prov, mod, err := b.enrichWithLLM(ctx, toProcess, allCandidates, knownComponents, req, scopeCtx, batchSize)
		if err == nil && len(llmItems) > 0 {
			meta.mode = enrichModeLLM
			meta.providerID = prov
			meta.model = mod

			return llmItems, meta, nil
		}

		if mode == enrichModeLLM {
			return nil, enrichRunMeta{}, fmt.Errorf("knowledge: llm batch tagging failed: %w", err)
		}

		meta.fallbackUsed = true
		if err != nil {
			meta.fallbackReason = err.Error()
		} else {
			meta.fallbackReason = "LLM returned empty classification; used heuristic fallback"
		}
	}

	return b.enrichHeuristic(toProcess, allCandidates, knownComponents, scopeCtx), meta, nil
}

func (b *BatchTagger) selectCandidatesToProcess(
	candidates []duckindex.EnrichmentCandidate,
	force, requireCluster bool,
	limit int,
) ([]duckindex.EnrichmentCandidate, int) {
	toProcess := make([]duckindex.EnrichmentCandidate, 0, min(len(candidates), limit))
	skipped := 0

	for _, c := range candidates {
		hash := CandidateContentHash(c)
		if !force && b.isCandidateUpToDate(c.QuestionID, hash, requireCluster) {
			skipped++

			continue
		}

		toProcess = append(toProcess, c)
		if len(toProcess) >= limit {
			break
		}
	}

	return toProcess, skipped
}

func (b *BatchTagger) isCandidateUpToDate(questionID, hash string, requireCluster bool) bool {
	existing, ok := b.store.Get(questionID)
	if !ok || existing.ContentHash != hash {
		return false
	}

	return !requireCluster || existing.ClusterID != ""
}

func buildEmptyEnrichResponse(req api.KnowledgeEnrichRequest, mode string, skipped int) api.KnowledgeEnrichResponse {
	kind := NormalizeScopeKind(req.ScopeKind, req.PlanID, req.SpecID, req.MissionID, req.ScoutID)

	return api.KnowledgeEnrichResponse{
		Mode:         mode,
		ScopeKind:    kind,
		ScopeID:      resolveRequestScopeID(kind, req.Project, req.PlanID, req.SpecID, req.MissionID, req.ScoutID),
		PlanID:       strings.TrimSpace(req.PlanID),
		SpecID:       strings.TrimSpace(req.SpecID),
		MissionID:    strings.TrimSpace(req.MissionID),
		ScoutID:      strings.TrimSpace(req.ScoutID),
		SourceFilter: NormalizeSourceFilter(req.SourceFilter),
		Skipped:      skipped,
	}
}

func buildEnrichResponse(req api.KnowledgeEnrichRequest, skipped int, meta enrichRunMeta, produced []api.DecisionEnrichment) api.KnowledgeEnrichResponse {
	edgesAdded := 0
	clusterSet := make(map[string]struct{})
	ids := make([]string, 0, len(produced))

	for _, it := range produced {
		edgesAdded += len(it.Edges)
		if it.ClusterID != "" {
			clusterSet[it.ClusterID] = struct{}{}
		}

		ids = append(ids, it.QuestionID)
	}

	kind := NormalizeScopeKind(req.ScopeKind, req.PlanID, req.SpecID, req.MissionID, req.ScoutID)

	return api.KnowledgeEnrichResponse{
		Mode:            meta.mode,
		ScopeKind:       kind,
		ScopeID:         resolveRequestScopeID(kind, req.Project, req.PlanID, req.SpecID, req.MissionID, req.ScoutID),
		PlanID:          strings.TrimSpace(req.PlanID),
		SpecID:          strings.TrimSpace(req.SpecID),
		MissionID:       strings.TrimSpace(req.MissionID),
		ScoutID:         strings.TrimSpace(req.ScoutID),
		SourceFilter:    NormalizeSourceFilter(req.SourceFilter),
		ProviderID:      meta.providerID,
		Model:           meta.model,
		Processed:       len(produced),
		Skipped:         skipped,
		ClustersCreated: len(clusterSet),
		EdgesAdded:      edgesAdded,
		FallbackUsed:    meta.fallbackUsed,
		FallbackReason:  meta.fallbackReason,
		EnrichedIDs:     ids,
	}
}

func resolveRequestScopeID(kind, project, planID, specID, missionID, scoutID string) string {
	switch kind {
	case ScopePlan:
		return strings.TrimSpace(planID)
	case ScopeSpec:
		return strings.TrimSpace(specID)
	case ScopeMission:
		return strings.TrimSpace(missionID)
	case ScopeScout:
		return strings.TrimSpace(scoutID)
	default:
		return strings.TrimSpace(project)
	}
}

func normalizeEnrichMode(raw string) string {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return enrichModeAuto
	}

	return mode
}

func resolveBatchSize(requested int, perSpec bool) int {
	if requested > 0 && requested <= 25 {
		return requested
	}

	if perSpec {
		// Per-spec graphs usually have 5-20 decisions; send together so the
		// cheapest LLM sees the whole spec at once for coherent clustering.
		return 18
	}

	return 8
}

func resolveEnrichLimit(requested int) int {
	if requested > 0 && requested <= 200 {
		return requested
	}

	return 60
}

func defaultBusinessSummary(c duckindex.EnrichmentCandidate) string {
	choice := strings.TrimSpace(c.AnswerLabel)
	if choice == "" {
		choice = strings.TrimSpace(c.AnswerWords)
	}

	if choice == "" {
		return clipStr(c.Title, 200)
	}

	if c.AnswerChoice != "" && !strings.HasPrefix(choice, c.AnswerChoice) {
		return fmt.Sprintf("%s → [%s] %s", clipStr(c.Title, 140), c.AnswerChoice, clipStr(choice, 180))
	}

	return fmt.Sprintf("%s → %s", clipStr(c.Title, 140), clipStr(choice, 200))
}

func clipStr(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= maxLen {
		return s
	}

	return strings.TrimSpace(s[:maxLen-1]) + "…"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}

	return ""
}
