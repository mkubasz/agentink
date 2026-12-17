package domain

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// Canonical Knowledge Base graph/report scopes.
const (
	ScopeProject = "project"
	ScopePlan    = "plan"
	ScopeSpec    = "spec"
	ScopeMission = "mission"
	ScopeScout   = "scout"
)

// Canonical source filters for graph/report queries and batch enrichment.
const (
	SourceAll       = ""
	SourceMissions  = "missions"
	SourceQuestions = "questions"
	SourceSpecDocs  = "spec_docs"
	SourceScout     = "scout"
)

const (
	sourceKindQuestion    = "question"
	sourceKindSpecDoc     = "spec_doc"
	sourceKindMissionLog  = "mission_log"
	sourceKindScoutDoc    = "scout_doc"
	candidateKindDecision = "decision"
	statusConfirmed       = "confirmed"
)

// ScopeContext carries compact structured metadata and optional extracted
// candidates for any of the 5 Knowledge Base scopes (project, plan, spec,
// mission, scout) while guaranteeing strict isolation when building mission-
// or scout-only graphs.
type ScopeContext struct {
	Kind       string // project | plan | spec | mission | scout
	ID         string
	Title      string
	Project    string
	PlanID     string
	SpecID     string
	MissionID  string
	ScoutID    string
	Summary    string
	Details    string
	SpecCtx    *SpecContext
	ExtraCands []duckindex.EnrichmentCandidate
}

// NormalizeScopeKind returns one of the 5 canonical scope kinds, inferring it
// from explicit IDs when raw is omitted.
func NormalizeScopeKind(raw, planID, specID, missionID, scoutID string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ScopeProject, ScopePlan, ScopeSpec, ScopeMission, ScopeScout:
		return strings.ToLower(strings.TrimSpace(raw))
	}

	switch {
	case strings.TrimSpace(scoutID) != "":
		return ScopeScout
	case strings.TrimSpace(missionID) != "":
		return ScopeMission
	case strings.TrimSpace(specID) != "":
		return ScopeSpec
	case strings.TrimSpace(planID) != "":
		return ScopePlan
	default:
		return ScopeProject
	}
}

// NormalizeSourceFilter canonicalizes the optional source filter.
func NormalizeSourceFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "missions", "mission", "missions_only":
		return SourceMissions
	case "questions", "inbox", "questions_only":
		return SourceQuestions
	case "spec_docs", "spec", "specs":
		return SourceSpecDocs
	case "scout", "scouts", "scout_docs":
		return SourceScout
	default:
		return SourceAll
	}
}

// NewSpecScopeContext wraps an existing SpecContext as a ScopeContext.
func NewSpecScopeContext(sc *SpecContext) *ScopeContext {
	if sc == nil {
		return nil
	}

	return &ScopeContext{
		Kind:       ScopeSpec,
		ID:         sc.SpecID,
		Title:      sc.Title,
		Project:    sc.Project,
		SpecID:     sc.SpecID,
		Summary:    sc.Summary,
		Details:    sc.FormatPromptContext(),
		SpecCtx:    sc,
		ExtraCands: sc.SpecDecisions,
	}
}

// ExtractMissionContext builds an isolated Mission scope context using ONLY the
// mission's own metadata and activity timeline (prompts and agent replies),
// never reading spec markdown files.
func ExtractMissionContext(mission api.MissionView, activities []api.MissionActivity, planID string) ScopeContext {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Mission: %s (project=%s, profile=%s, status=%s)\n",
		mission.MissionID, firstNonEmpty(mission.Project, "workspace"),
		firstNonEmpty(mission.Profile, "agent"), firstNonEmpty(mission.Status, "unknown"))

	if mission.Workflow != "" || mission.Stage != "" {
		fmt.Fprintf(&sb, "Workflow: %s / stage=%s\n", firstNonEmpty(mission.Workflow, "-"), firstNonEmpty(mission.Stage, "-"))
	}

	if strings.TrimSpace(mission.Prompt) != "" {
		sb.WriteString("Mission prompt: " + clipStr(mission.Prompt, 500) + "\n")
	}

	cands := extractMissionActivityCandidates(mission, activities, planID)

	toolCount := 0
	turnCount := 0

	for _, rec := range activities {
		switch rec.Kind {
		case api.ActivityToolStart:
			toolCount++
		case api.ActivityTurnEnd:
			turnCount++
		}
	}

	if turnCount > 0 || toolCount > 0 {
		fmt.Fprintf(&sb, "Activity: %d turns, %d tool calls, %d extracted timeline entries\n", turnCount, toolCount, len(cands))
	}

	title := clipStr(firstNonEmpty(mission.Prompt, mission.MissionID), 120)

	return ScopeContext{
		Kind:       ScopeMission,
		ID:         mission.MissionID,
		Title:      title,
		Project:    mission.Project,
		PlanID:     planID,
		MissionID:  mission.MissionID,
		Summary:    clipStr(mission.Prompt, 360),
		Details:    strings.TrimSpace(sb.String()),
		ExtraCands: cands,
	}
}

