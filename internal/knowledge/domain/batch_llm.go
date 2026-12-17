package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

type llmClusterItem struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Summary string `json:"summary"`
}

type llmEnrichItem struct {
	QuestionID      string                  `json:"question_id"`
	ClusterID       string                  `json:"cluster_id"`
	ClusterLabel    string                  `json:"cluster_label"`
	ClusterSummary  string                  `json:"cluster_summary"`
	Domain          string                  `json:"domain"`
	Impact          string                  `json:"impact"`
	DecisionKind    string                  `json:"decision_kind"`
	Components      []string                `json:"components"`
	TopicTags       []string                `json:"topic_tags"`
	BusinessSummary string                  `json:"business_summary"`
	Edges           []api.DecisionEdgeInput `json:"edges"`
}

func (b *BatchTagger) enrichWithLLM(
	ctx context.Context,
	toProcess []duckindex.EnrichmentCandidate,
	allCandidates []duckindex.EnrichmentCandidate,
	knownComponents []string,
	req api.KnowledgeEnrichRequest,
	specCtx *SpecContext,
	batchSize int,
) ([]api.DecisionEnrichment, string, string, error) {
	systemPrompt := buildBatchTagSystemPrompt(knownComponents, specCtx != nil)
	contextList := buildReferenceContext(allCandidates, 35)

	specBlock := ""
	if specCtx != nil {
		specBlock = specCtx.FormatPromptContext()
	}

	now := b.now().UTC()
	out := make([]api.DecisionEnrichment, 0, len(toProcess))

	var usedProvider, usedModel string

	for start := 0; start < len(toProcess); start += batchSize {
		end := min(start+batchSize, len(toProcess))
		chunk := toProcess[start:end]

		userPrompt := buildBatchTagUserPrompt(chunk, contextList, specBlock)

		raw, prov, mod, err := b.completer.Complete(ctx, req.ProviderID, req.Model, systemPrompt, userPrompt)
		if err != nil {
			return nil, "", "", err
		}

		usedProvider = prov
		usedModel = mod

		clusters, parsed, err := parseLLMEnrichPayload(raw)
		if err != nil {
			return nil, "", "", fmt.Errorf("parse batch JSON: %w", err)
		}

		clusterByID := indexLLMClusters(clusters)
		byID := indexLLMItems(parsed)

		for _, cand := range chunk {
			item, ok := byID[cand.QuestionID]
			if !ok {
				// Fill any omitted candidate heuristically so batch never drops records.
				out = append(out, b.classifyOneHeuristic(cand, allCandidates, knownComponents, specCtx, now))

				continue
			}

			enr := buildLLMEnrichmentRecord(cand, item, clusterByID, req.SpecID, specCtx, usedProvider, usedModel, now)
			out = append(out, NormalizeEnrichment(enr, knownComponents))
		}
	}

	return out, usedProvider, usedModel, nil
}

func indexLLMClusters(clusters []llmClusterItem) map[string]llmClusterItem {
	byID := make(map[string]llmClusterItem, len(clusters))
	for _, cl := range clusters {
		key := NormalizeSlug(cl.ID)
		if key == "" {
			key = NormalizeSlug(cl.Label)
		}

		if key != "" {
			byID[key] = cl
		}
	}

	return byID
}

func indexLLMItems(parsed []llmEnrichItem) map[string]llmEnrichItem {
	byID := make(map[string]llmEnrichItem, len(parsed))
	for _, p := range parsed {
		byID[strings.TrimSpace(p.QuestionID)] = p
	}

	return byID
}

