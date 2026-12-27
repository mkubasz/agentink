package report

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/knowledge/domain/enrich"
	"github.com/mkubasz/agentink/internal/knowledge/domain/scope"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// Inputs supplies repository, spec, mission, plan, scout, and decision
// graph data to BuildBusinessReport without coupling domain to other contexts.
type Inputs struct {
	ProjectSlug   string
	ProjectName   string
	RepoPath      string
	Engine        string
	ScopeContext  *scope.Context
	SpecContext   *scope.SpecContext
	Clusters      []api.KnowledgeCluster
	Specs         []api.SpecSummary
	Mission       *api.MissionView
	Decisions     []api.ReportDecisionItem
	OpenQuestions []api.MissionResumeQuestion
	Now           func() time.Time
}

// BuildBusinessReport synthesizes project changes, Mermaid "co było vs co jest"
// architecture comparisons, and business decisions from the DuckPGQ graph into a
// structured report and exportable Markdown document.
func BuildBusinessReport(
	ctx context.Context,
	req api.BusinessReportRequest,
	in Inputs,
	completer kdomain.Completer,
) (api.BusinessReport, error) {
	nowFn := in.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	now := nowFn().UTC()

	lang := strings.ToLower(strings.TrimSpace(req.Language))
	if lang != "en" {
		lang = "pl"
	}

	fromRef, toRef, err := normalizeGitRefs(req.FromRef, req.ToRef)
	if err != nil {
		return api.BusinessReport{}, err
	}

	scopeKind := scope.NormalizeScopeKind(req.ScopeKind, req.PlanID, req.SpecID, req.MissionID, req.ScoutID)
	scopeID := enrich.ResolveRequestScopeID(scopeKind, in.ProjectSlug, req.PlanID, req.SpecID, req.MissionID, req.ScoutID)
	sourceFilter := scope.NormalizeSourceFilter(req.SourceFilter)

	scopedSpecs := filterSpecsForReportScope(in.Specs, scopeKind, strings.TrimSpace(req.PlanID), strings.TrimSpace(req.SpecID), sourceFilter)
	decisions := mergeReportScopeDecisions(in.Decisions, in.SpecContext, in.ScopeContext, scopeKind, sourceFilter)
	clusters := resolveReportClusters(in.Clusters, decisions, strings.TrimSpace(req.SpecID))

	changes, beforeMods, afterMods := collectProjectChanges(ctx, in.RepoPath, fromRef, toRef, req.Since, scopedSpecs)
	groups := groupDecisionsByDomain(decisions)

	mermaidBefore := buildArchitectureMermaid("Co było", beforeMods, nil, nil)
	mermaidAfter := buildArchitectureMermaid("Co jest", afterMods, changes.AddedModules, changes.ModifiedModules)
	mermaidDelta := buildArchitectureDeltaMermaid(beforeMods, afterMods, changes.AddedModules, changes.ModifiedModules, changes.RemovedModules)
	mermaidGraph := buildDecisionGraphMermaid(decisions)

	scopeLabel := buildScopeLabel(in, req, changes, lang)
	title := buildReportTitle(in, scopeLabel, lang)
	execSummary := buildDeterministicSummary(decisions, in.OpenQuestions, in.SpecContext, in.ScopeContext, changes, groups, clusters, lang)

	author := resolveReportAuthorship(ctx, completer, req, title, execSummary, in.SpecContext, in.ScopeContext, changes, clusters, groups, in.OpenQuestions, lang)

	report := api.BusinessReport{
		ReportID:         buildReportID(in.ProjectSlug, scopeKind, scopeID, sourceFilter, now),
		Title:            title,
		Project:          in.ProjectSlug,
		ScopeKind:        scopeKind,
		ScopeID:          scopeID,
		PlanID:           strings.TrimSpace(req.PlanID),
		SpecID:           strings.TrimSpace(req.SpecID),
		MissionID:        strings.TrimSpace(req.MissionID),
		ScoutID:          strings.TrimSpace(req.ScoutID),
		SourceFilter:     sourceFilter,
		ScopeLabel:       scopeLabel,
		GeneratedAt:      now,
		Language:         lang,
		Engine:           kdomain.FirstNonEmpty(in.Engine, "duckdb-sql-cte"),
		AuthorMode:       author.mode,
		AuthorProvider:   author.provider,
		AuthorModel:      author.model,
		FallbackReason:   author.fallbackReason,
		ExecutiveSummary: author.summary,
		KeyHighlights:    author.highlights,
		Clusters:         clusters,
		Changes:          changes,
		MermaidBefore:    mermaidBefore,
		MermaidAfter:     mermaidAfter,
		MermaidDelta:     mermaidDelta,
		MermaidGraph:     mermaidGraph,
		DecisionGroups:   groups,
		OpenQuestions:    nonNilResumeQuestions(in.OpenQuestions),
	}

	report.Markdown = renderBusinessReportMarkdown(report)

	if req.SaveToDocs && strings.TrimSpace(in.RepoPath) != "" {
		savedPath, err := saveReportToDocs(in.RepoPath, report)
		if err != nil {
			return api.BusinessReport{}, err
		}

		report.SavedPath = savedPath
	}

	return report, nil
}

