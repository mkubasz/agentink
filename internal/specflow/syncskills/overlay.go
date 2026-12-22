package syncskills

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// BuildCustomSkillFS builds an in-memory fs.FS overlaid on top of base embedded
// skills, embedding the user's active WorkflowDefinition and WorkflowContent YAML
// plus rendered per-stage command briefs and a customized spec-flow/SKILL.md so
// `agentink-cli spec sync` refreshes agent skills from the user's own workflow rather than
// clobbering them with stock markdown.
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

	for _, st := range wf.Stages {
		if st.Terminal || st.Role == "backlog" || st.Role == "done" {
			continue
		}

		sc, hasContent := stageContentByID[st.ID]
		cmdPath := path.Join(skillSpecFlow, "commands", "spec-"+st.ID+".md")
		_, existsInStock := out[cmdPath]

		if !shouldRenderStageCommand(wf.ID, st, hasContent, existsInStock) {
			continue
		}

		out[cmdPath] = &fstest.MapFile{
			Data: []byte(renderStageCommandMarkdown(wf, st, sc, existsInStock)),
			Mode: 0o644,
		}
	}
}

func shouldRenderStageCommand(wfID string, st api.StageDefinition, hasContent, existsInStock bool) bool {
	if !existsInStock {
		return true
	}

	if wfID == skillSpecFlow && !hasContent && st.PromptHint == "" {
		return false
	}

	return hasContent || st.PromptHint != "" || st.Model != "" || st.Effort != "" || st.DefaultLevel != ""
}

func injectCustomSkillHeader(baseSkillMD string, wf api.WorkflowDefinition, content *api.WorkflowContent) string {
	var banner strings.Builder

	label := wf.Label
	if label == "" {
		label = wf.ID
	}

	fmt.Fprintf(&banner, "\n> **Active AgentInk Workflow:** `%s` (%s) — generated non-destructively from `.agentink/workflow.json` & `.agentink/spec-flow.yaml`.\n", wf.ID, label)
	banner.WriteString("> Read `references/custom-workflow.md`, `workflow.json`, and `spec-flow.yaml` beside this file for this workspace's exact stage sequence, model/effort tiers, and actor prompts.\n")

	if content != nil && len(content.Rules) > 0 {
		banner.WriteString(">\n> **Workspace rules:**\n")

		for _, r := range content.Rules {
			if tr := strings.TrimSpace(r); tr != "" {
				fmt.Fprintf(&banner, "> - %s\n", tr)
			}
		}
	}

	banner.WriteByte('\n')

	// Insert right after YAML frontmatter closing fence if present.
	if strings.HasPrefix(baseSkillMD, "---\n") {
		if end := strings.Index(baseSkillMD[4:], "\n---\n"); end >= 0 {
			cut := 4 + end + 5

			return baseSkillMD[:cut] + banner.String() + baseSkillMD[cut:]
		}
	}

	return banner.String() + baseSkillMD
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

func renderStageCommandMarkdown(wf api.WorkflowDefinition, st api.StageDefinition, sc api.WorkflowStageContent, _ bool) string {
	var b strings.Builder

	desc := st.Description
	if desc == "" {
		desc = sc.Description
	}

	if desc == "" {
		desc = fmt.Sprintf("Run stage %s (%s) of workflow %s.", st.Label, st.ID, wf.ID)
	}

	fmt.Fprintf(&b, "---\ndescription: %q\nargument-hint: \"[ID]\"\n---\n\n", desc)
	fmt.Fprintf(&b, "# /spec-%s `[ID]`\n\n", st.ID)
	fmt.Fprintf(&b, "Stage **%s** (`%s`) of workflow **%s** (`%s`).\n\n", st.Label, st.ID, wf.Label, wf.ID)

	fmt.Fprintf(&b, "- **Role:** `%s`\n", fallbackDash(st.Role))

	if st.DefaultLevel != "" {
		fmt.Fprintf(&b, "- **Recommended level:** `%s`\n", st.DefaultLevel)
	}

	if st.Model != "" || st.Effort != "" {
		fmt.Fprintf(&b, "- **Recommended model / effort:** `%s` / `%s`\n", fallbackDash(st.Model), fallbackDash(st.Effort))
	}

	if st.Critic != "" {
		fmt.Fprintf(&b, "- **Fresh critic:** `%s`\n", st.Critic)
	}

	b.WriteString("\n## Instructions\n\n")

	switch {
	case strings.TrimSpace(sc.Prompt) != "":
		b.WriteString(strings.TrimSpace(sc.Prompt) + "\n\n")
	case strings.TrimSpace(st.PromptHint) != "":
		b.WriteString(strings.TrimSpace(st.PromptHint) + "\n\n")
	default:
		fmt.Fprintf(&b, "Execute the **%s** stage with cited evidence (`path:line`). Route any owner clarifying or decision questions through `agentink-cli ask --round-id <id> --wait 5m`.\n\n", st.Label)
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
			fmt.Fprintf(&b, "- %s\n", d)
		}

		b.WriteByte('\n')
	}

	fmt.Fprintf(&b, "## Status Update\n\nMove card via `agentink-cli spec move <ID> %s --note \"...\"` when entering or advancing this stage.\n", st.ID)

	return b.String()
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}

	return s
}
