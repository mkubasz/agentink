package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	specCardMarker  = "<!-- spec-card -->"
	specQueueMarker = "<!-- spec-queue -->"
	fmFence         = "---"
)

// Canonical base plan health values (ADR 0020).
const (
	PlanHealthOnTrack  = "on_track"
	PlanHealthAtRisk   = "at_risk"
	PlanHealthOffTrack = "off_track"
)

var (
	taskLineRe   = regexp.MustCompile(`^\s*-\s+\[([ xX])\]\s+(?:([0-9]+)\.\s+)?(.+)$`)
	queueEntryRe = regexp.MustCompile(`^([0-9]+)\.\s+(.+)$`)
	queueSpecRe  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:\s*(?:—|--|-|:)\s*(.*))?$`)
)

// ParsedSpec is the full in-memory view of one parsed repository spec card.
type ParsedSpec struct {
	Summary      api.SpecSummary
	Tasks        []api.SpecTask
	AgentContext api.SpecAgentContext
}

// SpecHash computes the canonical hex SHA-256 content hash used for CAS writes.
func SpecHash(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// ParseSpecFile parses a markdown file if and only if it carries <!-- spec-card -->.
// Non-card files (README.md, *.contract.md, *.architecture.md) return ok=false.
func ParseSpecFile(project, relPath string, data []byte, archived bool) (ParsedSpec, bool) {
	return ParseSpecFileWithWorkflow(project, relPath, data, archived, DefaultSpecFlowWorkflow())
}

// ParseSpecFileWithWorkflow parses a markdown spec card and resolves its column
// using the supplied workflow definition.
func ParseSpecFileWithWorkflow(project, relPath string, data []byte, archived bool, wf api.WorkflowDefinition) (ParsedSpec, bool) {
	text := string(data)
	if !hasMarkerLine(text, specCardMarker) {
		return ParsedSpec{}, false
	}

	fm, body := parseFrontmatter(text)

	id := fm["id"]
	if id == "" {
		id = strings.TrimSuffix(path.Base(relPath), ".md")
	}

	title := fm["title"]
	if title == "" {
		title = firstHeading(body)
	}

	step := fm["step"]
	status := fm["status"]
	tags := parseInlineList(fm["tags"])

	area := fm["area"]
	if area == "" {
		area = areaFromTags(tags)
	}

	summary := extractSectionSummary(body, "Summary")
	tasks := parseTasks(extractSectionBody(body, "Plan"))
	logLines := parseLogLines(extractSectionBody(body, "Log"))

	doneCount := 0

	for _, t := range tasks {
		if t.Done {
			doneCount++
		}
	}

	hash := SpecHash(data)
	col := ResolveColumn(wf, step, status)

	out := ParsedSpec{
		Summary: api.SpecSummary{
			Project:    project,
			ID:         id,
			Title:      title,
			Path:       relPath,
			Step:       step,
			Status:     status,
			Column:     col,
			Level:      fm["level"],
			Mode:       fm["mode"],
			Branch:     fm["branch"],
			Area:       area,
			Tags:       tags,
			Summary:    summary,
			Updated:    fm["updated"],
			SpecHash:   hash,
			TasksTotal: len(tasks),
			TasksDone:  doneCount,
			Archived:   archived,
		},
		Tasks: tasks,
		AgentContext: api.SpecAgentContext{
			Path:        relPath,
			SpecHash:    hash,
			Vault:       fm["vault"],
			Frontmatter: fm,
			RawMarkdown: text,
			LogLines:    logLines,
		},
	}

	return out, true
}

// ParsePlanFile parses a markdown plan file carrying <!-- spec-queue -->,
// reading optional YAML frontmatter health/title while preferring the first
// markdown H1 heading and computing the raw file's SHA-256 plan_hash (ADR 0020).
func ParsePlanFile(project, relPath string, data []byte) (api.PlanView, bool) {
	text := string(data)
	fm, body := parseFrontmatter(text)

	if !hasMarkerLine(body, specQueueMarker) {
		return api.PlanView{}, false
	}

	planID := strings.TrimSuffix(path.Base(relPath), ".md")

	title := firstHeading(body)
	if title == "" {
		title = fm["title"]
	}

	if title == "" {
		title = planID
	}

	health := fm["health"]
	if ValidatePlanHealth(health) != nil {
		health = ""
	}

	items := parseQueueItems(body)

	return api.PlanView{
		Project:    project,
		ID:         planID,
		Title:      title,
		Path:       relPath,
		Health:     health,
		PlanHash:   SpecHash(data),
		TotalCount: len(items),
		Items:      items,
	}, true
}

func hasMarkerLine(text, marker string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == marker {
			return true
		}
	}

	return false
}

func parseFrontmatter(text string) (map[string]string, string) {
	fm := map[string]string{}

	lines := strings.Split(text, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != fmFence {
		return fm, text
	}

	end := -1

	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == fmFence {
			end = i

			break
		}

		k, v, ok := strings.Cut(lines[i], ":")
		if !ok {
			continue
		}

		key := strings.TrimSpace(k)
		val := parseYAMLScalar(v)

		if key != "" {
			fm[key] = val
		}
	}

	if end == -1 {
		return fm, text
	}

	return fm, strings.Join(lines[end+1:], "\n")
}

func parseYAMLScalar(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, `"`) {
		if end := findQuotedEnd(s, '"'); end > 0 {
			if unq, err := strconv.Unquote(s[:end+1]); err == nil {
				return unq
			}

			return s[1:end]
		}
	}

	if strings.HasPrefix(s, "'") {
		if end := strings.Index(s[1:], "'"); end >= 0 {
			return s[1 : end+1]
		}
	}

	return strings.Trim(stripInlineComment(s), `"'`)
}

