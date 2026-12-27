package workspace

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) graph(args []string) error {
	sub := clikit.KeyStatus

	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}

	switch sub {
	case clikit.KeyStatus, clikit.SubShow, "ls":
		return c.graphStatus(rest)
	case "enrich", "tag", "batch":
		return c.graphEnrich(rest)
	case "install", "install-duckpgq":
		return c.graphInstall(rest)
	default:
		return clikit.Usage(fmt.Sprintf("unknown graph subcommand %q (want status, enrich, or install)", sub))
	}
}

func (c *cli) graphStatus(args []string) error {
	fs := flag.NewFlagSet("agentink-cli graph status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	scope := fs.String("scope", "", "graph scope: project|plan|spec|mission|scout")
	planID := fs.String("plan-id", "", "filter by base plan ID")
	specID := fs.String("spec-id", "", "filter by spec ID (e.g. INK-1)")
	missionID := fs.String("mission-id", "", "filter by mission ID (isolated from spec docs)")
	scoutID := fs.String("scout-id", "", "filter by scout expedition ID (isolated from spec docs)")
	source := fs.String("source", "", "source filter: all|missions|questions|spec_docs|scout")
	domain := fs.String("domain", "", "filter by domain axis")
	impact := fs.String("impact", "", "filter by impact axis")
	component := fs.String("component", "", "filter by component")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("graph status takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.KnowledgeGraph(ctx, map[string]string{
		clikit.KeyProject: *project,
		"scope_kind":      *scope,
		"plan_id":         *planID,
		"spec_id":         *specID,
		"mission_id":      *missionID,
		"scout_id":        *scoutID,
		"source_filter":   *source,
		"domain":          *domain,
		"impact":          *impact,
		"component":       *component,
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "Knowledge Graph (%s) · engine: %s · duckpgq: %v",
			res.Summary.PropertyGraphName, res.Summary.Engine, res.Summary.DuckPGQAvailable)

		if res.Summary.ScopeKind != "" {
			clikit.WriteLinef(&b, " · scope: %s", res.Summary.ScopeKind)

			if res.Summary.ScopeID != "" {
				clikit.WriteLinef(&b, ":%s", res.Summary.ScopeID)
			}
		}

		if res.Summary.SourceFilter != "" {
			clikit.WriteLinef(&b, " · source: %s", res.Summary.SourceFilter)
		}

		b.WriteByte('\n')
		clikit.WriteLinef(&b, "Decisions: %d total (%d enriched, %d pending) · Clusters: %d · Nodes: %d · Edges: %d\n",
			res.Summary.TotalDecisions, res.Summary.EnrichedDecisions, res.Summary.PendingDecisions,
			res.Summary.ClusterCount, res.Summary.NodeCount, res.Summary.EdgeCount)

		if len(res.DomainCounts) > 0 {
			parts := make([]string, 0, len(res.DomainCounts))
			for _, d := range res.DomainCounts {
				parts = append(parts, fmt.Sprintf("%s=%d", d.Key, d.Count))
			}

			clikit.WriteLinef(&b, "Domains: %s\n", strings.Join(parts, ", "))
		}

		if len(res.Components) > 0 {
			parts := make([]string, 0, min(len(res.Components), 10))
			for i := range min(len(res.Components), 10) {
				parts = append(parts, fmt.Sprintf("%s=%d", res.Components[i].Key, res.Components[i].Count))
			}

			clikit.WriteLinef(&b, "Components: %s\n", strings.Join(parts, ", "))
		}

		return b.String()
	})
}

