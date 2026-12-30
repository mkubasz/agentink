package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/runtime"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// MaxSkillItems caps the number of read-first skill/doc pointers injected per mission.
const MaxSkillItems = 16

// SkillRuleMatch defines optional match criteria for a skill/doc rule.
type SkillRuleMatch struct {
	ProjectTypes []string `json:"project_types,omitempty"`
	ProjectTags  []string `json:"project_tags,omitempty"`
	Workflows    []string `json:"workflows,omitempty"`
	Tags         []string `json:"tags,omitempty"`
}

// SkillRuleItem is one configured skill or repo-doc entry.
type SkillRuleItem struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Label  string `json:"label,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// SkillRule is one operator rule in skills.json.
type SkillRule struct {
	ID    string          `json:"id"`
	Label string          `json:"label,omitempty"`
	Match SkillRuleMatch  `json:"match,omitempty"`
	Items []SkillRuleItem `json:"items"`
}

// SkillMatchContext carries the project and mission attributes evaluated against rules.
type SkillMatchContext struct {
	ProjectPath string
	ProjectType string
	ProjectTags []string
	Workflow    string
	Tags        []string
}

// SkillsCatalog resolves operator rules into bounded, symlink-contained read-first pointers.
type SkillsCatalog struct {
	rules      []SkillRule
	skillRoots []string
}

// EmptySkillsCatalog returns a catalog with zero rules.
func EmptySkillsCatalog(skillRoots []string) *SkillsCatalog {
	return &SkillsCatalog{skillRoots: cleanRoots(skillRoots)}
}

// LoadSkills loads operator skill/doc rules from path validated by contracts/skills.schema.json.
// When path is empty or missing on disk, an empty catalog is returned.
func LoadSkills(filePath string, skillRoots []string) (*SkillsCatalog, error) {
	if strings.TrimSpace(filePath) == "" {
		return EmptySkillsCatalog(skillRoots), nil
	}

	info, err := os.Stat(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return EmptySkillsCatalog(skillRoots), nil
		}

		return nil, fmt.Errorf("%w: stat: %w", runtime.ErrInvalidSkillsCfg, err)
	}

	if info.Size() > maxConfigBytes {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", runtime.ErrInvalidSkillsCfg, maxConfigBytes)
	}

	raw, err := os.ReadFile(filePath) //nolint:gosec // operator-configured skills.json path
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", runtime.ErrInvalidSkillsCfg, err)
	}

	return ParseSkillsJSON(raw, skillRoots)
}

// ParseSkillsJSON validates and constructs a SkillsCatalog from raw JSON bytes.
func ParseSkillsJSON(raw []byte, skillRoots []string) (*SkillsCatalog, error) {
	if err := contracts.Validate(contracts.Skills, raw); err != nil {
		return nil, fmt.Errorf("%w: %w", runtime.ErrInvalidSkillsCfg, err)
	}

	var doc struct {
		Rules []SkillRule `json:"rules"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", runtime.ErrInvalidSkillsCfg, err)
	}

	return &SkillsCatalog{
		rules:      doc.Rules,
		skillRoots: cleanRoots(skillRoots),
	}, nil
}

// Resolve evaluates rules deterministically against ctx, enforces symlink containment
// and the 16-item cap, collects warnings for missing/rejected paths, and renders
// a compact read-first pointer preamble.
func (c *SkillsCatalog) Resolve(ctx SkillMatchContext) ([]api.SkillPreviewItem, []string, string) {
	if c == nil || len(c.rules) == 0 {
		return []api.SkillPreviewItem{}, nil, ""
	}

	items := make([]api.SkillPreviewItem, 0, MaxSkillItems)
	seen := map[string]struct{}{}

	var (
		warnings  []string
		truncated bool
	)

	for _, rule := range c.rules {
		if !ruleMatches(rule.Match, ctx) {
			continue
		}

		for _, entry := range rule.Items {
			resolved, warn := c.resolveEntry(rule.ID, entry, ctx.ProjectPath)
			if warn != "" {
				warnings = append(warnings, warn)

				continue
			}

			key := resolved.Kind + "\x00" + resolved.Path
			if _, dup := seen[key]; dup {
				continue
			}

			if len(items) >= MaxSkillItems {
				truncated = true

				continue
			}

			seen[key] = struct{}{}

			items = append(items, resolved)
		}
	}

	if truncated {
		warnings = append(warnings, fmt.Sprintf("skill/doc list capped at %d items", MaxSkillItems))
	}

	return items, warnings, FormatSkillPreamble(items)
}

