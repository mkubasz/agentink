package report

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func pickLang(isPL bool, pl, en string) string {
	if isPL {
		return pl
	}

	return en
}

func renderBusinessReportMarkdown(r api.BusinessReport) string {
	var sb strings.Builder

	isPL := r.Language != "en"

	writeReportSummarySection(&sb, r, isPL)
	writeReportChangesSection(&sb, r.Changes, isPL)
	writeReportArchitectureSection(&sb, r, isPL)
	writeReportDecisionsSection(&sb, r, isPL)
	writeReportOpenQuestionsSection(&sb, r.OpenQuestions, isPL)

	return sb.String()
}

func writeReportSummarySection(sb *strings.Builder, r api.BusinessReport, isPL bool) {
	sb.WriteString("# " + r.Title + "\n\n")

	authorTag := kdomain.FirstNonEmpty(r.AuthorMode, "deterministic")
	if r.AuthorProvider != "" || r.AuthorModel != "" {
		authorTag = strings.TrimSpace(r.AuthorProvider + " / " + r.AuthorModel)
	}

	fmt.Fprintf(sb, "> Generated: `%s` · Engine: `%s` · Author: `%s` · Scope: `%s`\n\n",
		r.GeneratedAt.Format(time.RFC3339), r.Engine, authorTag, r.ScopeLabel)

	sb.WriteString(pickLang(isPL, "## 1. Podsumowanie biznesowe\n\n", "## 1. Executive Summary\n\n"))
	sb.WriteString(r.ExecutiveSummary + "\n\n")

	if len(r.KeyHighlights) > 0 {
		sb.WriteString(pickLang(isPL, "### Kluczowe wnioski\n\n", "### Key Highlights\n\n"))

		for _, h := range r.KeyHighlights {
			sb.WriteString("- " + h + "\n")
		}

		sb.WriteString("\n")
	}

	if len(r.Clusters) > 0 {
		sb.WriteString(pickLang(isPL, "### Klastry decyzji (per spec)\n\n", "### Decision Clusters (per spec)\n\n"))

		for _, cl := range r.Clusters {
			if cl.Summary != "" {
				fmt.Fprintf(sb, "- **%s** (%d) — %s\n", cl.Label, cl.Count, cl.Summary)
			} else {
				fmt.Fprintf(sb, "- **%s** (%d)\n", cl.Label, cl.Count)
			}
		}

		sb.WriteString("\n")
	}
}

func writeReportChangesSection(sb *strings.Builder, ch api.ReportChangeSummary, isPL bool) {
	sb.WriteString(pickLang(isPL, "## 2. Zmiany projektowe\n\n", "## 2. Project Changes\n\n"))
	fmt.Fprintf(sb, "- **Git range:** `%s..%s` (%d commits, +%d / ~%d / -%d files)\n",
		kdomain.FirstNonEmpty(ch.FromRef, "init"), kdomain.FirstNonEmpty(ch.ToRef, "HEAD"),
		ch.CommitCount, ch.FilesAdded, ch.FilesModified, ch.FilesDeleted)

	if len(ch.AddedModules) > 0 {
		sb.WriteString("- **Dodane moduły / Added modules:** " + strings.Join(ch.AddedModules, ", ") + "\n")
	}

	if len(ch.ModifiedModules) > 0 {
		sb.WriteString("- **Zmienione moduły / Modified modules:** " + strings.Join(ch.ModifiedModules, ", ") + "\n")
	}

	if len(ch.AddedADRs) > 0 {
		sb.WriteString("- **Dodane ADR / Added ADRs:** " + strings.Join(ch.AddedADRs, ", ") + "\n")
	}

	if len(ch.RecentCommits) > 0 {
		sb.WriteString("\n### Commity w zakresie\n\n")

		for _, c := range ch.RecentCommits {
			fmt.Fprintf(sb, "- `%s` (%s) — %s\n", c.Hash, c.Date, c.Subject)
		}
	}

	if len(ch.Specs) > 0 {
		sb.WriteString("\n### Status speców\n\n")
		sb.WriteString("| Spec | Tytuł | Etap | Postęp |\n|---|---|---|---|\n")

		for _, s := range ch.Specs {
			fmt.Fprintf(sb, "| `%s` | %s | %s (%s) | %d/%d |\n",
				s.SpecID, strings.ReplaceAll(s.Title, "|", "/"), s.Column, s.Status, s.TasksDone, s.TasksTotal)
		}
	}
}