// ExtractScoutContext builds an isolated Scout expedition scope context using
// ONLY the expedition's topic, objective, waypoints, journal, and Markdown
// research report, never reading spec markdown files.
func ExtractScoutContext(exp api.ScoutExpedition, reportMarkdown string) ScopeContext {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Scout Expedition: %s — %s (status=%s)\n",
		exp.ID, firstNonEmpty(exp.Topic, exp.ID), firstNonEmpty(exp.Status, "planned"))

	if exp.Objective != "" {
		sb.WriteString("Objective: " + clipStr(exp.Objective, 450) + "\n")
	}

	if exp.ScholarNote != "" {
		sb.WriteString("Scholar note: " + clipStr(exp.ScholarNote, 360) + "\n")
	}

	if len(exp.Waypoints) > 0 {
		sb.WriteString("Waypoints:\n")

		for i := range min(len(exp.Waypoints), 10) {
			wp := exp.Waypoints[i]
			fmt.Fprintf(&sb, "- [%s] %s: %s\n", wp.Status, wp.Title, clipStr(firstNonEmpty(wp.Note, wp.Goal), 160))
		}
	}

	cands := extractScoutCandidates(exp, reportMarkdown)

	return ScopeContext{
		Kind:       ScopeScout,
		ID:         exp.ID,
		Title:      firstNonEmpty(exp.Topic, exp.ID),
		Project:    exp.Project,
		ScoutID:    exp.ID,
		MissionID:  exp.MissionID,
		Summary:    clipStr(firstNonEmpty(exp.Objective, exp.ScholarNote, exp.Topic), 360),
		Details:    strings.TrimSpace(sb.String()),
		ExtraCands: cands,
	}
}

// ExtractPlanContext builds a Plan scope context from a base plan and its
// member specs, respecting sourceFilter (e.g. omitting spec_doc when
// sourceFilter is "missions" or "questions").
func ExtractPlanContext(
	plan api.PlanView,
	repoPath string,
	specs []api.SpecSummary,
	missions []api.MissionView,
	activitiesFn func(string) []api.MissionActivity,
	sourceFilter string,
) ScopeContext {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Plan: %s — %s (%d/%d done)\n",
		plan.ID, firstNonEmpty(plan.Title, plan.ID), plan.DoneCount, plan.TotalCount)

	specIDSet := make(map[string]struct{}, len(plan.Items))
	if len(plan.Items) > 0 {
		sb.WriteString("Plan queue:\n")

		for i := range min(len(plan.Items), 16) {
			it := plan.Items[i]
			if it.SpecID != "" {
				specIDSet[strings.ToUpper(it.SpecID)] = struct{}{}
			}

			fmt.Fprintf(&sb, "- %s (%s): %s\n", firstNonEmpty(it.SpecID, fmt.Sprintf("#%d", it.Ord)), it.Status, clipStr(it.Title, 120))
		}
	}

	sf := NormalizeSourceFilter(sourceFilter)

	var extra []duckindex.EnrichmentCandidate

	if sf != SourceMissions && sf != SourceQuestions && sf != SourceScout {
		for _, sp := range specs {
			if _, ok := specIDSet[strings.ToUpper(sp.ID)]; !ok && !strings.EqualFold(sp.PlanID, plan.ID) {
				continue
			}

			sc := ExtractSpecContext(repoPath, sp)
			for _, sd := range sc.SpecDecisions {
				sd.PlanID = plan.ID
				extra = append(extra, sd)
			}
		}
	}

	if sf == SourceMissions {
		extra = append(extra, collectMissionsLogCandidates(missions, specIDSet, plan.ID, activitiesFn, 8)...)
	}

	return ScopeContext{
		Kind:       ScopePlan,
		ID:         plan.ID,
		Title:      firstNonEmpty(plan.Title, plan.ID),
		Project:    plan.Project,
		PlanID:     plan.ID,
		Summary:    fmt.Sprintf("Base plan %s (%d/%d items done)", firstNonEmpty(plan.Title, plan.ID), plan.DoneCount, plan.TotalCount),
		Details:    strings.TrimSpace(sb.String()),
		ExtraCands: extra,
	}
}

