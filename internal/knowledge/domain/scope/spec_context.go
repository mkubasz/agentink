package scope

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
)

// SpecContext carries compact structured metadata and decision excerpts read
// from a spec card markdown file so the cheap LLM can cluster and link
// decisions with full knowledge of the spec.
type SpecContext struct {
	SpecID        string
	Project       string
	Title         string
	Path          string
	Column        string
	Status        string
	Step          string
	Area          string
	Tags          []string
	Summary       string
	PlanExcerpt   string
	TasksDone     int
	TasksTotal    int
	ADRs          []string
	SpecDecisions []duckindex.EnrichmentCandidate
}

var (
	adrRefRe         = regexp.MustCompile(`\bADR\s*0*([0-9]{1,4})\b|docs/adr/([0-9]{4}[a-z0-9-]*\.md)`)
	decisionBulletRe = regexp.MustCompile(`^\s*-\s+(?:\*\*)?([DQ][0-9A-Za-z_-]+)(?:\*\*)?\s*(?:\(([^)]+)\))?\s*(?:—|--|-|:|→)\s*(.+)$`)
	clarifyHeadingRe = regexp.MustCompile(`^###\s+(Q[0-9A-Za-z_-]+)\.\s*(.+)$`)
	clarifyAnswerRe  = regexp.MustCompile(`^\*\*Answer:\*\*\s*(.+)$`)
	choiceArrowSplit = regexp.MustCompile(`\s*→\s*`)
	choicePrefixRe   = regexp.MustCompile(`^([A-Z])\b(?:\s*[,—–:-]\s*|\s+)?(.*)$`)
)

// ExtractSpecContext reads a spec markdown file from repoPath + spec.Path (if
// present) and extracts its summary, plan overview, referenced ADRs, and any
// documented decisions (from ## Decisions and answered ## Clarify sections).
func ExtractSpecContext(repoPath string, spec api.SpecSummary) SpecContext {
	sc := SpecContext{
		SpecID:     spec.ID,
		Project:    spec.Project,
		Title:      spec.Title,
		Path:       spec.Path,
		Column:     spec.Column,
		Status:     spec.Status,
		Step:       spec.Step,
		Area:       spec.Area,
		Tags:       append([]string(nil), spec.Tags...),
		Summary:    strings.TrimSpace(spec.Summary),
		TasksDone:  spec.TasksDone,
		TasksTotal: spec.TasksTotal,
	}

	if strings.TrimSpace(repoPath) == "" || strings.TrimSpace(spec.Path) == "" {
		return sc
	}

	raw, err := readInRepo(repoPath, spec.Path)
	if err != nil {
		return sc
	}

	text := string(raw)
	if sc.Summary == "" {
		sc.Summary = kdomain.ClipStr(extractMarkdownSection(text, "Summary"), 600)
	}

	planBody := extractMarkdownSection(text, "Plan")
	sc.PlanExcerpt = kdomain.ClipStr(compactPlanExcerpt(planBody), 900)
	sc.ADRs = extractADRRefs(text)
	sc.SpecDecisions = extractSpecMarkdownDecisions(spec.Project, spec.ID, spec.Area, spec.Tags, text)

	return sc
}

// readInRepo reads a repo-relative file and refuses a path or symlink that
// leaves repoPath (while allowing intra-repo absolute symlinks): the text ends
// up in reports and in prompts to AI providers.
func readInRepo(repoPath, relPath string) ([]byte, error) {
	cleanedRel := filepath.FromSlash(strings.TrimSpace(relPath))
	if cleanedRel == "" || filepath.IsAbs(cleanedRel) {
		return nil, fmt.Errorf("knowledge: spec path %q must be relative", relPath)
	}

	rootReal, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return nil, fmt.Errorf("knowledge: resolve repo root: %w", err)
	}

	rootAbs, err := filepath.Abs(rootReal)
	if err != nil {
		return nil, fmt.Errorf("knowledge: abs repo root: %w", err)
	}

	candidate := filepath.Join(rootAbs, cleanedRel)

	targetReal, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return nil, fmt.Errorf("knowledge: resolve spec path: %w", err)
	}

	targetAbs, err := filepath.Abs(targetReal)
	if err != nil {
		return nil, fmt.Errorf("knowledge: abs spec path: %w", err)
	}

	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("knowledge: spec path %q escapes repository root", relPath)
	}

	raw, err := os.ReadFile(targetAbs) //nolint:gosec // symlink-resolved path verified inside repo root
	if err != nil {
		return nil, fmt.Errorf("knowledge: read spec: %w", err)
	}

	return raw, nil
}

