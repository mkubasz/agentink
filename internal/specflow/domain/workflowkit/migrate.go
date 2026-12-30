package workflowkit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// MigrateOptions configures declarative spec-flow migration for a repository.
type MigrateOptions struct {
	Root   string
	DryRun bool
}

// MigrateResult describes the extracted workflow definition and YAML content.
type MigrateResult struct {
	Root         string                 `json:"root"`
	DryRun       bool                   `json:"dry_run,omitempty"`
	WorkflowPath string                 `json:"workflow_path"`
	ContentPath  string                 `json:"content_path"`
	Workflow     api.WorkflowDefinition `json:"workflow"`
	Content      api.WorkflowContent    `json:"content"`
	ContentYAML  string                 `json:"content_yaml"`
	Stages       []string               `json:"stages"`
	Preserved    []string               `json:"preserved,omitempty"`
	Untouched    []string               `json:"untouched,omitempty"`
}

var (
	modelAtEffortRE = regexp.MustCompile("`([^`]+)`\\s+at\\s+`([^`]+)`")
	validEfforts    = map[string]bool{
		"none":   true,
		"low":    true,
		"medium": true,
		"high":   true,
		"xhigh":  true,
		"max":    true,
	}
)

// MigrateProjectSpecFlow extracts declarative stage rules (## Session, ## Brief
// guidance, per-level model_matrix, rules, and existing checks/transitions) from
// a repository's local .agents/skills/spec-flow/ into .agentink/workflow.json and
// .agentink/spec-flow.yaml while leaving docs/specs/*.md, flow.sh, and references/*
// untouched.
func MigrateProjectSpecFlow(opts MigrateOptions) (MigrateResult, error) {
	if strings.TrimSpace(opts.Root) == "" {
		return MigrateResult{}, fmt.Errorf("%w: project root is empty", ErrInvalidWorkflow)
	}

	absRoot, err := filepath.Abs(opts.Root)
	if err != nil {
		return MigrateResult{}, fmt.Errorf("%w: resolve root: %w", ErrInvalidWorkflow, err)
	}

	skillDir, err := locateLocalSpecFlowDir(absRoot)
	if err != nil {
		return MigrateResult{}, err
	}

	skillMDBytes, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md")) //nolint:gosec // validated local spec-flow skill dir
	if err != nil {
		return MigrateResult{}, fmt.Errorf("%w: read SKILL.md: %w", ErrInvalidWorkflow, err)
	}

	skillMD := strings.ReplaceAll(string(skillMDBytes), "\r\n", "\n")

	existingWF, hadExistingWF, err := LoadDefinition(absRoot)
	if err != nil {
		return MigrateResult{}, err
	}

	wf, preserved := buildMigratedWorkflow(existingWF, hadExistingWF)
	stageContents, stageIDs := buildMigratedStages(&wf, skillDir, parseSkillModelMatrix(skillMD))
	content := buildMigratedContent(wf, skillMD, stageContents)

	cleanWF, parsedContent, contentYAML, err := validateMigratedBundle(wf, content)
	if err != nil {
		return MigrateResult{}, err
	}

	if !opts.DryRun {
		cleanWF, parsedContent, contentYAML, err = persistMigratedBundle(absRoot, cleanWF, parsedContent, contentYAML)
		if err != nil {
			return MigrateResult{}, err
		}
	}

	return MigrateResult{
		Root:         absRoot,
		DryRun:       opts.DryRun,
		WorkflowPath: WorkflowConfigRelPath,
		ContentPath:  ContentConfigRelPath,
		Workflow:     cleanWF,
		Content:      parsedContent,
		ContentYAML:  contentYAML,
		Stages:       stageIDs,
		Preserved:    preserved,
		Untouched: []string{
			"docs/specs/",
			".agents/skills/spec-flow/scripts/flow.sh",
			".agents/skills/spec-flow/references/",
		},
	}, nil
}

func buildMigratedStages(wf *api.WorkflowDefinition, skillDir string, matrices map[string]map[string]api.WorkflowModelTier) ([]api.WorkflowStageContent, []string) {
	presetStd := presetSpecFlowStandard()
	presetStageByID := make(map[string]api.StageDefinition, len(presetStd.Definition.Stages))

	for _, st := range presetStd.Definition.Stages {
		presetStageByID[st.ID] = st
	}

	stageContents := make([]api.WorkflowStageContent, 0, len(wf.Stages))
	stageIDs := make([]string, 0, len(wf.Stages))

	for i := range wf.Stages {
		st := &wf.Stages[i]
		stageIDs = append(stageIDs, st.ID)

		if std, ok := presetStageByID[st.ID]; ok {
			mergeMissingStageDefaults(st, std)
		}

		cmdDoc := readOptionalStageCommand(skillDir, st.ID)
		matrix := matrices[st.ID]

		applyMatrixDefaultsToStage(st, matrix)

		sc := extractStageContent(*st, cmdDoc, matrix)
		if st.Description == "" && sc.Description != "" {
			st.Description = truncateRunes(sc.Description, 500)
		}

		stageContents = append(stageContents, sc)
	}

	return stageContents, stageIDs
}