type reportAuthorship struct {
	mode           string
	provider       string
	model          string
	fallbackReason string
	summary        string
	highlights     []string
}

func resolveReportAuthorship(
	ctx context.Context,
	completer kdomain.Completer,
	req api.BusinessReportRequest,
	title, baseSummary string,
	specCtx *scope.SpecContext,
	scopeCtx *scope.Context,
	ch api.ReportChangeSummary,
	clusters []api.KnowledgeCluster,
	groups []api.ReportDecisionGroup,
	openQs []api.MissionResumeQuestion,
	lang string,
) reportAuthorship {
	out := reportAuthorship{
		mode:    "deterministic",
		summary: baseSummary,
	}

	if !req.UseLLM {
		return out
	}

	if completer == nil {
		out.fallbackReason = "no AI provider configured"

		return out
	}

	enhanced, highlights, usedProv, usedMod, llmErr := authorReportWithLLM(
		ctx, completer, req, title, baseSummary, specCtx, scopeCtx, ch, clusters, groups, openQs, lang,
	)
	if llmErr == nil && strings.TrimSpace(enhanced) != "" {
		out.summary = strings.TrimSpace(enhanced)
		out.highlights = highlights
		out.mode = kdomain.EnrichModeLLM
		out.provider = usedProv
		out.model = usedMod
	} else if llmErr != nil {
		out.fallbackReason = llmErr.Error()
	}

	return out
}

func buildReportID(project, scopeKind, scopeID, sourceFilter string, now time.Time) string {
	p := kdomain.FirstNonEmpty(kdomain.NormalizeSlug(project), "workspace")
	parts := []string{p}

	if scopeKind != "" && scopeKind != scope.ScopeProject {
		parts = append(parts, kdomain.NormalizeSlug(scopeKind))
	}

	if s := kdomain.NormalizeSlug(scopeID); s != "" && s != p {
		parts = append(parts, s)
	}

	if sf := kdomain.NormalizeSlug(sourceFilter); sf != "" {
		parts = append(parts, sf)
	}

	parts = append(parts, now.UTC().Format("20060102T150405Z"))

	return strings.Join(parts, "-")
}

func filterSpecsForReportScope(specs []api.SpecSummary, scopeKind, planID, specID, sourceFilter string) []api.SpecSummary {
	// Mission-only and Scout-only reports stay isolated from unrelated spec cards.
	if scopeKind == scope.ScopeMission || scopeKind == scope.ScopeScout || sourceFilter == scope.SourceMissions || sourceFilter == scope.SourceScout {
		return nil
	}

	if specID != "" {
		return filterSpecsForReport(specs, specID)
	}

	if planID != "" {
		out := make([]api.SpecSummary, 0)

		for _, s := range specs {
			if strings.EqualFold(s.PlanID, planID) {
				out = append(out, s)
			}
		}

		return out
	}

	return specs
}

func filterSpecsForReport(specs []api.SpecSummary, specID string) []api.SpecSummary {
	if specID == "" {
		return specs
	}

	out := make([]api.SpecSummary, 0, 1)

	for _, s := range specs {
		if strings.EqualFold(s.ID, specID) {
			out = append(out, s)
		}
	}

	if len(out) > 0 {
		return out
	}

	return specs
}