// MergeSpecCandidates combines Inbox question candidates with documented spec
// markdown decisions for the same spec, deduplicating by question ID or title
// so specs whose decisions live in markdown (e.g. INK-1) still get a rich graph.
func MergeSpecCandidates(inbox []duckindex.EnrichmentCandidate, specCtx *SpecContext) []duckindex.EnrichmentCandidate {
	if specCtx == nil || len(specCtx.SpecDecisions) == 0 {
		return inbox
	}

	out := make([]duckindex.EnrichmentCandidate, 0, len(inbox)+len(specCtx.SpecDecisions))
	seenID := make(map[string]struct{}, len(inbox))
	seenTitle := make(map[string]struct{}, len(inbox))

	for _, c := range inbox {
		if c.SourceKind == "" {
			c.SourceKind = "question"
		}

		out = append(out, c)
		seenID[c.QuestionID] = struct{}{}
		seenTitle[kdomain.NormalizeSlug(c.Title)] = struct{}{}
	}

	for _, sd := range specCtx.SpecDecisions {
		if _, ok := seenID[sd.QuestionID]; ok {
			continue
		}

		// If the spec line explicitly cites an Inbox question ULID already present, skip duplicate.
		if sd.RoundID != "" {
			if _, ok := seenID[sd.RoundID]; ok {
				continue
			}
		}

		if slug := kdomain.NormalizeSlug(sd.Title); slug != "" {
			if _, ok := seenTitle[slug]; ok {
				continue
			}

			seenTitle[slug] = struct{}{}
		}

		seenID[sd.QuestionID] = struct{}{}
		out = append(out, sd)
	}

	return out
}

// FormatPromptContext renders compact spec metadata for cheap-LLM prompts.
func (sc *SpecContext) FormatPromptContext() string {
	if sc == nil || strings.TrimSpace(sc.SpecID) == "" {
		return ""
	}

	var sb strings.Builder

	fmt.Fprintf(&sb, "Spec: %s — %s\n", sc.SpecID, sc.Title)
	fmt.Fprintf(&sb, "Stage: column=%s step=%s status=%s tasks=%d/%d\n",
		kdomain.FirstNonEmpty(sc.Column, "unknown"), kdomain.FirstNonEmpty(sc.Step, "unknown"),
		kdomain.FirstNonEmpty(sc.Status, "unknown"), sc.TasksDone, sc.TasksTotal)

	if sc.Area != "" {
		sb.WriteString("Area: " + sc.Area + "\n")
	}

	if len(sc.ADRs) > 0 {
		sb.WriteString("Referenced ADRs: " + strings.Join(sc.ADRs, ", ") + "\n")
	}

	if sc.Summary != "" {
		sb.WriteString("Summary: " + kdomain.ClipStr(sc.Summary, 550) + "\n")
	}

	if sc.PlanExcerpt != "" {
		sb.WriteString("Plan highlights: " + kdomain.ClipStr(sc.PlanExcerpt, 700) + "\n")
	}

	return strings.TrimSpace(sb.String())
}

func extractMarkdownSection(md, heading string) string {
	lines := strings.Split(md, "\n")
	target := strings.ToLower(strings.TrimSpace(heading))

	var (
		inSection bool
		buf       []string
	)

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			secName := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			// Match exact heading or heading with parenthetical qualifier like "Decisions (Clarify round ...)"
			if secName == target || strings.HasPrefix(secName, target+" ") || strings.HasPrefix(secName, target+"(") {
				inSection = true

				continue
			}

			if inSection {
				break
			}
		}

		if inSection {
			buf = append(buf, line)
		}
	}

	return strings.TrimSpace(strings.Join(buf, "\n"))
}

func compactPlanExcerpt(plan string) string {
	if plan == "" {
		return ""
	}

	lines := strings.Split(plan, "\n")
	kept := make([]string, 0, 12)

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "|") {
			continue
		}

		kept = append(kept, kdomain.ClipStr(line, 180))
		if len(kept) >= 10 {
			break
		}
	}

	return strings.Join(kept, " | ")
}