func writeReportArchitectureSection(sb *strings.Builder, r api.BusinessReport, isPL bool) {
	sb.WriteString(pickLang(isPL,
		"\n## 3. Architektura — Co było vs Co jest (Mermaid)\n\n### Co było (Before)\n\n```mermaid\n",
		"\n## 3. Architecture — Before vs After (Mermaid)\n\n### Before\n\n```mermaid\n",
	))
	sb.WriteString(r.MermaidBefore)
	sb.WriteString("```\n\n")

	sb.WriteString(pickLang(isPL, "### Co jest (After)\n\n```mermaid\n", "### After\n\n```mermaid\n"))
	sb.WriteString(r.MermaidAfter)
	sb.WriteString("```\n\n")

	sb.WriteString(pickLang(isPL, "### Delta zmian architektonicznych\n\n```mermaid\n", "### Architecture Delta\n\n```mermaid\n"))
	sb.WriteString(r.MermaidDelta)
	sb.WriteString("```\n\n")
}

func writeReportDecisionsSection(sb *strings.Builder, r api.BusinessReport, isPL bool) {
	sb.WriteString(pickLang(isPL,
		"## 4. Podjęte decyzje biznesowe i graf wiedzy (DuckPGQ)\n\n",
		"## 4. Business Decisions & Knowledge Graph (DuckPGQ)\n\n",
	))
	sb.WriteString("```mermaid\n" + r.MermaidGraph + "```\n\n")

	if len(r.DecisionGroups) == 0 {
		sb.WriteString(pickLang(isPL,
			"_Brak potwierdzonych decyzji w wybranym zakresie._\n\n",
			"_No confirmed decisions in the selected scope._\n\n",
		))

		return
	}

	for _, g := range r.DecisionGroups {
		fmt.Fprintf(sb, "### `domain:%s` (%d)\n\n", g.Domain, g.Count)

		for _, d := range g.Decisions {
			choiceStr := kdomain.FirstNonEmpty(d.ChoiceLabel, d.OwnerNote, d.Choice)
			fmt.Fprintf(sb, "- **%s** (`impact:%s`, `kind:%s`)\n", d.Title, d.Impact, d.DecisionKind)

			if choiceStr != "" {
				fmt.Fprintf(sb, "  - Decyzja: **%s**", choiceStr)

				if d.Choice != "" && !strings.HasPrefix(choiceStr, d.Choice) {
					fmt.Fprintf(sb, " (`%s`)", d.Choice)
				}

				sb.WriteString("\n")
			}

			if d.BusinessSummary != "" && d.BusinessSummary != choiceStr {
				sb.WriteString("  - Podsumowanie: " + d.BusinessSummary + "\n")
			}

			if len(d.GroupTags) > 0 {
				sb.WriteString("  - Tagi: `" + strings.Join(d.GroupTags, "`, `") + "`\n")
			}

			if len(d.Relations) > 0 {
				sb.WriteString("  - Relacje grafowe: " + strings.Join(d.Relations, "; ") + "\n")
			}
		}

		sb.WriteString("\n")
	}
}

func writeReportOpenQuestionsSection(sb *strings.Builder, openQs []api.MissionResumeQuestion, isPL bool) {
	sb.WriteString(pickLang(isPL, "## 5. Otwarte pytania (do domknięcia)\n\n", "## 5. Open Questions (Pending)\n\n"))

	if len(openQs) == 0 {
		sb.WriteString(pickLang(isPL,
			"_Wszystkie pytania w tym zakresie zostały rozstrzygnięte._\n",
			"_All questions in this scope have been answered._\n",
		))

		return
	}

	for _, q := range openQs {
		crit := ""
		if q.Critical {
			crit = " **[CRITICAL]**"
		}

		fmt.Fprintf(sb, "- `%s` — %s%s _(status: %s)_\n", q.QuestionID, q.Title, crit, q.Status)
	}
}

func saveReportToDocs(repoPath string, report api.BusinessReport) (string, error) {
	realRoot, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", fmt.Errorf("knowledge: resolve repo path: %w", err)
	}

	reportsDir := filepath.Join(realRoot, "docs", "reports")
	if err := os.MkdirAll(reportsDir, 0o750); err != nil {
		return "", fmt.Errorf("knowledge: mkdir docs/reports: %w", err)
	}

	slug := kdomain.FirstNonEmpty(kdomain.NormalizeSlug(kdomain.FirstNonEmpty(report.Project, "workspace")), "workspace")
	specSlug := kdomain.NormalizeSlug(report.SpecID)

	filename := fmt.Sprintf("%s-%s-business-report.md", report.GeneratedAt.Format("2006-01-02"), slug)
	if specSlug != "" {
		filename = fmt.Sprintf("%s-%s-%s-business-report.md", report.GeneratedAt.Format("2006-01-02"), slug, specSlug)
	}

	target := filepath.Join(reportsDir, filename)

	rel, err := filepath.Rel(realRoot, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("knowledge: report target escapes repository root")
	}

	if err := os.WriteFile(target, []byte(report.Markdown), 0o600); err != nil {
		return "", fmt.Errorf("knowledge: write report: %w", err)
	}

	return rel, nil
}