func mergeReportScopeDecisions(
	existing []api.ReportDecisionItem,
	specCtx *scope.SpecContext,
	scopeCtx *scope.Context,
	scopeKind, sourceFilter string,
) []api.ReportDecisionItem {
	extra := selectExtraReportCandidates(specCtx, scopeCtx, scopeKind, sourceFilter)
	if len(extra) == 0 {
		return existing
	}

	seenID := make(map[string]struct{}, len(existing))
	seenTitle := make(map[string]struct{}, len(existing))
	out := append([]api.ReportDecisionItem(nil), existing...)

	for _, d := range existing {
		seenID[d.QuestionID] = struct{}{}
		seenTitle[kdomain.NormalizeSlug(d.Title)] = struct{}{}
	}

	for _, sd := range extra {
		if isDuplicateReportCandidate(sd, seenID, seenTitle) {
			continue
		}

		out = append(out, reportDecisionFromCandidate(sd))
	}

	return out
}

func selectExtraReportCandidates(specCtx *scope.SpecContext, scopeCtx *scope.Context, scopeKind, sourceFilter string) []duckindex.EnrichmentCandidate {
	if scopeCtx != nil && len(scopeCtx.ExtraCands) > 0 {
		return scopeCtx.ExtraCands
	}

	if specCtx == nil || scopeKind == scope.ScopeMission || scopeKind == scope.ScopeScout || sourceFilter == scope.SourceMissions || sourceFilter == scope.SourceQuestions {
		return nil
	}

	return specCtx.SpecDecisions
}

func isDuplicateReportCandidate(sd duckindex.EnrichmentCandidate, seenID, seenTitle map[string]struct{}) bool {
	if _, ok := seenID[sd.QuestionID]; ok {
		return true
	}

	if sd.RoundID != "" {
		if _, ok := seenID[sd.RoundID]; ok {
			return true
		}
	}

	if slug := kdomain.NormalizeSlug(sd.Title); slug != "" {
		if _, ok := seenTitle[slug]; ok {
			return true
		}

		seenTitle[slug] = struct{}{}
	}

	seenID[sd.QuestionID] = struct{}{}

	return false
}

func reportDecisionFromCandidate(sd duckindex.EnrichmentCandidate) api.ReportDecisionItem {
	hay := strings.ToLower(sd.Title + " " + sd.Body + " " + sd.AnswerWords)

	return api.ReportDecisionItem{
		QuestionID:      sd.QuestionID,
		Title:           sd.Title,
		Domain:          enrich.InferDomain(hay, sd.Area),
		Impact:          enrich.InferImpact(hay, sd),
		DecisionKind:    enrich.InferDecisionKind(hay, sd.Kind),
		SourceKind:      kdomain.FirstNonEmpty(sd.SourceKind, kdomain.SourceKindSpecDoc),
		Choice:          sd.AnswerChoice,
		ChoiceLabel:     sd.AnswerLabel,
		OwnerNote:       sd.AnswerWords,
		BusinessSummary: enrich.DefaultBusinessSummary(sd),
		PlanID:          sd.PlanID,
		SpecID:          sd.SpecID,
		MissionID:       sd.MissionID,
		ScoutID:         sd.ScoutID,
	}
}

func resolveReportClusters(provided []api.KnowledgeCluster, decisions []api.ReportDecisionItem, specID string) []api.KnowledgeCluster {
	if len(provided) > 0 {
		return provided
	}

	byID := make(map[string]*api.KnowledgeCluster)

	for _, d := range decisions {
		if d.ClusterID == "" {
			continue
		}

		cl, ok := byID[d.ClusterID]
		if !ok {
			cl = &api.KnowledgeCluster{
				ID:     d.ClusterID,
				Label:  kdomain.FirstNonEmpty(d.ClusterLabel, d.ClusterID),
				SpecID: kdomain.FirstNonEmpty(d.SpecID, specID),
			}
			byID[d.ClusterID] = cl
		}

		cl.DecisionIDs = append(cl.DecisionIDs, d.QuestionID)
		cl.Count = len(cl.DecisionIDs)
	}

	out := make([]api.KnowledgeCluster, 0, len(byID))
	for _, cl := range byID {
		out = append(out, *cl)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}

		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}

		return out[i].ID < out[j].ID
	})

	return out
}

