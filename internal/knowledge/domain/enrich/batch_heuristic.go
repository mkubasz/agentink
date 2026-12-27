package enrich

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/knowledge/domain/scope"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// --- Zero-LLM deterministic heuristic classifier & clusterer ---

var tokenSplitRe = regexp.MustCompile(`[^a-z0-9]+`)

func (b *BatchTagger) enrichHeuristic(
	toProcess []duckindex.EnrichmentCandidate,
	all []duckindex.EnrichmentCandidate,
	knownComponents []string,
	scopeCtx *scope.Context,
) []api.DecisionEnrichment {
	now := b.now().UTC()
	out := make([]api.DecisionEnrichment, 0, len(toProcess))

	for _, c := range toProcess {
		out = append(out, b.classifyOneHeuristic(c, all, knownComponents, scopeCtx, now))
	}

	return out
}

func (b *BatchTagger) classifyOneHeuristic(
	c duckindex.EnrichmentCandidate,
	all []duckindex.EnrichmentCandidate,
	knownComponents []string,
	scopeCtx *scope.Context,
	now time.Time,
) api.DecisionEnrichment {
	hay := strings.ToLower(strings.Join([]string{
		c.Title, c.Body, c.Area, strings.Join(c.Tags, " "), c.AnswerLabel, c.AnswerWords,
	}, " "))

	domain := InferDomain(hay, c.Area)
	impact := InferImpact(hay, c)
	kind := InferDecisionKind(hay, c.Kind)
	comps := inferComponents(hay, knownComponents)
	topics := inferTopics(c, domain, comps)
	edges := inferEdges(c, all, comps)
	clID, clLabel, clSummary := inferHeuristicCluster(c, domain, comps, scopeCtx)

	planID := c.PlanID
	specID := c.SpecID
	missionID := c.MissionID
	scoutID := c.ScoutID

	if scopeCtx != nil {
		if planID == "" {
			planID = scopeCtx.PlanID
		}

		if specID == "" && scopeCtx.Kind == scope.ScopeSpec {
			specID = scopeCtx.SpecID
		}

		if missionID == "" && scopeCtx.Kind == scope.ScopeMission {
			missionID = scopeCtx.MissionID
		}

		if scoutID == "" && scopeCtx.Kind == scope.ScopeScout {
			scoutID = scopeCtx.ScoutID
		}
	}

	srcKind := c.SourceKind
	if srcKind == "" {
		srcKind = "question"
	}

	return kdomain.NormalizeEnrichment(api.DecisionEnrichment{
		QuestionID:      c.QuestionID,
		Project:         c.Project,
		PlanID:          planID,
		SpecID:          specID,
		MissionID:       missionID,
		ScoutID:         scoutID,
		SourceKind:      srcKind,
		SourceTitle:     c.Title,
		AnswerChoice:    c.AnswerChoice,
		AnswerLabel:     c.AnswerLabel,
		AnswerWords:     c.AnswerWords,
		Status:          c.Status,
		ContentHash:     CandidateContentHash(c),
		Domain:          domain,
		Impact:          impact,
		DecisionKind:    kind,
		ClusterID:       clID,
		ClusterLabel:    clLabel,
		ClusterSummary:  clSummary,
		Components:      comps,
		TopicTags:       topics,
		BusinessSummary: DefaultBusinessSummary(c),
		Edges:           edges,
		Mode:            kdomain.EnrichModeHeuristic,
		Model:           "deterministic-v1",
		EnrichedAt:      now,
	}, knownComponents)
}

func inferHeuristicCluster(c duckindex.EnrichmentCandidate, domain string, comps []string, scopeCtx *scope.Context) (id, label, summary string) {
	domainTitles := map[string]struct{ slug, title, summary string }{
		kdomain.DomainArchitecture: {"core-architecture", "Architecture & Boundaries", "Core structural, module, and contract decisions."},
		kdomain.DomainData:         {"data-and-storage", "Data, Index & Graph", "Storage, event log, DuckDB/DuckPGQ, and indexing choices."},
		kdomain.DomainUX:           {"ux-and-interface", "UX & Interface Flow", "User-facing panel, visualization, and interaction choices."},
		kdomain.DomainSecurity:     {"security-and-trust", "Security & Trust Model", "Authentication, sandboxing, licensing, and safety guardrails."},
		kdomain.DomainWorkflow:     {"workflow-and-specs", "Spec & Agent Workflow", "Spec lifecycle, clarify loops, and mission orchestration."},
		kdomain.DomainOps:          {"ops-and-tooling", "CLI, Build & Runtime", "Daemon operations, CLI ergonomics, testing, and delivery gates."},
		kdomain.DomainBusiness:     {"business-and-scope", "Business Scope & Reporting", "Product scope, priorities, cost, and reporting decisions."},
	}

	meta, ok := domainTitles[domain]
	if !ok {
		meta = domainTitles[kdomain.DomainArchitecture]
	}

	_ = comps

	if scopeCtx != nil {
		switch scopeCtx.Kind {
		case scope.ScopeMission:
			return meta.slug, "Mission: " + meta.title, meta.summary
		case scope.ScopeScout:
			return meta.slug, "Scout: " + meta.title, meta.summary
		case scope.ScopePlan:
			if scopeCtx.PlanID != "" {
				return meta.slug, fmt.Sprintf("Plan %s: %s", scopeCtx.PlanID, meta.title), meta.summary
			}
		}
	}

	specPrefix := kdomain.FirstNonEmpty(c.SpecID)
	if specPrefix == "" && scopeCtx != nil && scopeCtx.Kind == scope.ScopeSpec {
		specPrefix = scopeCtx.SpecID
	}

	if specPrefix != "" {
		return meta.slug, fmt.Sprintf("%s: %s", specPrefix, meta.title), meta.summary
	}

	return meta.slug, meta.title, meta.summary
}