func buildMigratedContent(wf api.WorkflowDefinition, skillMD string, stageContents []api.WorkflowStageContent) api.WorkflowContent {
	presetStd := presetSpecFlowStandard()
	rules := extractSkillRules(skillMD)

	if len(rules) == 0 && presetStd.Content != nil {
		rules = presetStd.Content.Rules
	}

	var practices []string
	if presetStd.Content != nil {
		practices = presetStd.Content.Practices
	}

	return api.WorkflowContent{
		Version:     1,
		ID:          wf.ID,
		Name:        wf.Label,
		Description: wf.Description,
		Overview: "Declarative spec-flow configuration extracted from `.agents/skills/spec-flow/`.\n" +
			"The shell contract (`scripts/flow.sh`), reference docs (`references/*`), and spec records (`docs/specs/*.md`) remain in their canonical locations.",
		Rules:     rules,
		Practices: practices,
		Stages:    stageContents,
	}
}

func validateMigratedBundle(wf api.WorkflowDefinition, content api.WorkflowContent) (api.WorkflowDefinition, api.WorkflowContent, string, error) {
	rawWF, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return api.WorkflowDefinition{}, api.WorkflowContent{}, "", fmt.Errorf("%w: marshal workflow: %w", ErrInvalidWorkflow, err)
	}

	cleanWF, err := ValidateAndNormalizeWorkflowJSON(rawWF)
	if err != nil {
		return api.WorkflowDefinition{}, api.WorkflowContent{}, "", err
	}

	contentYAML := RenderWorkflowContentYAML(content)

	parsedContent, err := ParseWorkflowContentYAML([]byte(contentYAML))
	if err != nil {
		return api.WorkflowDefinition{}, api.WorkflowContent{}, "", fmt.Errorf("migrate: validate rendered yaml: %w", err)
	}

	if err := ValidateWorkflowContentForDefinition(cleanWF, parsedContent); err != nil {
		return api.WorkflowDefinition{}, api.WorkflowContent{}, "", fmt.Errorf("migrate: validate rendered stages: %w", err)
	}

	return cleanWF, parsedContent, contentYAML, nil
}

func persistMigratedBundle(absRoot string, cleanWF api.WorkflowDefinition, parsedContent api.WorkflowContent, contentYAML string) (api.WorkflowDefinition, api.WorkflowContent, string, error) {
	savedWF, savedContent, savedYAML, err := SaveProjectWorkflow(absRoot, cleanWF, contentYAML)
	if err != nil {
		return api.WorkflowDefinition{}, api.WorkflowContent{}, "", err
	}

	if savedContent != nil {
		parsedContent = *savedContent
	}

	return savedWF, parsedContent, savedYAML, nil
}

func locateLocalSpecFlowDir(absRoot string) (string, error) {
	candidates := []string{
		filepath.Join(absRoot, ".agents", "skills", "spec-flow"),
		filepath.Join(absRoot, ".claude", "skills", "spec-flow"),
	}

	for _, cand := range candidates {
		info, err := os.Stat(filepath.Join(cand, "SKILL.md"))
		if err == nil && !info.IsDir() {
			return cand, nil
		}
	}

	return "", fmt.Errorf("%w: no local spec-flow skill found under .agents/skills/spec-flow/SKILL.md", ErrInvalidWorkflow)
}

func buildMigratedWorkflow(existing api.WorkflowDefinition, hadExisting bool) (api.WorkflowDefinition, []string) {
	std := presetSpecFlowStandard().Definition
	if !hadExisting {
		return std, nil
	}

	wf := existing
	if strings.TrimSpace(wf.ID) == "" {
		wf.ID = std.ID
	}

	if strings.TrimSpace(wf.Label) == "" {
		wf.Label = std.Label
	}

	if strings.TrimSpace(wf.Description) == "" {
		wf.Description = std.Description
	}

	if strings.TrimSpace(wf.DefaultLevel) == "" {
		wf.DefaultLevel = std.DefaultLevel
	}

	if strings.TrimSpace(wf.ContentFile) == "" {
		wf.ContentFile = ContentConfigRelPath
	}

	if len(wf.Levels) == 0 {
		wf.Levels = std.Levels
	}

	var preserved []string
	if wf.Checks != nil {
		preserved = append(preserved, "checks")
	}

	if len(wf.Transitions) > 0 {
		preserved = append(preserved, "transitions")
	}

	return wf, preserved
}