func groupDecisionsByDomain(decisions []api.ReportDecisionItem) []api.ReportDecisionGroup {
	byDom := make(map[string][]api.ReportDecisionItem)

	for _, d := range decisions {
		dom := kdomain.FirstNonEmpty(d.Domain, "general")
		byDom[dom] = append(byDom[dom], d)
	}

	order := []string{kdomain.DomainBusiness, kdomain.DomainArchitecture, kdomain.DomainWorkflow, kdomain.DomainData, kdomain.DomainUX, kdomain.DomainSecurity, kdomain.DomainOps, "general"}
	groups := make([]api.ReportDecisionGroup, 0, len(byDom))

	seen := make(map[string]struct{})

	for _, dom := range order {
		if list, ok := byDom[dom]; ok && len(list) > 0 {
			groups = append(groups, api.ReportDecisionGroup{Domain: dom, Count: len(list), Decisions: list})
			seen[dom] = struct{}{}
		}
	}

	extra := make([]string, 0)

	for dom := range byDom {
		if _, ok := seen[dom]; !ok {
			extra = append(extra, dom)
		}
	}

	sort.Strings(extra)

	for _, dom := range extra {
		list := byDom[dom]
		groups = append(groups, api.ReportDecisionGroup{Domain: dom, Count: len(list), Decisions: list})
	}

	return groups
}

func buildScopeLabel(in Inputs, req api.BusinessReportRequest, ch api.ReportChangeSummary, lang string) string {
	parts := make([]string, 0, 6)
	if proj := kdomain.FirstNonEmpty(in.ProjectName, in.ProjectSlug); proj != "" {
		parts = append(parts, proj)
	}

	if req.PlanID != "" {
		parts = append(parts, "plan "+req.PlanID)
	}

	if req.MissionID != "" {
		parts = append(parts, "mission "+req.MissionID)
	}

	if req.ScoutID != "" {
		parts = append(parts, "scout "+req.ScoutID)
	}

	if req.SpecID != "" {
		parts = append(parts, "spec "+req.SpecID)
	}

	if sf := scope.NormalizeSourceFilter(req.SourceFilter); sf != "" {
		parts = append(parts, "source:"+sf)
	}

	if ch.FromRef != "" && ch.ToRef != "" {
		parts = append(parts, ch.FromRef+".."+ch.ToRef)
	}

	if len(parts) == 0 {
		return pickLang(lang != "en", "Przegląd przestrzeni roboczej", "Workspace overview")
	}

	return strings.Join(parts, " · ")
}

func buildReportTitle(in Inputs, scopeLabel, lang string) string {
	proj := kdomain.FirstNonEmpty(in.ProjectName, in.ProjectSlug, "AgentInk")
	if lang == "en" {
		return fmt.Sprintf("Business & Architecture Report — %s (%s)", proj, scopeLabel)
	}

	return fmt.Sprintf("Raport Biznesowy i Architektoniczny — %s (%s)", proj, scopeLabel)
}

func buildDeterministicSummary(
	decisions []api.ReportDecisionItem,
	openQs []api.MissionResumeQuestion,
	specCtx *scope.SpecContext,
	scopeCtx *scope.Context,
	ch api.ReportChangeSummary,
	groups []api.ReportDecisionGroup,
	clusters []api.KnowledgeCluster,
	lang string,
) string {
	strategic := countStrategicDecisions(decisions)
	scopeLead := buildScopeLead(specCtx, scopeCtx, lang)

	if lang == "en" {
		return fmt.Sprintf(
			"%sScope covers %d commits (%d added / %d modified / %d deleted files, %d new modules, %d modified modules), %d confirmed business/architectural decisions (%d strategic across %d domains and %d clusters), and %d open questions awaiting owner input.",
			scopeLead, ch.CommitCount, ch.FilesAdded, ch.FilesModified, ch.FilesDeleted,
			len(ch.AddedModules), len(ch.ModifiedModules),
			len(decisions), strategic, len(groups), len(clusters), len(openQs),
		)
	}

	return fmt.Sprintf(
		"%sZakres obejmuje %d commitów (%d dodanych / %d zmodyfikowanych / %d usuniętych plików, %d nowych modułów, %d zmienionych modułów), %d podjętych decyzji biznesowych i architektonicznych (%d strategicznych w %d domenach i %d klastrach) oraz %d otwartych pytań wymagających domknięcia.",
		scopeLead, ch.CommitCount, ch.FilesAdded, ch.FilesModified, ch.FilesDeleted,
		len(ch.AddedModules), len(ch.ModifiedModules),
		len(decisions), strategic, len(groups), len(clusters), len(openQs),
	)
}

