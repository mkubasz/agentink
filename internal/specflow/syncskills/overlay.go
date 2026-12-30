package syncskills

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	workflowBannerStart = "<!-- agentink:workflow-banner:start -->"
	workflowBannerEnd   = "<!-- agentink:workflow-banner:end -->"
	stageConfigStart    = "<!-- agentink:stage-config:start -->"
	stageConfigEnd      = "<!-- agentink:stage-config:end -->"
)

var stockActorStages = []string{"analyst", "researcher", "architect", "developer", "qa"}

var modelMatrixLevelOrder = []string{"light", "medium", "high"}

// BuildCustomSkillFS builds an in-memory fs.FS overlaid on top of base embedded
// skills, embedding the user's active WorkflowDefinition and WorkflowContent YAML
// plus rendered per-stage command briefs and an idempotent spec-flow/SKILL.md
// banner so `agentink-cli spec sync` refreshes agent skills non-destructively.
func BuildCustomSkillFS(base fs.FS, wf api.WorkflowDefinition, content *api.WorkflowContent, contentYAML string) (fs.FS, error) {
	if base == nil {
		return nil, fmt.Errorf("%w: nil base filesystem", ErrInvalidSource)
	}

	out, err := cloneBaseSkillsFS(base)
	if err != nil {
		return nil, err
	}

	rawWF, err := json.MarshalIndent(wf, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("syncskills: marshal workflow: %w", err)
	}

	rawWF = append(rawWF, '\n')
	out[path.Join(skillSpecFlow, "workflow.json")] = &fstest.MapFile{Data: rawWF, Mode: 0o644}

	if trimmedYAML := strings.TrimSpace(contentYAML); trimmedYAML != "" {
		out[path.Join(skillSpecFlow, "spec-flow.yaml")] = &fstest.MapFile{
			Data: []byte(trimmedYAML + "\n"),
			Mode: 0o644,
		}
	}

	customDoc := renderCustomWorkflowMarkdown(wf, content)
	out[path.Join(skillSpecFlow, "references", "custom-workflow.md")] = &fstest.MapFile{
		Data: []byte(customDoc),
		Mode: 0o644,
	}

	if existingSkill, ok := out[path.Join(skillSpecFlow, "SKILL.md")]; ok {
		out[path.Join(skillSpecFlow, "SKILL.md")] = &fstest.MapFile{
			Data: []byte(injectCustomSkillHeader(string(existingSkill.Data), wf, content)),
			Mode: 0o644,
		}
	}

	overlayStageCommands(out, wf, content)

	return out, nil
}

func cloneBaseSkillsFS(base fs.FS) (fstest.MapFS, error) {
	out := make(fstest.MapFS)

	err := fs.WalkDir(base, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == "." || d.IsDir() {
			return walkErr
		}

		data, readErr := fs.ReadFile(base, p)
		if readErr != nil {
			return readErr
		}

		perm := fs.FileMode(0o644)
		if info, statErr := d.Info(); statErr == nil && info.Mode()&0o111 != 0 {
			perm = 0o755
		}

		out[p] = &fstest.MapFile{Data: data, Mode: perm}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: clone base skills: %w", ErrInvalidSource, err)
	}

	return out, nil
}

func overlayStageCommands(out fstest.MapFS, wf api.WorkflowDefinition, content *api.WorkflowContent) {
	stageContentByID := make(map[string]api.WorkflowStageContent)

	if content != nil {
		for _, sc := range content.Stages {
			stageContentByID[sc.ID] = sc
		}
	}

	activeStageIDs := make(map[string]bool, len(wf.Stages))

	for _, st := range wf.Stages {
		if st.Terminal || st.Role == "backlog" || st.Role == "done" {
			continue
		}

		activeStageIDs[st.ID] = true

		sc, hasContent := stageContentByID[st.ID]
		cmdPath := path.Join(skillSpecFlow, "commands", "spec-"+st.ID+".md")
		existingCmd, existsInStock := out[cmdPath]

		if existsInStock {
			patched := patchStockStageCommand(string(existingCmd.Data), wf, st, sc, hasContent)
			out[cmdPath] = &fstest.MapFile{
				Data: []byte(patched),
				Mode: 0o644,
			}
		} else {
			out[cmdPath] = &fstest.MapFile{
				Data: []byte(renderStageCommandMarkdown(wf, st, sc)),
				Mode: 0o644,
			}
		}

		stubPath := path.Join("spec-"+st.ID, "SKILL.md")
		if _, hasStub := out[stubPath]; !hasStub {
			out[stubPath] = &fstest.MapFile{
				Data: []byte(renderStageSkillStub(wf, st, sc)),
				Mode: 0o644,
			}
		}
	}

	// Remove unused stock stage commands and skill stubs for non-stock workflows.
	for _, stockID := range stockActorStages {
		if activeStageIDs[stockID] {
			continue
		}

		delete(out, path.Join(skillSpecFlow, "commands", "spec-"+stockID+".md"))

		stubPrefix := "spec-" + stockID + "/"
		for k := range out {
			if strings.HasPrefix(k, stubPrefix) {
				delete(out, k)
			}
		}
	}
}