// ExtractProjectContext builds a Project scope context, extracting mission_log
// candidates when sourceFilter is "missions" so a project-level mission-only
// graph never pulls in spec_doc entries.
func ExtractProjectContext(
	projectSlug, projectName string,
	missions []api.MissionView,
	activitiesFn func(string) []api.MissionActivity,
	sourceFilter string,
) ScopeContext {
	sf := NormalizeSourceFilter(sourceFilter)

	var extra []duckindex.EnrichmentCandidate
	if sf == SourceMissions {
		extra = collectMissionsLogCandidates(missions, nil, "", activitiesFn, 10)
	}

	label := firstNonEmpty(projectName, projectSlug, "Workspace")
	details := fmt.Sprintf("Project: %s (%s)", label, firstNonEmpty(projectSlug, "all"))

	if sf == SourceMissions {
		details += "\nSource filter: missions only (strictly excludes spec markdown documents)"
	}

	return ScopeContext{
		Kind:       ScopeProject,
		ID:         projectSlug,
		Title:      label,
		Project:    projectSlug,
		Summary:    details,
		Details:    details,
		ExtraCands: extra,
	}
}

// FormatPromptContext renders compact scope metadata for cheap-LLM prompts.
func (sc *ScopeContext) FormatPromptContext() string {
	if sc == nil {
		return ""
	}

	if strings.TrimSpace(sc.Details) != "" {
		return strings.TrimSpace(sc.Details)
	}

	if sc.SpecCtx != nil {
		return sc.SpecCtx.FormatPromptContext()
	}

	return ""
}

// ClusterPrefix returns a stable short prefix so cluster IDs stay namespaced
// per scope without colliding between specs, missions, scouts, and plans.
func (sc *ScopeContext) ClusterPrefix() string {
	if sc == nil {
		return ""
	}

	switch sc.Kind {
	case ScopeSpec:
		return NormalizeSlug(sc.SpecID)
	case ScopeMission:
		if id := shortScopeToken(sc.MissionID); id != "" {
			return "m-" + id
		}
	case ScopeScout:
		if id := shortScopeToken(sc.ScoutID); id != "" {
			return "s-" + id
		}
	case ScopePlan:
		if id := NormalizeSlug(sc.PlanID); id != "" {
			return "p-" + id
		}
	}

	return ""
}

// MergeScopeCandidates combines Inbox question candidates with scope-extracted
// candidates (spec_doc, mission_log, scout_doc), deduplicating by ID, cited
// RoundID, or normalized title slug.
func MergeScopeCandidates(inbox, extra []duckindex.EnrichmentCandidate) []duckindex.EnrichmentCandidate {
	if len(extra) == 0 {
		return inbox
	}

	out := make([]duckindex.EnrichmentCandidate, 0, len(inbox)+len(extra))
	seenID := make(map[string]struct{}, len(inbox))
	seenTitle := make(map[string]struct{}, len(inbox))

	for _, c := range inbox {
		if c.SourceKind == "" {
			c.SourceKind = sourceKindQuestion
		}

		out = append(out, c)
		seenID[c.QuestionID] = struct{}{}
		seenTitle[NormalizeSlug(c.Title)] = struct{}{}
	}

	for _, ec := range extra {
		if _, ok := seenID[ec.QuestionID]; ok {
			continue
		}

		if ec.RoundID != "" {
			if _, ok := seenID[ec.RoundID]; ok {
				continue
			}
		}

		if slug := NormalizeSlug(ec.Title); slug != "" {
			if _, ok := seenTitle[slug]; ok {
				continue
			}

			seenTitle[slug] = struct{}{}
		}

		seenID[ec.QuestionID] = struct{}{}
		out = append(out, ec)
	}

	return out
}