func countStrategicDecisions(decisions []api.ReportDecisionItem) int {
	strategic := 0

	for _, d := range decisions {
		if d.Impact == kdomain.ImpactStrategic {
			strategic++
		}
	}

	return strategic
}

// buildScopeLead names the spec, mission, scout expedition or plan a report
// covers; a spec takes precedence over the scope context.
func buildScopeLead(specCtx *scope.SpecContext, scopeCtx *scope.Context, lang string) string {
	if specCtx != nil && specCtx.SpecID != "" {
		if lang == "en" {
			return fmt.Sprintf("Spec %s (%s, %d/%d tasks): ", specCtx.SpecID, specCtx.Title, specCtx.TasksDone, specCtx.TasksTotal)
		}

		return fmt.Sprintf("Spec %s (%s, zadania %d/%d): ", specCtx.SpecID, specCtx.Title, specCtx.TasksDone, specCtx.TasksTotal)
	}

	if scopeCtx == nil {
		return ""
	}

	isPL := lang != "en"

	switch {
	case scopeCtx.Kind == scope.ScopeMission && scopeCtx.MissionID != "":
		return fmt.Sprintf("%s %s (%s): ", pickLang(isPL, "Misja", "Mission"), kdomain.ShortScopeToken(scopeCtx.MissionID), kdomain.ClipStr(scopeCtx.Title, 80))
	case scopeCtx.Kind == scope.ScopeScout && scopeCtx.ScoutID != "":
		return fmt.Sprintf("%s %s (%s): ", pickLang(isPL, "Wyprawa Scout", "Scout expedition"), kdomain.ShortScopeToken(scopeCtx.ScoutID), kdomain.ClipStr(scopeCtx.Title, 80))
	case scopeCtx.Kind == scope.ScopePlan && scopeCtx.PlanID != "":
		// "Plan" reads the same in Polish and English.
		return fmt.Sprintf("Plan %s (%s): ", scopeCtx.PlanID, kdomain.ClipStr(scopeCtx.Title, 80))
	}

	return ""
}

func authorReportWithLLM(
	ctx context.Context,
	completer kdomain.Completer,
	req api.BusinessReportRequest,
	title, baseSummary string,
	specCtx *scope.SpecContext,
	scopeCtx *scope.Context,
	ch api.ReportChangeSummary,
	clusters []api.KnowledgeCluster,
	groups []api.ReportDecisionGroup,
	openQs []api.MissionResumeQuestion,
	lang string,
) (summary string, highlights []string, usedProvider, usedModel string, err error) {
	langName := pickLang(lang != "en", "Polish", "English")

	sys := fmt.Sprintf(`You are the cheapest executive reporting agent writing a concise, high-signal Business & Architecture Report in %s.
Return ONLY valid JSON:
{
  "executive_summary": "3-5 crisp sentences summarizing the scope's business goal, key architectural & product decisions, what changed, and current status (no filler).",
  "key_highlights": ["3-5 concrete bullet points covering main decision clusters, architecture shifts, and open risks/next steps"]
}`, langName)

	prompt := buildLLMReportPrompt(title, baseSummary, specCtx, scopeCtx, ch, clusters, groups, openQs)

	raw, prov, mod, err := completer.Complete(ctx, req.ProviderID, req.Model, sys, prompt)
	if err != nil {
		return "", nil, prov, mod, err
	}

	parsedSum, parsedHL := parseLLMReportOutput(raw)

	return parsedSum, parsedHL, prov, mod, nil
}