// patchStockStageCommand preserves the canonical ## Session and ## Brief sections of a
// stock command file, replacing only the ## Session body when sc.SessionInstructions is
// explicitly set and appending an idempotent workflow configuration block.
func patchStockStageCommand(existing string, wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent, hasContent bool) string {
	doc := strings.ReplaceAll(existing, "\r\n", "\n")

	if sess := strings.TrimSpace(sc.SessionInstructions); sess != "" {
		doc = replaceMarkdownSection(doc, "## Session", sess)
	}

	doc = stripSentinelBlock(doc, stageConfigStart, stageConfigEnd)

	if !hasStageOverlayMetadata(st, sc, hasContent) {
		return ensureTrailingNewline(doc)
	}

	block := renderStockStageOverlayBlock(wf, st, sc)
	if block == "" {
		return ensureTrailingNewline(doc)
	}

	return strings.TrimRight(doc, "\n") + "\n\n" + block + "\n"
}

func hasStageOverlayMetadata(st api.StageDefinition, sc api.WorkflowStageContent, hasContent bool) bool {
	if st.Model != "" || st.Effort != "" || st.DefaultLevel != "" || st.Critic != "" || strings.TrimSpace(st.PromptHint) != "" {
		return true
	}

	if !hasContent {
		return false
	}

	return strings.TrimSpace(sc.Prompt) != "" ||
		strings.TrimSpace(sc.ClarifyGuidance) != "" ||
		strings.TrimSpace(sc.CriticGuidance) != "" ||
		len(sc.Deliverables) > 0 ||
		len(sc.ModelMatrix) > 0
}

func renderStockStageOverlayBlock(wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent) string {
	var b strings.Builder

	b.WriteString(stageConfigStart + "\n")
	fmt.Fprintf(&b, "## Active Workflow Configuration (`%s`)\n\n", wf.ID)

	if st.DefaultLevel != "" {
		fmt.Fprintf(&b, "- **Recommended level:** `%s`\n", st.DefaultLevel)
	}

	if st.Model != "" || st.Effort != "" {
		fmt.Fprintf(&b, "- **Recommended model / effort:** `%s` / `%s`\n", fallbackDash(st.Model), fallbackDash(st.Effort))
	}

	if st.Critic != "" {
		fmt.Fprintf(&b, "- **Fresh critic:** `%s`\n", st.Critic)
	}

	writeModelMatrixMarkdown(&b, sc.ModelMatrix)

	if p := strings.TrimSpace(sc.Prompt); p != "" {
		b.WriteString("\n### Stage Guidance\n\n" + p + "\n")
	} else if hint := strings.TrimSpace(st.PromptHint); hint != "" {
		b.WriteString("\n### Stage Guidance\n\n" + hint + "\n")
	}

	if cg := strings.TrimSpace(sc.ClarifyGuidance); cg != "" {
		b.WriteString("\n### Clarify Guidance\n\n" + cg + "\n")
	}

	if cr := strings.TrimSpace(sc.CriticGuidance); cr != "" {
		b.WriteString("\n### Critic Checklist\n\n" + cr + "\n")
	}

	if len(sc.Deliverables) > 0 {
		b.WriteString("\n### Deliverables\n\n")

		for _, d := range sc.Deliverables {
			if tr := strings.TrimSpace(d); tr != "" {
				fmt.Fprintf(&b, "- %s\n", tr)
			}
		}
	}

	b.WriteString("\n" + stageConfigEnd)

	return b.String()
}

// replaceMarkdownSection replaces the body under heading (e.g. "## Session") up to
// the next level-2 heading ("## "), keeping all other sections intact.
func replaceMarkdownSection(doc, heading, newBody string) string {
	lines := strings.Split(doc, "\n")
	startIdx := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			startIdx = i

			break
		}
	}

	if startIdx < 0 {
		return strings.TrimRight(doc, "\n") + "\n\n" + heading + "\n" + strings.TrimSpace(newBody) + "\n"
	}

	endIdx := len(lines)
	for i := startIdx + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			endIdx = i

			break
		}
	}

	var out []string

	out = append(out, lines[:startIdx+1]...)
	out = append(out, strings.Split(strings.TrimSpace(newBody), "\n")...)

	if endIdx < len(lines) {
		out = append(out, "")
		out = append(out, lines[endIdx:]...)
	}

	return strings.Join(out, "\n")
}