func findQuotedEnd(s string, quote byte) int {
	escaped := false

	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false

			continue
		}

		if s[i] == '\\' {
			escaped = true

			continue
		}

		if s[i] == quote {
			return i
		}
	}

	return -1
}

func stripInlineComment(val string) string {
	if strings.HasPrefix(val, "[") {
		return val
	}

	if idx := strings.Index(val, " #"); idx >= 0 {
		return strings.TrimSpace(val[:idx])
	}

	return val
}

func parseInlineList(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}

	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")

	var out []string

	for _, part := range strings.Split(s, ",") {
		p := strings.Trim(strings.TrimSpace(part), `"'`)
		if p != "" {
			out = append(out, p)
		}
	}

	return out
}

func areaFromTags(tags []string) string {
	for _, t := range tags {
		if after, ok := strings.CutPrefix(t, "area/"); ok && after != "" {
			return after
		}
	}

	return ""
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			return strings.TrimSpace(after)
		}
	}

	return ""
}

func extractSectionBody(body, heading string) string {
	lines := strings.Split(body, "\n")
	target := "## " + heading
	inSection := false
	inFence := false

	var out []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}

		if !inFence && trimmed == target {
			inSection = true

			continue
		}

		if !inFence && inSection && strings.HasPrefix(trimmed, "## ") {
			break
		}

		if inSection {
			out = append(out, line)
		}
	}

	return strings.TrimSpace(strings.Join(out, "\n"))
}

func extractSectionSummary(body, heading string) string {
	sec := extractSectionBody(body, heading)
	if sec == "" {
		return ""
	}

	var parts []string

	for _, line := range strings.Split(sec, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			if len(parts) > 0 {
				break
			}

			continue
		}

		parts = append(parts, t)
	}

	return strings.Join(parts, " ")
}

func parseTasks(planBody string) []api.SpecTask {
	if planBody == "" {
		return nil
	}

	var tasks []api.SpecTask

	for _, line := range strings.Split(planBody, "\n") {
		m := taskLineRe.FindStringSubmatch(line)
		if len(m) != 4 {
			continue
		}

		text := strings.TrimSpace(m[3])
		if before, _, ok := strings.Cut(text, " · proved by "); ok {
			text = strings.TrimSpace(before)
		}

		tasks = append(tasks, api.SpecTask{
			Index: len(tasks) + 1,
			Text:  text,
			Done:  m[1] == "x" || m[1] == "X",
		})
	}

	return tasks
}

func parseLogLines(logBody string) []string {
	if logBody == "" {
		return nil
	}

	var out []string

	for _, line := range strings.Split(logBody, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "- ") {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(t, "- ")))
		}
	}

	return out
}

func parseQueueItems(text string) []api.PlanItem {
	lines := strings.Split(text, "\n")
	start := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == specQueueMarker {
			start = i + 1

			break
		}
	}

	if start == -1 {
		return nil
	}

	var items []api.PlanItem

	for i := start; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			if len(items) > 0 {
				break
			}

			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			break
		}

		if m := queueEntryRe.FindStringSubmatch(trimmed); len(m) == 3 {
			items = append(items, parseOneQueueEntry(len(items)+1, m[2]))

			continue
		}

		// Indented continuation line belongs to the previous item (formats.md).
		if len(items) > 0 && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			idx := len(items) - 1
			if items[idx].Note != "" {
				items[idx].Note += " " + trimmed
			} else {
				items[idx].Note = trimmed
			}

			continue
		}

		break
	}

	return items
}

func parseOneQueueEntry(ord int, raw string) api.PlanItem {
	item := api.PlanItem{Ord: ord, Status: "unopened"}
	if m := queueSpecRe.FindStringSubmatch(raw); len(m) == 3 {
		item.SpecID = m[1]

		item.Title = strings.TrimSpace(m[2])
		if item.Title == "" {
			item.Title = m[1]
		}

		return item
	}

	title, note, ok := strings.Cut(raw, " — ")
	if ok {
		item.Title = strings.TrimSpace(title)
		item.Note = strings.TrimSpace(note)
	} else {
		item.Title = strings.TrimSpace(raw)
	}

	return item
}