// InferDomain guesses the taxonomy domain from text and a spec area.
func InferDomain(hay, area string) string {
	switch kdomain.NormalizeSlug(area) {
	case kdomain.DomainSecurity:
		return kdomain.DomainSecurity
	case kdomain.DomainUX, "ui", "design", "frontend":
		return kdomain.DomainUX
	case kdomain.DomainData, "db", "duckdb", "analytics":
		return kdomain.DomainData
	case kdomain.DomainOps, "infra", "cli":
		return kdomain.DomainOps
	case kdomain.DomainWorkflow, "spec", "kanban":
		return kdomain.DomainWorkflow
	case kdomain.DomainBusiness, "reporting", "product":
		return kdomain.DomainBusiness
	case kdomain.DomainArchitecture:
		return kdomain.DomainArchitecture
	}

	scores := map[string]int{
		kdomain.DomainSecurity:     countHits(hay, "security", "csp", "auth", "token", "sandbox", "permission", "secret", "redact", "loopback"),
		kdomain.DomainData:         countHits(hay, "duckdb", "duckpgq", "graph", "sql", "schema", "index", "jsonl", "eventlog", "analytics", "query", "graf", "baza"),
		kdomain.DomainUX:           countHits(hay, "ui", "ux", "panel", "dialog", "button", "tab", "theme", "css", "widok", "ekran", "klik", "szukania", "markdown", "mermaid"),
		kdomain.DomainBusiness:     countHits(hay, "raport", "report", "biznes", "business", "cost", "koszt", "scope", "zakres", "priorytet", "roadmap", "kpi", "executive"),
		kdomain.DomainWorkflow:     countHits(hay, "spec", "kanban", "mission", "misje", "sesji", "session", "round", "clarify", "inbox", "workflow", "qa", "gate"),
		kdomain.DomainOps:          countHits(hay, "cli", "build", "deploy", "docker", "just", "lint", "test", "ci", "daemon", "agentinkd", "rex"),
		kdomain.DomainArchitecture: countHits(hay, "architecture", "architekt", "module", "modul", "context", "adr", "slice", "interface", "provider", "api", "bounded"),
	}

	best := kdomain.DomainArchitecture
	bestScore := 0

	for _, d := range kdomain.CanonicalDomains {
		if scores[d] > bestScore {
			bestScore = scores[d]
			best = d
		}
	}

	return best
}

// InferImpact guesses the decision impact from text and the candidate.
func InferImpact(hay string, c duckindex.EnrichmentCandidate) string {
	if c.Critical || countHits(hay, "adr", "architecture", "architekt", "modul", "module", "taxonomy", "taksonomia", "duckpgq", "raport biznesowy", "schema", "contract", "security") >= 2 {
		return kdomain.ImpactStrategic
	}

	if countHits(hay, "cosmetic", "typo", "color", "label", "spacing", "padding") >= 2 {
		return kdomain.ImpactLocal
	}

	return kdomain.ImpactTactical
}

// InferDecisionKind guesses the decision kind from text and a raw kind.
func InferDecisionKind(hay, rawKind string) string {
	if countHits(hay, "cost", "koszt", "tani", "cheap", "budget", "token", "haiku", "flash-lite") >= 1 {
		return "cost"
	}

	if countHits(hay, "never", "must", "always", "invariant", "csp", "security", "zawsze", "nigdy", "regula") >= 2 {
		return "invariant"
	}

	if countHits(hay, "zakres", "scope", "kolejnosc", "order", "mvp", "phase", "etap") >= 1 {
		return "scope"
	}

	if countHits(hay, "widok", "ekran", "dialog", "ui", "ux", "wchodze", "klik", "szukania", "panel") >= 2 {
		return kdomain.KindUXFlow
	}

	if rawKind == "stamp" {
		return "invariant"
	}

	return kdomain.KindTradeoff
}