func buildLLMEnrichmentRecord(
	cand duckindex.EnrichmentCandidate,
	item llmEnrichItem,
	clusterByID map[string]llmClusterItem,
	reqSpecID string,
	specCtx *SpecContext,
	usedProvider, usedModel string,
	now time.Time,
) api.DecisionEnrichment {
	specID := firstNonEmpty(cand.SpecID, reqSpecID)
	if specCtx != nil && specID == "" {
		specID = specCtx.SpecID
	}

	clID, clLabel, clSummary := resolveLLMCluster(cand, item, clusterByID, specCtx)

	srcKind := cand.SourceKind
	if srcKind == "" {
		srcKind = "question"
	}

	summary := item.BusinessSummary
	if summary == "" {
		summary = defaultBusinessSummary(cand)
	}

	return api.DecisionEnrichment{
		QuestionID:      cand.QuestionID,
		Project:         cand.Project,
		SpecID:          specID,
		SourceKind:      srcKind,
		SourceTitle:     cand.Title,
		AnswerChoice:    cand.AnswerChoice,
		AnswerLabel:     cand.AnswerLabel,
		AnswerWords:     cand.AnswerWords,
		Status:          cand.Status,
		ContentHash:     CandidateContentHash(cand),
		Domain:          item.Domain,
		Impact:          item.Impact,
		DecisionKind:    item.DecisionKind,
		ClusterID:       clID,
		ClusterLabel:    clLabel,
		ClusterSummary:  clSummary,
		Components:      item.Components,
		TopicTags:       item.TopicTags,
		BusinessSummary: summary,
		Edges:           item.Edges,
		Mode:            "llm",
		ProviderID:      usedProvider,
		Model:           usedModel,
		EnrichedAt:      now,
	}
}

func resolveLLMCluster(
	cand duckindex.EnrichmentCandidate,
	item llmEnrichItem,
	clusterByID map[string]llmClusterItem,
	specCtx *SpecContext,
) (id, label, summary string) {
	id = strings.TrimSpace(item.ClusterID)
	label = strings.TrimSpace(item.ClusterLabel)
	summary = strings.TrimSpace(item.ClusterSummary)

	if meta, found := clusterByID[NormalizeSlug(id)]; found {
		if label == "" {
			label = meta.Label
		}

		if summary == "" {
			summary = meta.Summary
		}
	}

	if id == "" && label == "" {
		return inferHeuristicCluster(cand, item.Domain, item.Components, specCtx)
	}

	return id, label, summary
}

func buildBatchTagSystemPrompt(components []string, perSpec bool) string {
	compHint := "detect short lowercase module names from the text"
	if len(components) > 0 {
		compHint = "prefer these repo components: " + strings.Join(components, ", ")
	}

	scopeLine := "You cluster and classify engineering & product decisions for a DuckPGQ Decision Knowledge Graph and executive Business Report."
	if perSpec {
		scopeLine = "You build a per-spec Decision Knowledge Graph in DuckPGQ: using both the spec description/plan and its decisions, group related decisions into 2-6 coherent thematic clusters, classify each decision on 4 axes, and link causal/semantic edges between decisions."
	}

	return fmt.Sprintf(`%s
Return ONLY valid JSON (no markdown prose outside JSON) with this structure:
{
  "clusters": [
    {"id": "kebab-case-slug", "label": "Short Cluster Name", "summary": "1 crisp sentence explaining what this cluster decides for the spec"}
  ],
  "decisions": [
    {
      "question_id": "exact ID from input",
      "cluster_id": "matching id from clusters",
      "domain": "one of [%s]",
      "impact": "one of [%s]",
      "decision_kind": "one of [%s]",
      "components": ["0-3 component slugs (%s)"],
      "topic_tags": ["0-2 concise lowercase kebab-case topic tags"],
      "business_summary": "1-2 crisp sentences describing the decision and its business/product effect (match input language)",
      "edges": [{"target_id": "other question_id", "relation": "supersedes|depends_on|relates_to|conflicts_with", "weight": 0.8, "reason": "short reason"}]
    }
  ]
}`,
		scopeLine,
		strings.Join(CanonicalDomains, ", "),
		strings.Join(CanonicalImpacts, ", "),
		strings.Join(CanonicalKinds, ", "),
		compHint,
	)
}

func buildReferenceContext(all []duckindex.EnrichmentCandidate, maxItems int) string {
	limit := min(len(all), maxItems)
	lines := make([]string, 0, limit)

	for i := range limit {
		c := all[i]
		lines = append(lines, fmt.Sprintf("- %s | spec=%s | title=%s | answer=%s",
			c.QuestionID, c.SpecID, clipStr(c.Title, 90), clipStr(firstNonEmpty(c.AnswerLabel, c.AnswerWords, c.Status), 70)))
	}

	return strings.Join(lines, "\n")
}