func injectCustomSkillHeader(baseSkillMD string, wf api.WorkflowDefinition, content *api.WorkflowContent) string {
	cleaned := stripSentinelBlock(strings.ReplaceAll(baseSkillMD, "\r\n", "\n"), workflowBannerStart, workflowBannerEnd)

	var banner strings.Builder

	label := wf.Label
	if label == "" {
		label = wf.ID
	}

	banner.WriteString("\n" + workflowBannerStart + "\n")
	fmt.Fprintf(&banner, "> **Active AgentInk Workflow:** `%s` (%s) — generated non-destructively from `.agentink/workflow.json` & `.agentink/spec-flow.yaml`.\n", wf.ID, label)
	banner.WriteString("> Read `references/custom-workflow.md`, `workflow.json`, and `spec-flow.yaml` beside this file for this workspace's exact stage sequence, model/effort tiers, and actor prompts.\n")

	if content != nil && len(content.Rules) > 0 {
		banner.WriteString(">\n> **Workspace rules:**\n")

		for _, r := range content.Rules {
			if tr := strings.TrimSpace(r); tr != "" {
				fmt.Fprintf(&banner, "> - %s\n", tr)
			}
		}
	}

	banner.WriteString(workflowBannerEnd + "\n")

	// Insert right after YAML frontmatter closing fence if present.
	if strings.HasPrefix(cleaned, "---\n") {
		if end := strings.Index(cleaned[4:], "\n---\n"); end >= 0 {
			cut := 4 + end + 5
			rest := strings.TrimLeft(cleaned[cut:], "\n")

			return cleaned[:cut] + banner.String() + "\n" + rest
		}
	}

	return strings.TrimLeft(banner.String(), "\n") + "\n" + strings.TrimLeft(cleaned, "\n")
}

func stripSentinelBlock(doc, startMarker, endMarker string) string {
	for {
		start := strings.Index(doc, startMarker)
		if start < 0 {
			return doc
		}

		afterStart := start + len(startMarker)

		endRel := strings.Index(doc[afterStart:], endMarker)
		if endRel < 0 {
			return doc
		}

		end := afterStart + endRel + len(endMarker)
		if end < len(doc) && doc[end] == '\n' {
			end++
		}

		prefix := strings.TrimRight(doc[:start], "\n")
		suffix := strings.TrimLeft(doc[end:], "\n")

		switch {
		case prefix == "":
			doc = suffix
		case suffix == "":
			doc = prefix + "\n"
		default:
			doc = prefix + "\n\n" + suffix
		}
	}
}

func ensureTrailingNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}

	return s + "\n"
}

func renderStageSkillStub(wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent) string {
	desc := strings.TrimSpace(st.Description)
	if desc == "" {
		desc = strings.TrimSpace(sc.Description)
	}

	if desc == "" {
		desc = fmt.Sprintf("Run the %s stage of workflow %s. Use for $spec-%s requests.", st.Label, wf.ID, st.ID)
	}

	label := st.Label
	if label == "" {
		label = st.ID
	}

	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: spec-%s\ndescription: %q\n---\n\n", st.ID, desc)
	fmt.Fprintf(&b, "# Spec %s\n\n", label)
	b.WriteString("Arguments: `[ID]` from the user's message.\n\n")
	fmt.Fprintf(&b, "Read `../spec-flow/SKILL.md`, then `../spec-flow/commands/spec-%s.md` as the\n", st.ID)
	b.WriteString("full brief. Follow the Codex adapter, shell contract and approval boundaries in\n")
	b.WriteString("the shared skill. Stop after this actor's feedback.\n")

	return b.String()
}

func renderCustomWorkflowMarkdown(wf api.WorkflowDefinition, content *api.WorkflowContent) string {
	var b strings.Builder

	label := wf.Label
	if label == "" {
		label = wf.ID
	}

	fmt.Fprintf(&b, "# Active Workflow: %s (`%s`)\n\n", label, wf.ID)

	if desc := strings.TrimSpace(wf.Description); desc != "" {
		b.WriteString(desc + "\n\n")
	}

	if wf.DefaultLevel != "" {
		fmt.Fprintf(&b, "- **Default level:** `%s`\n", wf.DefaultLevel)
	}

	if wf.ContentFile != "" {
		fmt.Fprintf(&b, "- **Content YAML:** `%s`\n", wf.ContentFile)
	}

	b.WriteByte('\n')

	if content != nil && strings.TrimSpace(content.Overview) != "" {
		b.WriteString("## Overview\n\n")
		b.WriteString(strings.TrimSpace(content.Overview) + "\n\n")
	}

	writeStagesTableMarkdown(&b, wf.Stages)
	writeTransitionsMarkdown(&b, wf.Transitions)
	writeWorkflowContentMarkdown(&b, content)

	return b.String()
}