// FormatSkillPreamble formats resolved items into a compact read-first pointer block.
func FormatSkillPreamble(items []api.SkillPreviewItem) string {
	if len(items) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("Read first (project context):\n")

	for _, it := range items {
		b.WriteString("- [")
		b.WriteString(it.Kind)
		b.WriteString("] ")
		b.WriteString(it.Path)

		if it.Label != "" {
			b.WriteString(" — ")
			b.WriteString(it.Label)
		}

		if it.Reason != "" {
			b.WriteString(" (")
			b.WriteString(it.Reason)
			b.WriteString(")")
		}

		b.WriteByte('\n')
	}

	return strings.TrimRight(b.String(), "\n")
}

// InjectPreamble prepends preamble ahead of prompt (for both live launch and Copy fallback).
func InjectPreamble(preamble, prompt string) string {
	p := strings.TrimSpace(preamble)
	body := strings.TrimSpace(prompt)

	if p == "" {
		return body
	}

	if body == "" {
		return p
	}

	return p + "\n\n" + body
}

// MissionProtocolContext describes the project, directory, spec, and workflow
// context injected into the AgentInk mission preamble for coding agents.
type MissionProtocolContext struct {
	ProjectName string
	ProjectSlug string
	Cwd         string
	SpecsDir    string
	SpecID      string
	Workflow    string
	// Modules is the ready block about the project's modules, under the
	// workspace line; empty for a project with nothing marked.
	Modules string
}

// ModuleContext is what the owner's module map adds to a mission prompt
// (INK-17). Full also describes the paths in other projects, Brief does not;
// both are empty when there is nothing to say.
type ModuleContext struct {
	Full     string
	Brief    string
	Remote   string // Full for a registered machine, where the map cannot be printed
	Warnings []string
}

// MissionProtocolPreamble returns a concise protocol block instructing coding
// agents launched by AgentInk about the target project/working directory,
// routing owner questions through `agentink-cli ask`, and starting the chosen workflow
// (e.g. `spec-flow` so a spec card appears on the Quest Board).
func MissionProtocolPreamble(ctx MissionProtocolContext) string {
	var b strings.Builder
	b.WriteString("AgentInk mission protocol:\n")

	writeProjectContextLine(&b, ctx)

	if modules := strings.TrimRight(ctx.Modules, "\n"); modules != "" {
		b.WriteString(modules + "\n")
	}

	writeInboxProtocolLine(&b, ctx.ProjectSlug, ctx.SpecID)
	writeWorkflowProtocolLine(&b, ctx)
	b.WriteString("- When your task is complete and your git working tree is clean, run `agentink-cli mission finish` so queued dependent missions can start cleanly.\n")

	return strings.TrimRight(b.String(), "\n")
}

func writeProjectContextLine(b *strings.Builder, ctx MissionProtocolContext) {
	slug := strings.TrimSpace(ctx.ProjectSlug)
	name := strings.TrimSpace(ctx.ProjectName)
	cwd := strings.TrimSpace(ctx.Cwd)

	if slug == "" && cwd == "" {
		return
	}

	b.WriteString("- Target workspace: ")

	switch {
	case name != "" && slug != "" && !strings.EqualFold(name, slug):
		fmt.Fprintf(b, "project %s (%s)", name, slug)
	case slug != "":
		fmt.Fprintf(b, "project %s", slug)
	case name != "":
		fmt.Fprintf(b, "project %s", name)
	default:
		b.WriteString("standalone")
	}

	if cwd != "" {
		fmt.Fprintf(b, " · working directory `%s`", cwd)
	}

	b.WriteString(". Work directly in this workspace; do not guess another project.\n")
}

func writeInboxProtocolLine(b *strings.Builder, projectSlug, specID string) {
	var flags strings.Builder
	if slug := strings.TrimSpace(projectSlug); slug != "" {
		flags.WriteString(" --project ")
		flags.WriteString(slug)
	}

	if spec := strings.TrimSpace(specID); spec != "" {
		flags.WriteString(" --spec-id ")
		flags.WriteString(spec)
	}

	fmt.Fprintf(
		b,
		"- For any clarifying or decision question for the owner, ALWAYS use `agentink-cli ask%s --round-id <id> --wait 5m` "+
			"(one --round-id per batch, recommended option first) so it appears in the AgentInk Inbox. "+
			"NEVER use built-in interactive TUI prompts (`ask_question`, `AskUserQuestion`).\n",
		flags.String(),
	)
}