func mergeMissingStageDefaults(st *api.StageDefinition, std api.StageDefinition) {
	if st.Actor == "" {
		st.Actor = std.Actor
	}

	if st.Description == "" {
		st.Description = std.Description
	}

	if st.DefaultLevel == "" {
		st.DefaultLevel = std.DefaultLevel
	}

	if st.Model == "" {
		st.Model = std.Model
	}

	if st.Effort == "" {
		st.Effort = std.Effort
	}

	if st.Critic == "" {
		st.Critic = std.Critic
	}

	if st.PromptHint == "" {
		st.PromptHint = std.PromptHint
	}
}

func applyMatrixDefaultsToStage(st *api.StageDefinition, matrix map[string]api.WorkflowModelTier) {
	if len(matrix) == 0 {
		return
	}

	prefLevel := st.DefaultLevel
	if prefLevel == "" {
		prefLevel = levelMedium
	}

	tier, ok := matrix[prefLevel]
	if !ok {
		tier, ok = matrix[levelMedium]
	}

	if !ok {
		tier = matrix[levelHigh]
	}

	if st.Model == "" && tier.Model != "" && tier.Model != "session" {
		st.Model = tier.Model
	}

	if st.Effort == "" && validEfforts[tier.Effort] {
		st.Effort = tier.Effort
	}
}

func readOptionalStageCommand(skillDir, stageID string) string {
	p := filepath.Join(skillDir, "commands", "spec-"+stageID+".md")

	raw, err := os.ReadFile(p) //nolint:gosec // stageID is validated workflow stage id inside local skillDir
	if err != nil {
		return ""
	}

	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

func extractStageContent(st api.StageDefinition, cmdDoc string, matrix map[string]api.WorkflowModelTier) api.WorkflowStageContent {
	sc := api.WorkflowStageContent{
		ID:          st.ID,
		Title:       st.Label,
		Description: st.Description,
		Prompt:      st.PromptHint,
		ModelMatrix: matrix,
	}

	if cmdDoc == "" {
		return sc
	}

	if desc := extractFrontmatterField(cmdDoc, "description"); desc != "" {
		sc.Description = desc
	}

	if sess := extractMarkdownSection(cmdDoc, "## Session"); sess != "" {
		sc.SessionInstructions = sess
	}

	if work := extractMarkdownSubsection(cmdDoc, "### Work"); work != "" {
		sc.Prompt = work
	} else if brief := extractMarkdownSection(cmdDoc, "## Brief"); brief != "" {
		sc.Prompt = brief
	}

	if clarify := extractMarkdownSubsection(cmdDoc, "### Clarify"); clarify != "" {
		sc.ClarifyGuidance = clarify
	}

	if critique := extractMarkdownSubsection(cmdDoc, "### Critique"); critique != "" {
		sc.CriticGuidance = critique
	}

	if feedback := extractMarkdownSubsection(cmdDoc, "### Feedback"); feedback != "" {
		sc.Deliverables = extractDeliverablesFromFeedback(feedback)
	}

	return sc
}

func extractFrontmatterField(doc, field string) string {
	if !strings.HasPrefix(doc, "---\n") {
		return ""
	}

	end := strings.Index(doc[4:], "\n---")
	if end < 0 {
		return ""
	}

	fm := doc[4 : 4+end]
	prefix := field + ":"

	for _, line := range strings.Split(fm, "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, prefix); ok {
			return unquoteYAML(strings.TrimSpace(rest))
		}
	}

	return ""
}

func extractMarkdownSection(doc, heading string) string {
	lines := strings.Split(doc, "\n")
	start := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i + 1

			break
		}
	}

	if start < 0 {
		return ""
	}

	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i

			break
		}
	}

	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

func extractMarkdownSubsection(doc, heading string) string {
	lines := strings.Split(doc, "\n")
	start := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			start = i + 1

			break
		}
	}

	if start < 0 {
		return ""
	}

	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") || strings.HasPrefix(lines[i], "### ") {
			end = i

			break
		}
	}

	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