func writeStagesTableMarkdown(b *strings.Builder, stages []api.StageDefinition) {
	b.WriteString("## Stages\n\n")
	b.WriteString("| Stage | Role | Level | Model / Effort | Critic | Allowed Statuses |\n")
	b.WriteString("|---|---|---|---|---|---|\n")

	for _, st := range stages {
		fmt.Fprintf(b, "| `%s` (%s) | %s | %s | %s | %s | %s |\n",
			st.ID, st.Label, fallbackDash(st.Role), fallbackDash(st.DefaultLevel),
			formatModelEffort(st.Model, st.Effort), fallbackDash(st.Critic), strings.Join(st.AllowedStatuses, ", "))
	}

	b.WriteByte('\n')
}

func formatModelEffort(model, effort string) string {
	m := strings.TrimSpace(model)
	if effort != "" {
		if m != "" {
			return m + " · " + effort
		}

		return effort
	}

	if m == "" {
		return "session"
	}

	return m
}

func writeModelMatrixMarkdown(b *strings.Builder, matrix map[string]api.WorkflowModelTier) {
	if len(matrix) == 0 {
		return
	}

	levels := orderedMatrixLevels(matrix)
	if len(levels) == 0 {
		return
	}

	b.WriteString("\n### Model Matrix\n\n")
	b.WriteString("| Level | Model | Effort |\n")
	b.WriteString("|---|---|---|\n")

	for _, lv := range levels {
		tier := matrix[lv]
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", lv, fallbackDash(tier.Model), fallbackDash(tier.Effort))
	}
}

func orderedMatrixLevels(matrix map[string]api.WorkflowModelTier) []string {
	out := make([]string, 0, len(matrix))
	seen := make(map[string]bool, len(matrix))

	for _, lv := range modelMatrixLevelOrder {
		if tier, ok := matrix[lv]; ok && (strings.TrimSpace(tier.Model) != "" || strings.TrimSpace(tier.Effort) != "") {
			out = append(out, lv)
			seen[lv] = true
		}
	}

	var extras []string

	for lv, tier := range matrix {
		if seen[lv] || (strings.TrimSpace(tier.Model) == "" && strings.TrimSpace(tier.Effort) == "") {
			continue
		}

		extras = append(extras, lv)
	}

	sort.Strings(extras)

	return append(out, extras...)
}

func writeTransitionsMarkdown(b *strings.Builder, transitions []api.TransitionRule) {
	if len(transitions) == 0 {
		return
	}

	b.WriteString("## Transitions & Guards\n\n")

	for _, tr := range transitions {
		guards := "none"
		if len(tr.Guards) > 0 {
			guards = strings.Join(tr.Guards, ", ")
		}

		fmt.Fprintf(b, "- `%s` -> `%s` (guards: %s)\n", tr.From, tr.To, guards)
	}

	b.WriteByte('\n')
}

func writeWorkflowContentMarkdown(b *strings.Builder, content *api.WorkflowContent) {
	if content == nil {
		return
	}

	writeBulletSection(b, "Rules", content.Rules)
	writeBulletSection(b, "Practices", content.Practices)
	writeStageBriefsMarkdown(b, content.Stages)
}

func writeBulletSection(b *strings.Builder, heading string, items []string) {
	if len(items) == 0 {
		return
	}

	fmt.Fprintf(b, "## %s\n\n", heading)

	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}

	b.WriteByte('\n')
}

func writeStageBriefsMarkdown(b *strings.Builder, stages []api.WorkflowStageContent) {
	if len(stages) == 0 {
		return
	}

	b.WriteString("## Stage Briefs\n\n")

	for _, sc := range stages {
		writeOneStageBriefMarkdown(b, sc)
	}
}