func writeWorkflowProtocolLine(b *strings.Builder, ctx MissionProtocolContext) {
	wf := strings.TrimSpace(ctx.Workflow)
	if wf == "" || strings.EqualFold(wf, "Single Mission") {
		return
	}

	switch strings.ToLower(wf) {
	case "research only":
		b.WriteString("- Workflow mode: Research Only — investigate and report cited findings without editing production code.\n")
	case "code review":
		b.WriteString("- Workflow mode: Code Review — review the relevant diff/files for bugs, risks, and tests without unrequested rewrites.\n")
	case "bug investigation":
		b.WriteString("- Workflow mode: Bug Investigation — reproduce the issue, trace the root cause with path:line citations, and propose or implement a verified fix.\n")
	default:
		specsDir := strings.TrimSpace(ctx.SpecsDir)
		if specsDir == "" {
			specsDir = "docs/specs"
		}

		specID := strings.TrimSpace(ctx.SpecID)
		if specID != "" {
			fmt.Fprintf(
				b,
				"- Workflow: `%s` (Spec `%s`). Follow the `spec-flow` workflow skills, update the spec in `%s/`, "+
					"and record stage transitions with `agentink-cli spec move %s <stage>` so the Quest Board stays in sync.\n",
				wf, specID, specsDir, specID,
			)

			return
		}

		fmt.Fprintf(
			b,
			"- Workflow: `%s`. Start this structured workflow immediately using the `spec-flow` / `spec-new` skill: "+
				"create a new spec file under `%s/`, register it with `agentink-cli spec new <path>`, "+
				"and update its stage with `agentink-cli spec move <ID> <stage>` so it appears on the AgentInk Quest Board.\n",
			wf, specsDir,
		)
	}
}

// MissionInboxPreamble returns a concise protocol block instructing coding
// agents launched by AgentInk to route owner questions through `agentink-cli ask`
// rather than terminal-only interactive dialogs (ask_question / AskUserQuestion).
func MissionInboxPreamble(projectSlug, specID string) string {
	return MissionProtocolPreamble(MissionProtocolContext{
		ProjectSlug: projectSlug,
		SpecID:      specID,
	})
}

// ComposeMissionPreamble combines the AgentInk mission Inbox protocol block
// with an optional resolved skill/doc preamble.
func ComposeMissionPreamble(skillPreamble, projectSlug, specID string) string {
	return InjectPreamble(MissionInboxPreamble(projectSlug, specID), skillPreamble)
}

// ComposeMissionContextPreamble combines the full AgentInk mission protocol
// (workspace, Inbox, and workflow instructions) with an optional resolved skill/doc preamble.
func ComposeMissionContextPreamble(skillPreamble string, ctx MissionProtocolContext) string {
	return InjectPreamble(MissionProtocolPreamble(ctx), skillPreamble)
}

func (c *SkillsCatalog) resolveEntry(ruleID string, entry SkillRuleItem, projectPath string) (api.SkillPreviewItem, string) {
	switch entry.Kind {
	case "doc":
		if _, err := verifyContainedRelPath(projectPath, entry.Path); err != nil {
			return api.SkillPreviewItem{}, fmt.Sprintf("rule %s doc %q skipped: %v", ruleID, entry.Path, err)
		}

		return api.SkillPreviewItem{
			Kind:   "doc",
			Path:   path.Clean(entry.Path),
			Label:  entry.Label,
			Reason: entry.Reason,
			RuleID: ruleID,
		}, ""
	case "skill":
		resolvedPath, err := c.resolveSkillPath(projectPath, entry.Path)
		if err != nil {
			return api.SkillPreviewItem{}, fmt.Sprintf("rule %s skill %q skipped: %v", ruleID, entry.Path, err)
		}

		return api.SkillPreviewItem{
			Kind:   "skill",
			Path:   resolvedPath,
			Label:  entry.Label,
			Reason: entry.Reason,
			RuleID: ruleID,
		}, ""
	default:
		return api.SkillPreviewItem{}, fmt.Sprintf("rule %s unsupported item kind %q", ruleID, entry.Kind)
	}
}