func buildBatchTagUserPrompt(chunk []duckindex.EnrichmentCandidate, referenceContext, specContext string) string {
	type promptDecision struct {
		QuestionID  string   `json:"question_id"`
		Project     string   `json:"project"`
		SpecID      string   `json:"spec_id,omitempty"`
		SourceKind  string   `json:"source_kind,omitempty"`
		Area        string   `json:"area,omitempty"`
		Tags        []string `json:"tags,omitempty"`
		Critical    bool     `json:"critical,omitempty"`
		Title       string   `json:"title"`
		Body        string   `json:"body,omitempty"`
		Status      string   `json:"status"`
		Choice      string   `json:"choice,omitempty"`
		ChoiceLabel string   `json:"choice_label,omitempty"`
		OwnerNote   string   `json:"owner_note,omitempty"`
	}

	items := make([]promptDecision, 0, len(chunk))
	for _, c := range chunk {
		items = append(items, promptDecision{
			QuestionID:  c.QuestionID,
			Project:     c.Project,
			SpecID:      c.SpecID,
			SourceKind:  c.SourceKind,
			Area:        c.Area,
			Tags:        c.Tags,
			Critical:    c.Critical,
			Title:       clipStr(c.Title, 180),
			Body:        clipStr(c.Body, 420),
			Status:      c.Status,
			Choice:      c.AnswerChoice,
			ChoiceLabel: clipStr(c.AnswerLabel, 180),
			OwnerNote:   clipStr(c.AnswerWords, 240),
		})
	}

	rawJSON, _ := json.MarshalIndent(items, "", "  ")

	var sb strings.Builder
	if strings.TrimSpace(specContext) != "" {
		sb.WriteString("Spec context:\n")
		sb.WriteString(specContext)
		sb.WriteString("\n\n")
	}

	sb.WriteString("All decisions in scope (use these exact IDs for edge target_id references):\n")
	sb.WriteString(referenceContext)
	sb.WriteString("\n\nCluster, classify, and link these decisions into JSON:\n")
	sb.WriteString(string(rawJSON))

	return sb.String()
}

func parseLLMEnrichPayload(raw string) ([]llmClusterItem, []llmEnrichItem, error) {
	cleaned := stripMarkdownCodeFence(raw)

	if clusters, items, ok := parseLLMEnrichObject(cleaned); ok {
		return clusters, items, nil
	}

	if items, ok := parseLLMEnrichArray(cleaned); ok {
		return nil, items, nil
	}

	return nil, nil, errors.New("could not extract JSON object or array from model response")
}

func stripMarkdownCodeFence(raw string) string {
	cleaned := strings.TrimSpace(raw)

	idx := strings.Index(cleaned, "```")
	if idx < 0 {
		return cleaned
	}

	rest := cleaned[idx+3:]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:]
	}

	if end := strings.Index(rest, "```"); end >= 0 {
		return strings.TrimSpace(rest[:end])
	}

	return cleaned
}

func parseLLMEnrichObject(cleaned string) ([]llmClusterItem, []llmEnrichItem, bool) {
	objStart := strings.IndexByte(cleaned, '{')
	objEnd := strings.LastIndexByte(cleaned, '}')

	if objStart < 0 || objEnd <= objStart {
		return nil, nil, false
	}

	var wrapper struct {
		Clusters  []llmClusterItem `json:"clusters"`
		Decisions []llmEnrichItem  `json:"decisions"`
		Items     []llmEnrichItem  `json:"items"`
	}

	if err := json.Unmarshal([]byte(cleaned[objStart:objEnd+1]), &wrapper); err != nil {
		return nil, nil, false
	}

	if len(wrapper.Decisions) > 0 {
		return wrapper.Clusters, wrapper.Decisions, true
	}

	if len(wrapper.Items) > 0 {
		return wrapper.Clusters, wrapper.Items, true
	}

	return nil, nil, false
}

func parseLLMEnrichArray(cleaned string) ([]llmEnrichItem, bool) {
	arrStart := strings.IndexByte(cleaned, '[')
	arrEnd := strings.LastIndexByte(cleaned, ']')

	if arrStart < 0 || arrEnd <= arrStart {
		return nil, false
	}

	var items []llmEnrichItem
	if err := json.Unmarshal([]byte(cleaned[arrStart:arrEnd+1]), &items); err != nil {
		return nil, false
	}

	return items, true
}
