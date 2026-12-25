// Package domain implements AgentInk's isolated Knowledge Base bounded context:
// 4-axis group tag taxonomy, durable decision-graph store, cheap-model batch
// tagging, and Business Report generation with before/after Mermaid architecture.
package domain

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Canonical domain, impact and relation values that the code branches on.
const (
	domainArchitecture = "architecture"
	domainUX           = "ux"
	domainData         = "data"
	domainSecurity     = "security"
	domainOps          = "ops"
	domainWorkflow     = "workflow"
	domainBusiness     = "business"

	impactStrategic = "strategic"
	impactTactical  = "tactical"
	impactLocal     = "local"

	kindTradeoff = "tradeoff"
	kindUXFlow   = "ux-flow"

	relationDependsOn = "depends_on"
	relationRelatesTo = "relates_to"
)

// Enrichment modes recorded on a run and accepted in a request.
const (
	enrichModeAuto      = "auto"
	enrichModeHeuristic = "heuristic"
	enrichModeLLM       = "llm"
)

// componentContracts is the top-level contracts module of the repository.
const componentContracts = "contracts"

// componentSandboxes is the sandbox catalog and its templates (INK-50), where
// the Scout lab now lives.
const componentSandboxes = "sandboxes"

// Canonical 4-axis group tag taxonomy (owner decision Q2 in decision-graph-r1).
var (
	CanonicalDomains   = []string{domainArchitecture, domainUX, domainData, domainSecurity, domainOps, domainWorkflow, domainBusiness}
	CanonicalImpacts   = []string{impactStrategic, impactTactical, impactLocal}
	CanonicalKinds     = []string{kindTradeoff, "scope", "invariant", kindUXFlow, "cost"}
	CanonicalRelations = []string{"supersedes", relationDependsOn, relationRelatesTo, "conflicts_with"}
)

const maxTopicTags = 2

var slugBadCharsRe = regexp.MustCompile(`[^a-z0-9-]+`)

// DefaultTaxonomy returns the canonical 4-axis taxonomy paired with discovered
// repository components.
func DefaultTaxonomy(components []string) api.TaxonomyDefinition {
	comps := make([]string, 0, len(components))
	seen := make(map[string]struct{}, len(components))

	for _, c := range components {
		s := NormalizeSlug(c)
		if s == "" {
			continue
		}

		if _, ok := seen[s]; ok {
			continue
		}

		seen[s] = struct{}{}
		comps = append(comps, s)
	}

	sort.Strings(comps)

	return api.TaxonomyDefinition{
		Domains:    append([]string(nil), CanonicalDomains...),
		Impacts:    append([]string(nil), CanonicalImpacts...),
		Kinds:      append([]string(nil), CanonicalKinds...),
		Relations:  append([]string(nil), CanonicalRelations...),
		MaxTopics:  maxTopicTags,
		Components: comps,
	}
}

// NormalizeSlug lowercases and converts arbitrary labels into clean kebab-case slugs.
func NormalizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.NewReplacer(
		"ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n",
		"ó", "o", "ś", "s", "ź", "z", "ż", "z",
		"_", "-", "/", "-", " ", "-",
	).Replace(s)
	s = slugBadCharsRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")

	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}

	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}

	return s
}

// NormalizeEnrichment coerces any model or heuristic enrichment into the
// canonical 4-axis taxonomy and generates canonical GroupTags.
func NormalizeEnrichment(e api.DecisionEnrichment, knownComponents []string) api.DecisionEnrichment {
	e.Domain = normalizeEnum(e.Domain, CanonicalDomains, domainArchitecture)
	e.Impact = normalizeEnum(e.Impact, CanonicalImpacts, impactTactical)
	e.DecisionKind = normalizeEnum(e.DecisionKind, CanonicalKinds, kindTradeoff)

	knownSet := make(map[string]struct{}, len(knownComponents))
	for _, c := range knownComponents {
		if s := NormalizeSlug(c); s != "" {
			knownSet[s] = struct{}{}
		}
	}

	e.Components = sanitizeComponents(e.Components, knownSet)
	e.TopicTags = sanitizeTopics(e.TopicTags, e.Domain, e.Components)
	e.GroupTags = buildGroupTags(e.Domain, e.Impact, e.DecisionKind, e.Components, e.TopicTags)
	e.Edges = sanitizeEdges(e.QuestionID, e.Edges)
	e.BusinessSummary = strings.TrimSpace(e.BusinessSummary)

	if len(e.BusinessSummary) > 400 {
		e.BusinessSummary = strings.TrimSpace(e.BusinessSummary[:397]) + "..."
	}

	clusterPrefix := resolveEnrichmentClusterPrefix(e)
	e.ClusterID, e.ClusterLabel, e.ClusterSummary = normalizeCluster(clusterPrefix, e.ClusterID, e.ClusterLabel, e.ClusterSummary, e.Domain)

	return e
}