func inferComponents(hay string, known []string) []string {
	found := make([]string, 0, 4)

	for _, comp := range known {
		slug := kdomain.NormalizeSlug(comp)
		if len(slug) < 2 {
			continue
		}

		if strings.Contains(hay, slug) {
			found = append(found, slug)
		}
	}

	// Extra keyword-to-component aliases for AgentInk.
	aliases := map[string][]string{
		"duckindex": {"duckdb", "duckpgq", "hub.duckdb", "fts", "bm25"},
		"knowledge": {"graf wiedzy", "decision-graph", "knowledge base", "raport biznesowy", "tagi grupowe"},
		"steward":   {"zarzadca", "zarządca", "steward", "aiprovider", "openrouter"},
		"inbox":     {"inbox", "inkbox", "clarify", "pytania"},
		"agents":    {"misje", "mission", "rex", "sesji", "session"},
		"web":       {"panel web", "mermaid", "browser", "przeglad"},
	}

	for comp, keys := range aliases {
		if len(known) > 0 && !containsSlug(known, comp) && comp != "knowledge" {
			continue
		}

		for _, k := range keys {
			if strings.Contains(hay, k) {
				found = append(found, comp)

				break
			}
		}
	}

	return found
}

func containsSlug(list []string, target string) bool {
	for _, s := range list {
		if kdomain.NormalizeSlug(s) == target {
			return true
		}
	}

	return false
}

func inferTopics(c duckindex.EnrichmentCandidate, domain string, comps []string) []string {
	out := make([]string, 0, kdomain.MaxTopicTags)

	for _, t := range c.Tags {
		s := kdomain.NormalizeSlug(t)
		if s == "" || s == domain || containsSlug(comps, s) {
			continue
		}

		out = append(out, s)
		if len(out) >= kdomain.MaxTopicTags {
			break
		}
	}

	return out
}

type scoredEdge struct {
	id     string
	rel    string
	weight float64
	reason string
}

// scopeLink is one shared-scope relation between two candidates that makes
// them related; the first link both candidates share wins.
type scopeLink struct {
	selfID, otherID string
	rel             string
	weight          float64
	reasonPrefix    string
	shortenInReason bool
}

func directScopeEdge(c, other duckindex.EnrichmentCandidate) (scoredEdge, bool) {
	if c.QuestionID <= other.QuestionID {
		return scoredEdge{}, false
	}

	links := [...]scopeLink{
		{c.RoundID, other.RoundID, kdomain.RelationRelatesTo, 0.9, "same clarify round ", false},
		{c.ScoutID, other.ScoutID, kdomain.RelationRelatesTo, 0.88, "same scout expedition ", true},
		{c.MissionID, other.MissionID, kdomain.RelationDependsOn, 0.86, "same mission ", true},
		{c.SpecID, other.SpecID, kdomain.RelationDependsOn, 0.85, "same spec ", false},
	}

	for _, l := range links {
		if l.selfID == "" || l.selfID != l.otherID {
			continue
		}

		reasonID := l.selfID
		if l.shortenInReason {
			reasonID = kdomain.ShortScopeToken(reasonID)
		}

		return scoredEdge{
			id:     other.QuestionID,
			rel:    l.rel,
			weight: l.weight,
			reason: l.reasonPrefix + reasonID,
		}, true
	}

	return scoredEdge{}, false
}

func scoreCandidateEdge(c, other duckindex.EnrichmentCandidate, selfToks map[string]struct{}) (scoredEdge, bool) {
	if other.QuestionID == c.QuestionID || other.Project != c.Project {
		return scoredEdge{}, false
	}

	// Direct same round / same mission / same scout / same spec link.
	if edge, ok := directScopeEdge(c, other); ok {
		return edge, true
	}

	otherToks := tokenSet(other.Title + " " + other.Area + " " + strings.Join(other.Tags, " "))
	sim := jaccard(selfToks, otherToks)

	if sim >= 0.25 {
		return scoredEdge{
			id:     other.QuestionID,
			rel:    kdomain.RelationRelatesTo,
			weight: sim,
			reason: fmt.Sprintf("lexical overlap %.0f%%", sim*100),
		}, true
	}

	return scoredEdge{}, false
}

func inferEdges(c duckindex.EnrichmentCandidate, all []duckindex.EnrichmentCandidate, comps []string) []api.DecisionEdgeInput {
	selfToks := tokenSet(c.Title + " " + c.Area + " " + strings.Join(c.Tags, " "))
	edges := make([]api.DecisionEdgeInput, 0, 4)
	cands := make([]scoredEdge, 0)

	for _, other := range all {
		if sc, ok := scoreCandidateEdge(c, other, selfToks); ok {
			cands = append(cands, sc)
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].weight != cands[j].weight {
			return cands[i].weight > cands[j].weight
		}

		return cands[i].id < cands[j].id
	})

	for _, sc := range cands {
		edges = append(edges, api.DecisionEdgeInput{
			TargetID: sc.id,
			Relation: sc.rel,
			Weight:   sc.weight,
			Reason:   sc.reason,
		})

		if len(edges) >= 3 {
			break
		}
	}

	_ = comps

	return edges
}

func tokenSet(s string) map[string]struct{} {
	s = strings.ToLower(s)
	parts := tokenSplitRe.Split(s, -1)
	out := make(map[string]struct{}, len(parts))

	for _, p := range parts {
		if len(p) >= 3 {
			out[p] = struct{}{}
		}
	}

	return out
}

func jaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}

	inter := 0

	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}

	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}

	return float64(inter) / float64(union)
}

func countHits(hay string, needles ...string) int {
	n := 0

	for _, w := range needles {
		if strings.Contains(hay, w) {
			n++
		}
	}

	return n
}