func (c *cli) graphEnrich(args []string) error {
	fs := flag.NewFlagSet("agentink-cli graph enrich", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug")
	scope := fs.String("scope", "", "graph scope: project|plan|spec|mission|scout")
	planID := fs.String("plan-id", "", "build graph & clusters for one base plan")
	specID := fs.String("spec-id", "", "build graph & clusters for one spec (e.g. INK-1)")
	missionID := fs.String("mission-id", "", "build mission-only graph & clusters (no spec docs)")
	scoutID := fs.String("scout-id", "", "build scout expedition graph & clusters (no spec docs)")
	source := fs.String("source", "", "source filter: all|missions|questions|spec_docs|scout")
	mode := fs.String("mode", "auto", "classification mode: auto|llm|heuristic")
	provider := fs.String("provider", "", "Steward provider id (empty = active cheapest)")
	model := fs.String("model", "", "optional model override")
	force := fs.Bool("force", false, "re-tag already enriched decisions")
	limit := fs.Int("limit", 60, "max decisions to process")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("graph enrich takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.KnowledgeEnrich(ctx, api.KnowledgeEnrichRequest{
		Project:      *project,
		ScopeKind:    *scope,
		PlanID:       *planID,
		SpecID:       *specID,
		MissionID:    *missionID,
		ScoutID:      *scoutID,
		SourceFilter: *source,
		Mode:         *mode,
		ProviderID:   *provider,
		Model:        *model,
		Force:        *force,
		Limit:        *limit,
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "Enriched %d decision(s), skipped %d, clusters %d, added %d edge(s) [mode=%s",
			res.Processed, res.Skipped, res.ClustersCreated, res.EdgesAdded, res.Mode)

		if res.Model != "" {
			clikit.WriteLinef(&b, ", model=%s", res.Model)
		}

		b.WriteString("]\n")

		if res.FallbackUsed && res.FallbackReason != "" {
			clikit.WriteLinef(&b, "Note: fallback used (%s)\n", res.FallbackReason)
		}

		return b.String()
	})
}

func (c *cli) graphInstall(args []string) error {
	if len(args) != 0 {
		return clikit.Usage("graph install takes no arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.InstallDuckPGQ(ctx)
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		return fmt.Sprintf("DuckPGQ available=%v engine=%s graph=%s\n%s\n",
			res.Available, res.Engine, res.PropertyGraphName, res.Message)
	})
}

func (c *cli) report(args []string) error {
	fs := flag.NewFlagSet("agentink-cli report", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: current workspace)")
	scope := fs.String("scope", "", "report scope: project|plan|spec|mission|scout")
	planID := fs.String("plan-id", "", "scope report to one base plan")
	missionID := fs.String("mission-id", "", "scope report to one mission")
	specID := fs.String("spec-id", "", "scope report to one spec")
	scoutID := fs.String("scout-id", "", "scope report to one scout expedition")
	source := fs.String("source", "", "source filter: all|missions|questions|spec_docs|scout")
	fromRef := fs.String("from-ref", "", "base git ref for Before vs After Mermaid comparison (default HEAD~5)")
	toRef := fs.String("to-ref", "HEAD", "target git ref (default HEAD)")
	since := fs.String("since", "", "optional ISO date filter (YYYY-MM-DD)")
	lang := fs.String("lang", "pl", "report language: pl|en")
	useLLM := fs.Bool("llm", false, "polish executive summary with cheapest configured AI provider")
	provider := fs.String("provider", "", "Steward provider id when --llm is set")
	model := fs.String("model", "", "optional model override when --llm is set")
	save := fs.Bool("save", false, "save report Markdown into docs/reports/")

	if pos, err := clikit.ParseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return clikit.Usage("report takes no positional arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	slug := *project
	if slug == "" && *missionID == "" && *scoutID == "" {
		slug = c.ProjectFromCwd(ctx)
	}

	res, err := c.Client.GenerateBusinessReport(ctx, api.BusinessReportRequest{
		Project:      slug,
		ScopeKind:    *scope,
		PlanID:       *planID,
		MissionID:    *missionID,
		SpecID:       *specID,
		ScoutID:      *scoutID,
		SourceFilter: *source,
		FromRef:      *fromRef,
		ToRef:        *toRef,
		Since:        *since,
		Language:     *lang,
		UseLLM:       *useLLM,
		ProviderID:   *provider,
		Model:        *model,
		SaveToDocs:   *save,
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		if res.SavedPath != "" {
			return fmt.Sprintf("Saved business report to %s\n\n%s", res.SavedPath, res.Markdown)
		}

		return res.Markdown
	})
}