func collectMissionsLogCandidates(
	missions []api.MissionView,
	specIDSet map[string]struct{},
	planID string,
	activitiesFn func(string) []api.MissionActivity,
	maxMissions int,
) []duckindex.EnrichmentCandidate {
	if maxMissions <= 0 {
		maxMissions = 10
	}

	out := make([]duckindex.EnrichmentCandidate, 0)
	used := 0

	for _, m := range missions {
		if len(specIDSet) > 0 {
			if _, ok := specIDSet[strings.ToUpper(m.SpecID)]; !ok {
				continue
			}
		}

		var acts []api.MissionActivity
		if activitiesFn != nil {
			acts = activitiesFn(m.MissionID)
		}

		cands := extractMissionActivityCandidates(m, acts, planID)
		if len(cands) == 0 {
			continue
		}

		if len(cands) > 4 {
			cands = cands[:4]
		}

		out = append(out, cands...)
		used++

		if used >= maxMissions || len(out) >= 24 {
			break
		}
	}

	return out
}

func extractMissionActivityCandidates(mission api.MissionView, activities []api.MissionActivity, planID string) []duckindex.EnrichmentCandidate {
	out := make([]duckindex.EnrichmentCandidate, 0, 8)
	turnIdx := 0
	pendingPrompt := ""
	missionPrompt := strings.TrimSpace(mission.Prompt)

	for _, rec := range activities {
		text := ""
		if rec.Text != nil {
			text = strings.TrimSpace(rec.Text.Text)
		}

		switch rec.Kind {
		case api.ActivityPrompt:
			if text != "" {
				pendingPrompt = text
			}
		case api.ActivityTurnEnd:
			if len(text) < 16 {
				continue
			}

			turnIdx++

			promptTitle := firstNonEmpty(pendingPrompt, missionPrompt, fmt.Sprintf("Mission %s turn %d", shortScopeToken(mission.MissionID), turnIdx))
			pendingPrompt = ""

			out = append(out, duckindex.EnrichmentCandidate{
				QuestionID:  fmt.Sprintf("mission:%s:turn-%d", mission.MissionID, turnIdx),
				Project:     mission.Project,
				SourceKind:  sourceKindMissionLog,
				Kind:        candidateKindDecision,
				Title:       fmt.Sprintf("T%d: %s", turnIdx, clipStr(promptTitle, 110)),
				Body:        clipStr(text, 480),
				Area:        firstNonEmpty(mission.Workflow, "workflow"),
				PlanID:      planID,
				SpecID:      mission.SpecID,
				MissionID:   mission.MissionID,
				Status:      statusConfirmed,
				AnswerLabel: clipStr(text, 220),
				AnswerWords: clipStr(text, 320),
				AskedAt:     rec.At.UTC().Format("2006-01-02T15:04:05Z"),
				AnsweredAt:  rec.At.UTC().Format("2006-01-02T15:04:05Z"),
			})

			if len(out) >= 16 {
				return out
			}
		}
	}

	// If no turn_end activity exists yet, emit one candidate from the mission prompt
	// itself so ad-hoc or newly started missions can still build a mission graph.
	if len(out) == 0 && missionPrompt != "" {
		out = append(out, duckindex.EnrichmentCandidate{
			QuestionID:  fmt.Sprintf("mission:%s:brief", mission.MissionID),
			Project:     mission.Project,
			SourceKind:  sourceKindMissionLog,
			Kind:        candidateKindDecision,
			Title:       clipStr(missionPrompt, 120),
			Body:        clipStr(missionPrompt, 480),
			Area:        firstNonEmpty(mission.Workflow, "workflow"),
			PlanID:      planID,
			SpecID:      mission.SpecID,
			MissionID:   mission.MissionID,
			Status:      statusConfirmed,
			AnswerLabel: clipStr(firstNonEmpty(mission.Reason, mission.Status), 180),
			AnswerWords: clipStr(missionPrompt, 260),
			AskedAt:     mission.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
			AnsweredAt:  mission.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}

	return out
}

func extractScoutCandidates(exp api.ScoutExpedition, reportMarkdown string) []duckindex.EnrichmentCandidate {
	out := make([]duckindex.EnrichmentCandidate, 0, 16)
	proj := firstNonEmpty(exp.Project, "scout")

	// 1. Waypoints with substantive notes or goals.
	for i, wp := range exp.Waypoints {
		detail := strings.TrimSpace(firstNonEmpty(wp.Note, wp.Goal))
		if wp.Title == "" && detail == "" {
			continue
		}

		wpID := firstNonEmpty(NormalizeSlug(wp.ID), strconv.Itoa(i+1))
		out = append(out, duckindex.EnrichmentCandidate{
			QuestionID:  fmt.Sprintf("scout:%s:wp-%s", exp.ID, wpID),
			Project:     proj,
			SourceKind:  sourceKindScoutDoc,
			Kind:        candidateKindDecision,
			Title:       "WP: " + clipStr(firstNonEmpty(wp.Title, wpID), 110),
			Body:        clipStr(detail, 480),
			Area:        firstNonEmpty(wp.Kind, "research"),
			MissionID:   exp.MissionID,
			ScoutID:     exp.ID,
			Status:      statusConfirmed,
			AnswerLabel: clipStr(detail, 220),
			AnswerWords: clipStr(detail, 320),
		})

		if len(out) >= 12 {
			break
		}
	}

	// 2. Markdown report headings & summaries (## / ### sections).
	if strings.TrimSpace(reportMarkdown) != "" {
		sections := extractMarkdownSections(reportMarkdown, 12)
		for i, sec := range sections {
			out = append(out, duckindex.EnrichmentCandidate{
				QuestionID:  fmt.Sprintf("scout:%s:sec-%d", exp.ID, i+1),
				Project:     proj,
				SourceKind:  sourceKindScoutDoc,
				Kind:        candidateKindDecision,
				Title:       clipStr(sec.heading, 120),
				Body:        clipStr(sec.body, 480),
				Area:        "research",
				MissionID:   exp.MissionID,
				ScoutID:     exp.ID,
				Status:      statusConfirmed,
				AnswerLabel: clipStr(sec.body, 220),
				AnswerWords: clipStr(sec.body, 320),
			})

			if len(out) >= 20 {
				break
			}
		}
	}

	// 3. Fallback to non-trivial journal entries or objective if waypoints & report were empty.
	if len(out) == 0 {
		for i, j := range exp.Journal {
			msg := strings.TrimSpace(j.Message)
			if len(msg) < 16 {
				continue
			}

			out = append(out, duckindex.EnrichmentCandidate{
				QuestionID:  fmt.Sprintf("scout:%s:log-%d", exp.ID, i+1),
				Project:     proj,
				SourceKind:  sourceKindScoutDoc,
				Kind:        candidateKindDecision,
				Title:       fmt.Sprintf("%s: %s", firstNonEmpty(j.Actor, "scout"), clipStr(msg, 100)),
				Body:        clipStr(msg, 420),
				Area:        "research",
				MissionID:   exp.MissionID,
				ScoutID:     exp.ID,
				Status:      statusConfirmed,
				AnswerLabel: clipStr(msg, 200),
				AnswerWords: clipStr(msg, 280),
			})

			if len(out) >= 8 {
				break
			}
		}
	}

	return out
}

type mdSection struct {
	heading string
	body    string
}

func extractMarkdownSections(md string, maxSections int) []mdSection {
	lines := strings.Split(md, "\n")
	out := make([]mdSection, 0, min(maxSections, 8))

	var (
		curHead string
		buf     []string
	)

	flush := func() {
		if curHead == "" {
			return
		}

		body := strings.TrimSpace(strings.Join(buf, " "))
		if len(body) >= 16 {
			out = append(out, mdSection{heading: curHead, body: body})
		}
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
			flush()

			if len(out) >= maxSections {
				return out
			}

			curHead = strings.TrimSpace(strings.TrimLeft(line, "# "))
			buf = nil

			continue
		}

		if curHead != "" && line != "" && !strings.HasPrefix(line, "```") {
			buf = append(buf, line)
		}
	}

	flush()

	return out
}

func shortScopeToken(id string) string {
	s := NormalizeSlug(id)
	if len(s) > 10 {
		return s[:10]
	}

	return s
}