func resolveEnrichmentClusterPrefix(e api.DecisionEnrichment) string {
	if e.SourceKind == sourceKindScoutDoc || e.ScoutID != "" {
		if tok := shortScopeToken(e.ScoutID); tok != "" {
			return "s-" + tok
		}
	}

	if e.SourceKind == sourceKindMissionLog || (e.SpecID == "" && e.MissionID != "") {
		if tok := shortScopeToken(e.MissionID); tok != "" {
			return "m-" + tok
		}
	}

	if specSlug := NormalizeSlug(e.SpecID); specSlug != "" {
		return specSlug
	}

	if planSlug := NormalizeSlug(e.PlanID); planSlug != "" {
		return "p-" + planSlug
	}

	return ""
}

func normalizeCluster(scopePrefix, rawID, rawLabel, rawSummary, domain string) (id, label, summary string) {
	slug := NormalizeSlug(rawID)
	label = strings.TrimSpace(rawLabel)
	summary = strings.TrimSpace(rawSummary)

	if slug == "" && label != "" {
		slug = NormalizeSlug(label)
	}

	if slug == "" {
		return "", "", ""
	}

	prefixSlug := NormalizeSlug(scopePrefix)
	if prefixSlug != "" && !strings.HasPrefix(slug, prefixSlug+"-") {
		slug = prefixSlug + "-" + slug
		if len(slug) > 48 {
			slug = strings.TrimRight(slug[:48], "-")
		}
	}

	if label == "" {
		label = strings.ReplaceAll(strings.TrimPrefix(slug, prefixSlug+"-"), "-", " ")
		if label == "" {
			label = domain
		}
	}

	if len(label) > 80 {
		label = strings.TrimSpace(label[:77]) + "..."
	}

	if len(summary) > 260 {
		summary = strings.TrimSpace(summary[:257]) + "..."
	}

	return slug, label, summary
}

// enumAliases maps loose model vocabulary to the canonical value it stands for.
// An alias only applies when its canonical value is in the allowed set.
var enumAliases = map[string]string{
	"ui": domainUX, "frontend": domainUX, "design": domainUX, "interface": domainUX,
	"db": domainData, "duckdb": domainData, "graph": domainData, "storage": domainData, "analytics": domainData, "reporting": domainData,
	"auth": domainSecurity, "privacy": domainSecurity, "csp": domainSecurity, "sandbox": domainSecurity,
	"ci": domainOps, "deploy": domainOps, "infra": domainOps, "cli": domainOps, "build": domainOps,
	"product": domainBusiness, "strategy": domainBusiness, "pricing": domainBusiness, "report": domainBusiness,
	"process": domainWorkflow, "spec": domainWorkflow, "kanban": domainWorkflow, "session": domainWorkflow,
	"high": impactStrategic, "critical": impactStrategic, "major": impactStrategic,
	"medium": impactTactical, "normal": impactTactical,
	"low": impactLocal, "minor": impactLocal, "cosmetic": impactLocal,
	"decision": kindTradeoff, "architecture": kindTradeoff,
	domainUX: kindUXFlow, "flow": kindUXFlow,
}

func normalizeEnum(raw string, allowed []string, fallback string) string {
	s := NormalizeSlug(raw)
	if slices.Contains(allowed, s) {
		return s
	}

	if target, ok := enumAliases[s]; ok && slices.Contains(allowed, target) {
		return target
	}

	return fallback
}

