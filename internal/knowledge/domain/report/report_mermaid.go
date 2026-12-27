package report

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// appModule is the composition root every architecture flow passes through.
const appModule = "internal/app"

var mermaidIDBadRe = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

func buildArchitectureMermaid(stageTitle string, modules, added, modified []string) string {
	var sb strings.Builder

	sb.WriteString("flowchart LR\n")

	if len(modules) == 0 {
		fmt.Fprintf(&sb, "  empty[\"%s — brak wykrytych modułów\"]\n", escapeMermaidLabel(stageTitle))

		return sb.String()
	}

	addedSet := toSet(added)
	modSet := toSet(modified)

	surfaces, contexts, platform := partitionArchitectureLayers(modules)

	writeLayer := func(subID, title string, list []string) {
		if len(list) == 0 {
			return
		}

		fmt.Fprintf(&sb, "  subgraph %s[\"%s\"]\n", subID, escapeMermaidLabel(title))

		for _, m := range list {
			id := mermaidNodeID(m)
			label := shortModuleLabel(m)

			cls := ""
			if _, ok := addedSet[m]; ok {
				cls = ":::added"
				label += " (+new)"
			} else if _, ok := modSet[m]; ok {
				cls = ":::changed"
				label += " (~mod)"
			}

			fmt.Fprintf(&sb, "    %s[\"%s\"]%s\n", id, escapeMermaidLabel(label), cls)
		}

		sb.WriteString("  end\n")
	}

	writeLayer("surfaces", "Surfaces & CLI", surfaces)
	writeLayer("contexts", "Domain Contexts", contexts)
	writeLayer("platform", "Data & Platform", platform)

	writeArchitectureFlows(&sb, toSet(modules))

	return sb.String()
}

func writeArchitectureFlows(sb *strings.Builder, allSet map[string]struct{}) {
	flows := [][3]string{
		{"cmd/agentink-cli", appModule, "Unix API"},
		{"internal/web", appModule, "HTTP + SSE"},
		{appModule, "internal/inbox", "questions"},
		{appModule, "internal/agents", "missions"},
		{appModule, "internal/specflow", "specs"},
		{appModule, "internal/steward", "AI chat"},
		{appModule, "internal/knowledge", "graph & report"},
		{appModule, "internal/scout", "research"},
		{"internal/knowledge", "platform/duckindex", "DuckPGQ"},
		{"internal/inbox", "platform/eventlog", "events.jsonl"},
		{"internal/agents", "platform/activitylog", "activity.jsonl"},
		{"platform/eventlog", "platform/duckindex", "projection"},
	}

	for _, f := range flows {
		if _, ok1 := allSet[f[0]]; !ok1 {
			continue
		}

		if _, ok2 := allSet[f[1]]; !ok2 {
			continue
		}

		fmt.Fprintf(sb, "  %s -->|%s| %s\n", mermaidNodeID(f[0]), escapeMermaidLabel(f[2]), mermaidNodeID(f[1]))
	}
}

func buildArchitectureDeltaMermaid(before, after, added, modified, removed []string) string {
	var sb strings.Builder

	sb.WriteString("flowchart LR\n")
	fmt.Fprintf(&sb, "  before_node[\"Stan przed (Co było)\\n%d modułów\"]\n", len(before))
	fmt.Fprintf(&sb, "  after_node[\"Stan obecny (Co jest)\\n%d modułów\"]\n", len(after))

	if len(added) == 0 && len(modified) == 0 && len(removed) == 0 {
		sb.WriteString("  before_node -->|brak zmian strukturalnych| after_node\n")

		return sb.String()
	}

	for _, m := range added {
		id := "add_" + mermaidNodeID(m)
		fmt.Fprintf(&sb, "  %s[\"+ %s\"]:::added\n", id, escapeMermaidLabel(shortModuleLabel(m)))
		fmt.Fprintf(&sb, "  before_node -->|dodano| %s\n", id)
		fmt.Fprintf(&sb, "  %s --> after_node\n", id)
	}

	for _, m := range modified {
		id := "mod_" + mermaidNodeID(m)
		fmt.Fprintf(&sb, "  %s[\"~ %s\"]:::changed\n", id, escapeMermaidLabel(shortModuleLabel(m)))
		fmt.Fprintf(&sb, "  before_node -->|zmieniono| %s\n", id)
		fmt.Fprintf(&sb, "  %s --> after_node\n", id)
	}

	for _, m := range removed {
		id := "rem_" + mermaidNodeID(m)
		fmt.Fprintf(&sb, "  %s[\"- %s\"]:::removed\n", id, escapeMermaidLabel(shortModuleLabel(m)))
		fmt.Fprintf(&sb, "  before_node -->|usunięto| %s\n", id)
	}

	return sb.String()
}

