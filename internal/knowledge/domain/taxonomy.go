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

// Canonical 4-axis group tag taxonomy (owner decision Q2 in decision-graph-r1).
var (
	CanonicalDomains   = []string{"architecture", "ux", "data", "security", "ops", "workflow", "business"}
	CanonicalImpacts   = []string{"strategic", "tactical", "local"}
	CanonicalKinds     = []string{"tradeoff", "scope", "invariant", "ux-flow", "cost"}
	CanonicalRelations = []string{"supersedes", "depends_on", "relates_to", "conflicts_with"}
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
	e.Domain = normalizeEnum(e.Domain, CanonicalDomains, "architecture")
	e.Impact = normalizeEnum(e.Impact, CanonicalImpacts, "tactical")
	e.DecisionKind = normalizeEnum(e.DecisionKind, CanonicalKinds, "tradeoff")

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

func normalizeEnum(raw string, allowed []string, fallback string) string {
	s := NormalizeSlug(raw)
	if slices.Contains(allowed, s) {
		return s
	}

	switch s {
	case "ui", "frontend", "design", "interface":
		if slices.Contains(allowed, "ux") {
			return "ux"
		}
	case "db", "duckdb", "graph", "storage", "analytics", "reporting":
		if slices.Contains(allowed, "data") {
			return "data"
		}
	case "auth", "privacy", "csp", "sandbox":
		if slices.Contains(allowed, "security") {
			return "security"
		}
	case "ci", "deploy", "infra", "cli", "build":
		if slices.Contains(allowed, "ops") {
			return "ops"
		}
	case "product", "strategy", "pricing", "report":
		if slices.Contains(allowed, "business") {
			return "business"
		}
	case "process", "spec", "kanban", "session":
		if slices.Contains(allowed, "workflow") {
			return "workflow"
		}
	case "high", "critical", "major":
		if slices.Contains(allowed, "strategic") {
			return "strategic"
		}
	case "medium", "normal":
		if slices.Contains(allowed, "tactical") {
			return "tactical"
		}
	case "low", "minor", "cosmetic":
		if slices.Contains(allowed, "local") {
			return "local"
		}
	case "decision", "architecture":
		if slices.Contains(allowed, "tradeoff") {
			return "tradeoff"
		}
	case "ux", "flow":
		if slices.Contains(allowed, "ux-flow") {
			return "ux-flow"
		}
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

		rel := normalizeEnum(e.Relation, CanonicalRelations, "relates_to")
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
		entries, err := os.ReadDir(filepath.Join(repoPath, parent))
		if err != nil {
			continue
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

	// Selected top-level modules
	for _, top := range []string{"contracts", "worker", "scout-lab", "e2e", "docs"} {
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