func sanitizeComponents(raw []string, known map[string]struct{}) []string {
	out := make([]string, 0, min(len(raw), 4))
	seen := make(map[string]struct{}, len(raw))

	for _, c := range raw {
		s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(c)), "component:")

		s = NormalizeSlug(s)
		if s == "" {
			continue
		}

		// If known components exist, prefer exact or suffix matches, still allowing clean custom slugs up to 4.
		if len(known) > 0 {
			if _, ok := known[s]; !ok {
				for k := range known {
					if strings.HasSuffix(k, "-"+s) || strings.HasPrefix(k, s+"-") {
						s = k

						break
					}
				}
			}
		}

		if _, ok := seen[s]; ok {
			continue
		}

		seen[s] = struct{}{}
		out = append(out, s)

		if len(out) >= 4 {
			break
		}
	}

	sort.Strings(out)

	return out
}

func sanitizeTopics(raw []string, domain string, components []string) []string {
	out := make([]string, 0, maxTopicTags)
	seen := map[string]struct{}{domain: {}}

	for _, c := range components {
		seen[c] = struct{}{}
	}

	for _, t := range raw {
		s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(t)), "topic:")

		s = NormalizeSlug(s)
		if s == "" || len(s) < 2 {
			continue
		}

		if _, dup := seen[s]; dup {
			continue
		}

		seen[s] = struct{}{}
		out = append(out, s)

		if len(out) >= maxTopicTags {
			break
		}
	}

	return out
}

func buildGroupTags(domain, impact, kind string, components, topics []string) []string {
	tags := make([]string, 0, 3+len(components)+len(topics))
	tags = append(tags,
		"domain:"+domain,
		"impact:"+impact,
		"kind:"+kind,
	)

	for _, c := range components {
		tags = append(tags, "component:"+c)
	}

	for _, t := range topics {
		tags = append(tags, "topic:"+t)
	}

	return tags
}

func sanitizeEdges(selfID string, edges []api.DecisionEdgeInput) []api.DecisionEdgeInput {
	out := make([]api.DecisionEdgeInput, 0, min(len(edges), 8))
	seen := make(map[string]struct{}, len(edges))

	for _, e := range edges {
		dst := strings.TrimSpace(e.TargetID)
		if dst == "" || dst == selfID {
			continue
		}

		rel := normalizeEnum(e.Relation, CanonicalRelations, relationRelatesTo)

		key := rel + ":" + dst
		if _, dup := seen[key]; dup {
			continue
		}

		seen[key] = struct{}{}

		w := e.Weight
		if w <= 0 || w > 1 {
			w = 0.8
		}

		reason := strings.TrimSpace(e.Reason)
		if len(reason) > 200 {
			reason = strings.TrimSpace(reason[:197]) + "..."
		}

		out = append(out, api.DecisionEdgeInput{
			TargetID: dst,
			Relation: rel,
			Weight:   w,
			Reason:   reason,
		})

		if len(out) >= 8 {
			break
		}
	}

	return out
}

// DiscoverRepoComponents inspects a repository directory to build a compact list
// of canonical module/component names (e.g. inbox, agents, duckindex, web, knowledge).
func DiscoverRepoComponents(repoPath string) []string {
	if strings.TrimSpace(repoPath) == "" {
		return nil
	}

	seen := make(map[string]struct{})
	add := func(name string) {
		if s := NormalizeSlug(name); s != "" && !strings.HasPrefix(s, ".") {
			seen[s] = struct{}{}
		}
	}

	// Go bounded contexts under internal/* and platform/*
	for _, parent := range []string{"internal", filepath.Join("internal", "platform"), "cmd", "packages", "apps", "services"} {
		addChildDirComponents(filepath.Join(repoPath, parent), add)
	}

	// Selected top-level modules
	for _, top := range []string{componentContracts, "worker", componentSandboxes, "e2e", "docs"} {
		if info, err := os.Stat(filepath.Join(repoPath, top)); err == nil && info.IsDir() {
			add(top)
		}
	}

	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}

// addChildDirComponents registers every sub-directory of dir as a component,
// except the grouping directories and hidden ones.
func addChildDirComponents(dir string, add func(string)) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}

		name := ent.Name()
		if name == "platform" || name == "arch" || strings.HasPrefix(name, ".") {
			continue
		}

		add(name)
	}
}