func buildDecisionGraphMermaid(decisions []api.ReportDecisionItem) string {
	var sb strings.Builder

	sb.WriteString("flowchart LR\n")

	if len(decisions) == 0 {
		sb.WriteString("  no_dec[\"Brak potwierdzonych decyzji w tym zakresie\"]\n")

		return sb.String()
	}

	limit := min(len(decisions), 16)
	seenCluster := make(map[string]struct{})
	seenDom := make(map[string]struct{})
	seenComp := make(map[string]struct{})

	for i := range limit {
		d := decisions[i]
		did := "d_" + mermaidNodeID(d.QuestionID)

		label := kdomain.ClipStr(d.Title, 42)
		if d.Choice != "" {
			label = "[" + d.Choice + "] " + label
		}

		cls := ":::decision"
		if d.Impact == kdomain.ImpactStrategic {
			cls = ":::strategic"
		}

		fmt.Fprintf(&sb, "  %s[\"%s\"]%s\n", did, escapeMermaidLabel(label), cls)

		if d.ClusterID != "" {
			clID := "cl_" + mermaidNodeID(d.ClusterID)
			if _, ok := seenCluster[d.ClusterID]; !ok {
				seenCluster[d.ClusterID] = struct{}{}
				clLabel := kdomain.FirstNonEmpty(d.ClusterLabel, d.ClusterID)
				fmt.Fprintf(&sb, "  %s([\"%s\"]):::tag\n", clID, escapeMermaidLabel(kdomain.ClipStr(clLabel, 32)))
			}

			fmt.Fprintf(&sb, "  %s -->|IN_CLUSTER| %s\n", did, clID)
		} else {
			dom := kdomain.FirstNonEmpty(d.Domain, "general")
			domID := "dom_" + mermaidNodeID(dom)

			if _, ok := seenDom[dom]; !ok {
				seenDom[dom] = struct{}{}
				fmt.Fprintf(&sb, "  %s([\"domain:%s\"]):::tag\n", domID, escapeMermaidLabel(dom))
			}

			fmt.Fprintf(&sb, "  %s -->|HAS_TAG| %s\n", did, domID)
		}

		for j, comp := range d.Components {
			if j >= 2 {
				break
			}

			cid := "comp_" + mermaidNodeID(comp)
			if _, ok := seenComp[comp]; !ok {
				seenComp[comp] = struct{}{}
				fmt.Fprintf(&sb, "  %s{{\"%s\"}}:::component\n", cid, escapeMermaidLabel(comp))
			}

			fmt.Fprintf(&sb, "  %s -->|AFFECTS| %s\n", did, cid)
		}
	}

	return sb.String()
}

func partitionArchitectureLayers(modules []string) (surfaces, contexts, platform []string) {
	for _, m := range modules {
		switch {
		case strings.HasPrefix(m, "cmd/") || m == "internal/web" || m == "worker" || m == kdomain.ComponentSandboxes:
			surfaces = append(surfaces, m)
		case strings.HasPrefix(m, "platform/") || m == kdomain.ComponentContracts:
			platform = append(platform, m)
		default:
			contexts = append(contexts, m)
		}
	}

	// Keep diagrams crisp: show most relevant platform nodes if very many.
	if len(platform) > 8 {
		preferred := []string{"platform/duckindex", "platform/eventlog", "platform/activitylog", "platform/api", "platform/bus", "platform/httpapi", kdomain.ComponentContracts}
		trimmed := make([]string, 0, 8)

		for _, p := range preferred {
			if slices.Contains(platform, p) {
				trimmed = append(trimmed, p)
			}
		}

		if len(trimmed) > 0 {
			platform = trimmed
		}
	}

	return surfaces, contexts, platform
}

func shortModuleLabel(m string) string {
	m = strings.TrimPrefix(m, "internal/")
	m = strings.TrimPrefix(m, "platform/")

	return m
}

func mermaidNodeID(raw string) string {
	s := mermaidIDBadRe.ReplaceAllString(raw, "_")

	s = strings.Trim(s, "_")
	if s == "" {
		return "n"
	}

	if s[0] >= '0' && s[0] <= '9' {
		s = "n_" + s
	}

	if len(s) > 28 {
		s = s[:28]
	}

	return s
}

func escapeMermaidLabel(s string) string {
	return strings.NewReplacer(`"`, `'`, "\n", " ", "\r", " ").Replace(strings.TrimSpace(s))
}

func toSet(list []string) map[string]struct{} {
	m := make(map[string]struct{}, len(list))
	for _, s := range list {
		m[s] = struct{}{}
	}

	return m
}