func writeOneStageBriefMarkdown(b *strings.Builder, sc api.WorkflowStageContent) {
	title := sc.Title
	if title == "" {
		title = sc.ID
	}

	fmt.Fprintf(b, "### %s (`%s`)\n\n", title, sc.ID)

	if sc.Description != "" {
		b.WriteString(strings.TrimSpace(sc.Description) + "\n\n")
	}

	if sc.SessionInstructions != "" {
		b.WriteString("**Session:**\n\n" + strings.TrimSpace(sc.SessionInstructions) + "\n\n")
	}

	if len(sc.ModelMatrix) > 0 {
		writeModelMatrixMarkdown(b, sc.ModelMatrix)
		b.WriteByte('\n')
	}

	if sc.Prompt != "" {
		b.WriteString("**Instructions:**\n\n" + strings.TrimSpace(sc.Prompt) + "\n\n")
	}

	if sc.ClarifyGuidance != "" {
		b.WriteString("**Clarify (`agentink-cli ask`):** " + strings.TrimSpace(sc.ClarifyGuidance) + "\n\n")
	}

	if sc.CriticGuidance != "" {
		b.WriteString("**Critic:** " + strings.TrimSpace(sc.CriticGuidance) + "\n\n")
	}

	if len(sc.Deliverables) > 0 {
		b.WriteString("**Deliverables:**\n")

		for _, d := range sc.Deliverables {
			fmt.Fprintf(b, "- %s\n", d)
		}

		b.WriteByte('\n')
	}
}

func renderStageCommandMarkdown(wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent) string {
	var b strings.Builder

	writeStageCommandHeader(&b, wf, st, sc)
	writeStageCommandGuidance(&b, st, sc)
	fmt.Fprintf(&b, "## Status Update\n\nMove card via `agentink-cli spec move <ID> %s --note \"...\"` when entering or advancing this stage.\n", st.ID)

	return b.String()
}

func writeStageCommandHeader(b *strings.Builder, wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent) {
	desc := firstNonEmpty(st.Description, sc.Description, fmt.Sprintf("Run stage %s (%s) of workflow %s.", st.Label, st.ID, wf.ID))

	fmt.Fprintf(b, "---\ndescription: %q\nargument-hint: \"[ID]\"\n---\n\n", desc)
	fmt.Fprintf(b, "# /spec-%s `[ID]`\n\n", st.ID)
	fmt.Fprintf(b, "Stage **%s** (`%s`) of workflow **%s** (`%s`).\n\n", st.Label, st.ID, wf.Label, wf.ID)
	fmt.Fprintf(b, "- **Role:** `%s`\n", fallbackDash(st.Role))

	if st.DefaultLevel != "" {
		fmt.Fprintf(b, "- **Recommended level:** `%s`\n", st.DefaultLevel)
	}

	if st.Model != "" || st.Effort != "" {
		fmt.Fprintf(b, "- **Recommended model / effort:** `%s` / `%s`\n", fallbackDash(st.Model), fallbackDash(st.Effort))
	}

	if st.Critic != "" {
		fmt.Fprintf(b, "- **Fresh critic:** `%s`\n", st.Critic)
	}

	if sess := strings.TrimSpace(sc.SessionInstructions); sess != "" {
		b.WriteString("\n## Session\n\n" + sess + "\n")
	}

	if len(sc.ModelMatrix) > 0 {
		writeModelMatrixMarkdown(b, sc.ModelMatrix)
	}
}

func writeStageCommandGuidance(b *strings.Builder, st api.StageDefinition, sc api.WorkflowStageContent) {
	b.WriteString("\n## Instructions\n\n")

	switch {
	case strings.TrimSpace(sc.Prompt) != "":
		b.WriteString(strings.TrimSpace(sc.Prompt) + "\n\n")
	case strings.TrimSpace(st.PromptHint) != "":
		b.WriteString(strings.TrimSpace(st.PromptHint) + "\n\n")
	default:
		fmt.Fprintf(b, "Execute the **%s** stage with cited evidence (`path:line`). Route any owner clarifying or decision questions through `agentink-cli ask --round-id <id> --wait 5m`.\n\n", st.Label)
	}

	if strings.TrimSpace(sc.ClarifyGuidance) != "" {
		b.WriteString("## Clarify Guidance\n\n" + strings.TrimSpace(sc.ClarifyGuidance) + "\n\n")
	}

	if strings.TrimSpace(sc.CriticGuidance) != "" {
		b.WriteString("## Critic Checklist\n\n" + strings.TrimSpace(sc.CriticGuidance) + "\n\n")
	}

	if len(sc.Deliverables) > 0 {
		b.WriteString("## Deliverables\n\n")

		for _, d := range sc.Deliverables {
			fmt.Fprintf(b, "- %s\n", d)
		}

		b.WriteByte('\n')
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}

	return ""
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}

	return s
}