func buildLLMReportPrompt(
	title, baseSummary string,
	specCtx *scope.SpecContext,
	scopeCtx *scope.Context,
	ch api.ReportChangeSummary,
	clusters []api.KnowledgeCluster,
	groups []api.ReportDecisionGroup,
	openQs []api.MissionResumeQuestion,
) string {
	var sb strings.Builder

	sb.WriteString("Report: " + title + "\n")

	if scopeCtx != nil && strings.TrimSpace(scopeCtx.FormatPromptContext()) != "" {
		sb.WriteString(scopeCtx.FormatPromptContext() + "\n")
	} else if specCtx != nil {
		sb.WriteString(specCtx.FormatPromptContext() + "\n")
	}

	sb.WriteString("Quantitative facts: " + baseSummary + "\n")

	writePromptClusters(&sb, clusters)
	writePromptChanges(&sb, ch)
	writePromptDecisions(&sb, groups)
	writePromptOpenQuestions(&sb, openQs)

	return sb.String()
}

func writePromptClusters(sb *strings.Builder, clusters []api.KnowledgeCluster) {
	if len(clusters) == 0 {
		return
	}

	sb.WriteString("Decision clusters:\n")

	for i := range min(len(clusters), 8) {
		cl := clusters[i]
		fmt.Fprintf(sb, "- %s (%d decisions): %s\n", cl.Label, cl.Count, cl.Summary)
	}
}

func writePromptChanges(sb *strings.Builder, ch api.ReportChangeSummary) {
	if len(ch.AddedModules) > 0 {
		sb.WriteString("Added modules: " + strings.Join(ch.AddedModules, ", ") + "\n")
	}

	if len(ch.ModifiedModules) > 0 {
		sb.WriteString("Modified modules: " + strings.Join(ch.ModifiedModules, ", ") + "\n")
	}

	if len(ch.RecentCommits) > 0 {
		sb.WriteString("Recent commits:\n")

		for i := range min(len(ch.RecentCommits), 8) {
			sb.WriteString("- " + ch.RecentCommits[i].Subject + "\n")
		}
	}
}

func writePromptDecisions(sb *strings.Builder, groups []api.ReportDecisionGroup) {
	if len(groups) == 0 {
		return
	}

	sb.WriteString("Key decisions:\n")

	for _, g := range groups {
		for i := range min(len(g.Decisions), 5) {
			d := g.Decisions[i]
			fmt.Fprintf(sb, "- [%s/%s] %s → %s\n", g.Domain, d.Impact, d.Title, kdomain.FirstNonEmpty(d.BusinessSummary, d.ChoiceLabel, d.OwnerNote))
		}
	}
}

func writePromptOpenQuestions(sb *strings.Builder, openQs []api.MissionResumeQuestion) {
	if len(openQs) == 0 {
		return
	}

	sb.WriteString("Open questions:\n")

	for i := range min(len(openQs), 5) {
		sb.WriteString("- " + openQs[i].Title + "\n")
	}
}

func parseLLMReportOutput(raw string) (string, []string) {
	cleaned := strings.TrimSpace(raw)
	if idx := strings.Index(cleaned, "```"); idx >= 0 {
		rest := cleaned[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}

		if end := strings.Index(rest, "```"); end >= 0 {
			cleaned = strings.TrimSpace(rest[:end])
		}
	}

	start := strings.IndexByte(cleaned, '{')

	end := strings.LastIndexByte(cleaned, '}')
	if start < 0 || end <= start {
		return cleaned, nil
	}

	var parsed struct {
		ExecutiveSummary string   `json:"executive_summary"`
		KeyHighlights    []string `json:"key_highlights"`
	}

	if err := json.Unmarshal([]byte(cleaned[start:end+1]), &parsed); err != nil || strings.TrimSpace(parsed.ExecutiveSummary) == "" {
		return cleaned, nil
	}

	hl := make([]string, 0, len(parsed.KeyHighlights))
	for _, h := range parsed.KeyHighlights {
		if t := strings.TrimSpace(h); t != "" {
			hl = append(hl, t)
		}
	}

	return strings.TrimSpace(parsed.ExecutiveSummary), hl
}

func nonNilResumeQuestions(in []api.MissionResumeQuestion) []api.MissionResumeQuestion {
	if in == nil {
		return []api.MissionResumeQuestion{}
	}

	return in
}