func extractADRRefs(md string) []string {
	matches := adrRefRe.FindAllStringSubmatch(md, -1)
	seen := make(map[string]struct{})
	out := make([]string, 0, len(matches))

	for _, m := range matches {
		label := ""
		if m[1] != "" {
			label = fmt.Sprintf("ADR-%04s", m[1])
		} else if m[2] != "" {
			label = m[2]
		}

		if label == "" {
			continue
		}

		if _, dup := seen[label]; dup {
			continue
		}

		seen[label] = struct{}{}
		out = append(out, label)

		if len(out) >= 10 {
			break
		}
	}

	return out
}

func extractSpecMarkdownDecisions(project, specID, area string, tags []string, md string) []duckindex.EnrichmentCandidate {
	out := make([]duckindex.EnrichmentCandidate, 0)
	seenCode := make(map[string]struct{})

	// 1. Parse ## Decisions bullet lines (e.g. "- D0 — Fork or clean room? → A, clean room — owner, 2026-11-01")
	decSection := extractMarkdownSection(md, "Decisions")
	for _, raw := range strings.Split(decSection, "\n") {
		m := decisionBulletRe.FindStringSubmatch(raw)
		if len(m) < 4 {
			continue
		}

		code := strings.TrimSpace(m[1])
		citedID := strings.Trim(strings.TrimSpace(m[2]), "`")

		rest := strings.TrimSpace(m[3])
		if code == "" || rest == "" {
			continue
		}

		if _, dup := seenCode[strings.ToUpper(code)]; dup {
			continue
		}

		seenCode[strings.ToUpper(code)] = struct{}{}

		title, answer := splitDecisionTitleAnswer(code, rest)
		choice, label := splitChoiceAndLabel(answer)

		out = append(out, duckindex.EnrichmentCandidate{
			QuestionID:   fmt.Sprintf("spec:%s:%s", specID, code),
			Project:      project,
			SourceKind:   "spec_doc",
			Kind:         "decision",
			Title:        title,
			Body:         rest,
			Area:         area,
			SpecID:       specID,
			RoundID:      citedID, // used for deduplicating against Inbox question ULIDs
			Tags:         append([]string(nil), tags...),
			Status:       "confirmed",
			AnswerChoice: choice,
			AnswerLabel:  label,
			AnswerWords:  answer,
		})
	}

	// 2. If ## Decisions was empty, also parse answered ### Qn. blocks under ## Clarify.
	if len(out) == 0 {
		clarify := extractMarkdownSection(md, "Clarify")

		var curCode, curTitle string

		for _, raw := range strings.Split(clarify, "\n") {
			line := strings.TrimSpace(raw)
			if hm := clarifyHeadingRe.FindStringSubmatch(line); len(hm) >= 3 {
				curCode = strings.TrimSpace(hm[1])
				curTitle = strings.TrimSpace(hm[2])

				continue
			}

			if curCode != "" {
				if am := clarifyAnswerRe.FindStringSubmatch(line); len(am) >= 2 {
					ans := strings.TrimSpace(am[1])
					choice, label := splitChoiceAndLabel(ans)
					out = append(out, duckindex.EnrichmentCandidate{
						QuestionID:   fmt.Sprintf("spec:%s:%s", specID, curCode),
						Project:      project,
						SourceKind:   "spec_doc",
						Kind:         "decision",
						Title:        fmt.Sprintf("%s: %s", curCode, curTitle),
						Body:         ans,
						Area:         area,
						SpecID:       specID,
						Tags:         append([]string(nil), tags...),
						Status:       "confirmed",
						AnswerChoice: choice,
						AnswerLabel:  label,
						AnswerWords:  ans,
					})
					curCode = ""
					curTitle = ""
				}
			}
		}
	}

	return out
}

func splitDecisionTitleAnswer(code, rest string) (string, string) {
	parts := choiceArrowSplit.Split(rest, 2)
	if len(parts) == 2 {
		left := strings.Trim(strings.TrimSpace(parts[0]), "*:")

		right := strings.TrimSpace(parts[1])
		if left != "" {
			return fmt.Sprintf("%s: %s", code, left), right
		}

		return code, right
	}

	return fmt.Sprintf("%s: %s", code, kdomain.ClipStr(rest, 120)), rest
}

func splitChoiceAndLabel(answer string) (string, string) {
	ans := strings.TrimSpace(answer)
	if m := choicePrefixRe.FindStringSubmatch(ans); len(m) >= 3 {
		choice := strings.TrimSpace(m[1])

		rest := strings.TrimSpace(m[2])
		if rest == "" {
			return choice, ans
		}

		return choice, rest
	}

	return "", ans
}