func extractDeliverablesFromFeedback(feedback string) []string {
	var (
		out []string
		cur strings.Builder
	)

	flush := func() {
		if s := collapseWhitespace(cur.String()); s != "" {
			out = append(out, s)
		}

		cur.Reset()
	}

	for _, line := range strings.Split(feedback, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flush()

			continue
		}

		if len(trimmed) >= 3 && trimmed[0] >= '1' && trimmed[0] <= '9' && trimmed[1] == '.' && trimmed[2] == ' ' {
			flush()
			cur.WriteString(strings.TrimSpace(trimmed[3:]))

			continue
		}

		if cur.Len() > 0 {
			cur.WriteByte(' ')
			cur.WriteString(trimmed)
		}
	}

	flush()

	if len(out) == 0 {
		if collapsed := collapseWhitespace(feedback); collapsed != "" {
			out = append(out, collapsed)
		}
	}

	return out
}

// parseSkillModelMatrix parses the "| Agent | `light` | `medium` | `high` |" table
// from SKILL.md into per-stage level model/effort maps.
func parseSkillModelMatrix(skillMD string) map[string]map[string]api.WorkflowModelTier {
	out := make(map[string]map[string]api.WorkflowModelTier)
	inTable := false

	for _, line := range strings.Split(skillMD, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inTable {
			inTable = isModelMatrixHeaderRow(trimmed)

			continue
		}

		if !strings.HasPrefix(trimmed, "|") {
			break
		}

		if stageID, matrix, ok := parseModelMatrixRow(trimmed); ok {
			out[stageID] = matrix
		}
	}

	return out
}

func isModelMatrixHeaderRow(trimmed string) bool {
	return strings.HasPrefix(trimmed, "| Agent |") &&
		strings.Contains(trimmed, "`light`") &&
		strings.Contains(trimmed, "`medium`") &&
		strings.Contains(trimmed, "`high`")
}

func parseModelMatrixRow(trimmed string) (string, map[string]api.WorkflowModelTier, bool) {
	if strings.HasPrefix(trimmed, "|---") {
		return "", nil, false
	}

	cells := splitMarkdownTableRow(trimmed)
	if len(cells) < 4 {
		return "", nil, false
	}

	stageID := matchMatrixStageID(cells[0])
	if stageID == "" {
		return "", nil, false
	}

	matrix := make(map[string]api.WorkflowModelTier)
	levels := [3]string{levelLight, levelMedium, levelHigh}

	for i, lv := range levels {
		if tier, ok := parseModelMatrixCell(cells[i+1]); ok {
			matrix[lv] = tier
		}
	}

	if len(matrix) == 0 {
		return "", nil, false
	}

	return stageID, matrix, true
}

func splitMarkdownTableRow(row string) []string {
	trimmed := strings.Trim(row, "|")
	raw := strings.Split(trimmed, "|")
	cells := make([]string, 0, len(raw))

	for _, c := range raw {
		cells = append(cells, strings.TrimSpace(c))
	}

	return cells
}

func matchMatrixStageID(agentCell string) string {
	lower := strings.ToLower(strings.TrimSpace(agentCell))
	switch {
	case strings.HasPrefix(lower, stageAnalyst):
		return stageAnalyst
	case strings.HasPrefix(lower, stageResearcher):
		return stageResearcher
	case strings.HasPrefix(lower, stageArchitect):
		return stageArchitect
	case strings.HasPrefix(lower, stageDeveloper):
		return stageDeveloper
	case strings.HasPrefix(lower, stageQA):
		return stageQA
	default:
		return ""
	}
}

func parseModelMatrixCell(cell string) (api.WorkflowModelTier, bool) {
	lower := strings.ToLower(strings.TrimSpace(cell))
	if lower == "" || strings.HasPrefix(lower, "skipped") || lower == "—" || lower == "-" {
		return api.WorkflowModelTier{}, false
	}

	if m := modelAtEffortRE.FindStringSubmatch(cell); len(m) == 3 {
		return api.WorkflowModelTier{
			Model:  strings.TrimSpace(m[1]),
			Effort: strings.TrimSpace(m[2]),
		}, true
	}

	if strings.Contains(lower, "session") {
		return api.WorkflowModelTier{Model: "session"}, true
	}

	return api.WorkflowModelTier{}, false
}

func extractSkillRules(skillMD string) []string {
	section := extractMarkdownSection(skillMD, "## Rules")
	if section == "" {
		return nil
	}

	var (
		rules []string
		cur   strings.Builder
	)

	flush := func() {
		if s := collapseWhitespace(cur.String()); s != "" {
			rules = append(rules, s)
		}

		cur.Reset()
	}

	for _, line := range strings.Split(section, "\n") {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "- "); ok {
			flush()
			cur.WriteString(strings.TrimSpace(after))

			continue
		}

		if trimmed == "" {
			flush()

			continue
		}

		if cur.Len() > 0 {
			cur.WriteByte(' ')
			cur.WriteString(trimmed)
		}
	}

	flush()

	return rules
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}

	return string(r[:maxRunes-1]) + "…"
}