func (c *SkillsCatalog) resolveSkillPath(projectPath, rawPath string) (string, error) {
	if filepath.IsAbs(rawPath) {
		roots := make([]string, 0, len(c.skillRoots)+1)
		roots = append(roots, c.skillRoots...)

		if projectPath != "" {
			roots = append(roots, projectPath)
		}

		for _, root := range roots {
			realPath, err := verifyContainedAbsPath(root, rawPath)
			if err == nil {
				return realPath, nil
			}
		}

		return "", errors.New("path is missing or outside allowed skill roots")
	}

	// Relative skill path: check project root first, then configured skillRoots.
	if projectPath != "" {
		if _, err := verifyContainedRelPath(projectPath, rawPath); err == nil {
			return path.Clean(rawPath), nil
		}
	}

	for _, root := range c.skillRoots {
		realPath, err := verifyContainedRelPath(root, rawPath)
		if err == nil {
			return realPath, nil
		}
	}

	// Ensure any symlink escape is reported clearly.
	if projectPath != "" {
		if _, err := verifyContainedRelPath(projectPath, rawPath); err != nil {
			return "", err
		}
	}

	return "", errors.New("skill file not found inside project or configured skill roots")
}

func verifyContainedRelPath(root, relPath string) (string, error) {
	if root == "" {
		return "", errors.New("empty root directory")
	}

	if relPath == "" || strings.HasPrefix(relPath, "/") || strings.Contains(relPath, "\\") || strings.Contains(relPath, ":") {
		return "", errors.New("path must be relative without backslashes or colons")
	}

	clean := path.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("path escapes root")
	}

	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("root unavailable: %w", err)
	}

	candidate := filepath.Join(rootReal, filepath.FromSlash(clean))

	return verifyCandidateUnderRoot(rootReal, candidate, clean)
}

func verifyContainedAbsPath(root, absPath string) (string, error) {
	if root == "" {
		return "", errors.New("empty root directory")
	}

	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("root unavailable: %w", err)
	}

	return verifyCandidateUnderRoot(rootReal, filepath.Clean(absPath), absPath)
}

func verifyCandidateUnderRoot(rootReal, candidate, display string) (string, error) {
	targetReal, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Walk components via Lstat so dangling symlinks escaping root are flagged as escapes.
			if walkErr := checkLstatEscape(rootReal, candidate); walkErr != nil {
				return "", walkErr
			}

			return "", fmt.Errorf("file not found (%s)", display)
		}

		return "", fmt.Errorf("symlink resolution failed: %w", err)
	}

	if targetReal != rootReal && !strings.HasPrefix(targetReal, rootReal+string(filepath.Separator)) {
		return "", errors.New("symlink escapes allowed root")
	}

	info, err := os.Stat(targetReal)
	if err != nil || info.IsDir() {
		return "", errors.New("target is not a readable regular file")
	}

	return targetReal, nil
}

func checkLstatEscape(rootReal, candidate string) error {
	rel, err := filepath.Rel(rootReal, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("path escapes allowed root")
	}

	cur := rootReal

	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}

		cur = filepath.Join(cur, part)

		stop, err := checkSegmentLstat(rootReal, cur)
		if err != nil {
			return err
		}

		if stop {
			return nil
		}
	}

	return nil
}

func checkSegmentLstat(rootReal, cur string) (bool, error) {
	fi, lerr := os.Lstat(cur)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return true, nil
		}

		return false, fmt.Errorf("lstat failed: %w", lerr)
	}

	if fi.Mode()&os.ModeSymlink == 0 {
		return false, nil
	}

	linkTarget, rerr := os.Readlink(cur)
	if rerr != nil {
		return false, errors.New("unreadable symlink")
	}

	if !filepath.IsAbs(linkTarget) {
		linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
	}

	cleanTarget := filepath.Clean(linkTarget)
	if cleanTarget != rootReal && !strings.HasPrefix(cleanTarget, rootReal+string(filepath.Separator)) {
		return false, errors.New("dangling symlink escapes allowed root")
	}

	return false, nil
}

func ruleMatches(m SkillRuleMatch, ctx SkillMatchContext) bool {
	if len(m.ProjectTypes) > 0 && !containsFold(m.ProjectTypes, ctx.ProjectType) {
		return false
	}

	if len(m.ProjectTags) > 0 && !anyIntersectFold(m.ProjectTags, ctx.ProjectTags) {
		return false
	}

	if len(m.Workflows) > 0 && !containsFold(m.Workflows, ctx.Workflow) {
		return false
	}

	if len(m.Tags) > 0 && !anyIntersectFold(m.Tags, ctx.Tags) {
		return false
	}

	return true
}

func containsFold(list []string, target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}

	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), t) {
			return true
		}
	}

	return false
}

func anyIntersectFold(want, have []string) bool {
	return slices.ContainsFunc(have, func(h string) bool {
		return containsFold(want, h)
	})
}

func cleanRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		t := strings.TrimSpace(r)
		if t != "" {
			out = append(out, filepath.Clean(t))
		}
	}

	return out
}
