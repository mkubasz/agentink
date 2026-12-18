package domain

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxPlanTitleRunes   = 160
	maxPlanSummaryBytes = 2000
	planHealthKey       = "health"
)

var planIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Validation and CAS errors for base plan operations (ADR 0020).
var (
	ErrBadPlanID       = errors.New("specflow: invalid plan id")
	ErrBadPlanTitle    = errors.New("specflow: invalid plan title")
	ErrBadPlanHealth   = errors.New("specflow: invalid plan health")
	ErrBadPlanSummary  = errors.New("specflow: plan summary exceeds limit")
	ErrPlanExists      = errors.New("specflow: plan already exists")
	ErrPlanConflict    = errors.New("plan file changed on disk; refresh and retry")
	ErrMissingPlanHash = errors.New("specflow: plan_hash is required")
	ErrMissingHealth   = errors.New("specflow: health is required")
)

// ValidatePlanID verifies a base plan slug matches ^[a-z0-9][a-z0-9-]{0,63}$.
func ValidatePlanID(id string) error {
	if !planIDRe.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrBadPlanID, id)
	}

	return nil
}

// ValidatePlanTitle trims title and verifies it is single-line and 1..160 runes.
func ValidatePlanTitle(title string) (string, error) {
	if strings.ContainsAny(title, "\r\n") {
		return "", ErrBadPlanTitle
	}

	trimmed := strings.TrimSpace(title)
	n := utf8.RuneCountInString(trimmed)

	if n < 1 || n > maxPlanTitleRunes {
		return "", ErrBadPlanTitle
	}

	return trimmed, nil
}

// ValidatePlanHealth accepts empty (auto-computed) or canonical snake_case health values.
func ValidatePlanHealth(health string) error {
	switch health {
	case "", PlanHealthOnTrack, PlanHealthAtRisk, PlanHealthOffTrack:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrBadPlanHealth, health)
	}
}

// ValidatePlanSummary verifies an optional plan summary is at most 2,000 bytes.
func ValidatePlanSummary(summary string) (string, error) {
	if len(summary) > maxPlanSummaryBytes {
		return "", ErrBadPlanSummary
	}

	return strings.TrimSpace(summary), nil
}

// SafeNewFilePath resolves a new relative file path inside projectRoot when
// intermediate directories or the target file do not yet exist. Every existing
// ancestor directory (and the target itself if already a symlink) is resolved
// via EvalSymlinks and verified to stay within EvalSymlinks(projectRoot) (ADR 0020).
func SafeNewFilePath(projectRoot, relPath string) (string, error) {
	clean, err := cleanSafeRelPath(relPath)
	if err != nil {
		return "", err
	}

	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPathEscape, err)
	}

	parts := strings.Split(clean, "/")

	cur, nextIdx, err := resolveExistingAncestors(rootReal, projectRoot, relPath, parts)
	if err != nil {
		return "", err
	}

	target := filepath.Join(append([]string{cur}, parts[nextIdx:]...)...)
	if !isWithinRoot(rootReal, target) || target == rootReal {
		return "", fmt.Errorf("%w: %q resolves outside %q", ErrPathEscape, relPath, projectRoot)
	}

	if err := checkTargetSymlink(rootReal, projectRoot, relPath, target); err != nil {
		return "", err
	}

	return target, nil
}

func resolveExistingAncestors(rootReal, projectRoot, relPath string, parts []string) (string, int, error) {
	cur := rootReal
	nextIdx := 0

	for i := range len(parts) - 1 {
		probe := filepath.Join(cur, parts[i])

		_, lstatErr := os.Lstat(probe)
		if errors.Is(lstatErr, os.ErrNotExist) {
			break
		}

		if lstatErr != nil {
			return "", 0, fmt.Errorf("%w: %w", ErrPathEscape, lstatErr)
		}

		resolved, err := filepath.EvalSymlinks(probe)
		if err != nil {
			return "", 0, fmt.Errorf("%w: %w", ErrPathEscape, err)
		}

		if !isWithinRoot(rootReal, resolved) {
			return "", 0, fmt.Errorf("%w: %q resolves outside %q", ErrPathEscape, relPath, projectRoot)
		}

		cur = resolved
		nextIdx = i + 1
	}

	return cur, nextIdx, nil
}

func checkTargetSymlink(rootReal, projectRoot, relPath, target string) error {
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("%w: %w", ErrPathEscape, err)
	}

	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}

	resolved, evalErr := filepath.EvalSymlinks(target)
	if evalErr != nil || !isWithinRoot(rootReal, resolved) {
		return fmt.Errorf("%w: %q symlink resolves outside %q", ErrPathEscape, relPath, projectRoot)
	}

	return nil
}

func cleanSafeRelPath(relPath string) (string, error) {
	if relPath == "" || strings.HasPrefix(relPath, "/") || strings.ContainsAny(relPath, "\\:\x00") {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	for _, seg := range strings.Split(relPath, "/") {
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
		}
	}

	clean := path.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	return clean, nil
}

func isWithinRoot(rootReal, candidate string) bool {
	return candidate == rootReal || strings.HasPrefix(candidate, rootReal+string(filepath.Separator))
}

// RenderNewPlanMarkdown renders a new base plan markdown file with YAML
// frontmatter, H1 title, optional summary, <!-- spec-queue -->, and ## Progress.
func RenderNewPlanMarkdown(title, health, summary string) ([]byte, error) {
	cleanTitle, err := ValidatePlanTitle(title)
	if err != nil {
		return nil, err
	}

	if err := ValidatePlanHealth(health); err != nil {
		return nil, err
	}

	cleanSummary, err := ValidatePlanSummary(summary)
	if err != nil {
		return nil, err
	}

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: ")
	b.WriteString(strconv.Quote(cleanTitle))
	b.WriteByte('\n')

	if health != "" {
		b.WriteString("health: ")
		b.WriteString(health)
		b.WriteByte('\n')
	}

	b.WriteString("---\n\n# ")
	b.WriteString(cleanTitle)
	b.WriteString("\n\n")

	if cleanSummary != "" {
		b.WriteString(cleanSummary)
		b.WriteString("\n\n")
	}

	b.WriteString("<!-- spec-queue -->\n\n## Progress\n")

	return []byte(b.String()), nil
}

// RewritePlanHealthFrontmatter updates, inserts, or removes the YAML frontmatter
// health key while leaving every byte of the markdown body untouched (ADR 0020).
func RewritePlanHealthFrontmatter(data []byte, health string) ([]byte, error) {
	if err := ValidatePlanHealth(health); err != nil {
		return nil, err
	}

	text := string(data)

	hasFM, nl, fmLines, closingNL, body, err := splitFrontmatterRaw(text)
	if err != nil {
		return nil, err
	}

	if !hasFM {
		if health == "" {
			return append([]byte(nil), data...), nil
		}

		prefix := fmFence + nl + planHealthKey + ": " + health + nl + fmFence + nl

		return []byte(prefix + text), nil
	}

	updated := rewriteHealthLines(fmLines, health)
	if health == "" && !hasNonBlankLine(updated) {
		return []byte(body), nil
	}

	return []byte(fmFence + nl + strings.Join(updated, nl) + nl + fmFence + closingNL + body), nil
}

func splitFrontmatterRaw(text string) (bool, string, []string, string, string, error) {
	nl := "\n"
	if strings.Contains(text, "\r\n") {
		nl = "\r\n"
	}

	firstNL := strings.IndexByte(text, '\n')
	if firstNL < 0 {
		return false, nl, nil, "", text, nil
	}

	firstLine := strings.TrimSuffix(text[:firstNL], "\r")
	if strings.TrimSpace(firstLine) != fmFence {
		return false, nl, nil, "", text, nil
	}

	if strings.HasSuffix(text[:firstNL], "\r") {
		nl = "\r\n"
	} else {
		nl = "\n"
	}

	var fmLines []string

	pos := firstNL + 1
	for pos <= len(text) {
		nextNL := strings.IndexByte(text[pos:], '\n')

		var (
			lineEnd int
			nextPos int
			hadNL   bool
		)

		if nextNL < 0 {
			lineEnd = len(text)
			nextPos = len(text)
		} else {
			lineEnd = pos + nextNL
			nextPos = lineEnd + 1
			hadNL = true
		}

		rawLine := strings.TrimSuffix(text[pos:lineEnd], "\r")
		if strings.TrimSpace(rawLine) == fmFence {
			closingNL := ""

			if hadNL {
				if strings.HasSuffix(text[pos:lineEnd], "\r") {
					closingNL = "\r\n"
				} else {
					closingNL = "\n"
				}
			}

			return true, nl, fmLines, closingNL, text[nextPos:], nil
		}

		fmLines = append(fmLines, rawLine)

		if !hadNL {
			break
		}

		pos = nextPos
	}

	return false, nl, nil, "", "", errors.New("specflow: unterminated YAML frontmatter")
}

func rewriteHealthLines(fmLines []string, health string) []string {
	out := make([]string, 0, len(fmLines)+1)
	replaced := false

	for _, line := range fmLines {
		if isTopLevelKey(line, planHealthKey) {
			if health != "" && !replaced {
				out = append(out, planHealthKey+": "+health)
				replaced = true
			}

			continue
		}

		out = append(out, line)
	}

	if health != "" && !replaced {
		out = append(out, planHealthKey+": "+health)
	}

	return out
}

func isTopLevelKey(line, key string) bool {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return false
	}

	k, _, ok := strings.Cut(line, ":")

	return ok && strings.TrimSpace(k) == key
}

func hasNonBlankLine(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}

	return false
}

// SafeFilePath resolves relPath inside projectRoot, verifying via EvalSymlinks
// that neither the path nor any symlink target escapes projectRoot.
func SafeFilePath(projectRoot, relPath string) (string, error) {
	if relPath == "" || strings.HasPrefix(relPath, "/") || strings.Contains(relPath, "\\") || strings.Contains(relPath, ":") {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	clean := path.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, relPath)
	}

	rootReal, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPathEscape, err)
	}

	candidate := filepath.Join(rootReal, filepath.FromSlash(clean))

	targetReal, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %w", ErrNotFound, err)
		}

		return "", fmt.Errorf("%w: %w", ErrPathEscape, err)
	}

	if targetReal != rootReal && !strings.HasPrefix(targetReal, rootReal+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q resolves outside %q", ErrPathEscape, relPath, projectRoot)
	}

	return targetReal, nil
}

// RewriteFrontmatter updates step, status, updated and tags in YAML frontmatter,
// preserving branch/<btag> and any non-managed custom tags.
func RewriteFrontmatter(data []byte, id, step, status, updated string) ([]byte, error) {
	lines := strings.Split(string(data), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != fmFence {
		return nil, errors.New("specflow: missing YAML frontmatter")
	}

	end := findFrontmatterEnd(lines)
	if end == -1 {
		return nil, errors.New("specflow: unterminated YAML frontmatter")
	}

	branchTag, extraTags := extractBranchAndExtraTags(lines[1:end])
	replacements := []struct {
		prefix string
		line   string
	}{
		{"step:", "step: " + step},
		{"status:", "status: " + status},
		{"updated:", "updated: " + updated},
		{"tags:", "tags: " + formatTagsLine(id, step, branchTag, status, extraTags)},
	}

	seen := make([]bool, len(replacements))
	out := make([]string, 0, len(lines)+4)
	out = append(out, lines[0])

	for _, line := range lines[1:end] {
		replaced := false

		for i, r := range replacements {
			if strings.HasPrefix(line, r.prefix) {
				out = append(out, r.line)
				seen[i] = true
				replaced = true

				break
			}
		}

		if !replaced {
			out = append(out, line)
		}
	}

	for i, r := range replacements {
		if !seen[i] {
			out = append(out, r.line)
		}
	}

	out = append(out, lines[end:]...)

	return []byte(strings.Join(out, "\n")), nil
}

func findFrontmatterEnd(lines []string) int {
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == fmFence {
			return i
		}
	}

	return -1
}

func extractBranchAndExtraTags(fmLines []string) (string, []string) {
	var (
		branchVal    string
		existingTags []string
	)

	for _, line := range fmLines {
		if after, ok := strings.CutPrefix(line, "branch:"); ok {
			branchVal = strings.Trim(strings.TrimSpace(after), `"'`)
		}

		if after, ok := strings.CutPrefix(line, "tags:"); ok {
			existingTags = parseInlineList(after)
		}
	}

	var (
		branchTag string
		extras    []string
	)

	for _, t := range existingTags {
		switch {
		case strings.HasPrefix(t, "spec/"), strings.HasPrefix(t, "step/"), strings.HasPrefix(t, "status/"):
			continue
		case strings.HasPrefix(t, "branch/"):
			branchTag = strings.TrimPrefix(t, "branch/")
		default:
			extras = append(extras, t)
		}
	}

	if branchTag == "" && branchVal != "" {
		branchTag = strings.ReplaceAll(branchVal, "/", "-")
	}

	if branchTag == "" {
		branchTag = "main"
	}

	return branchTag, extras
}

func formatTagsLine(id, step, branchTag, status string, extras []string) string {
	tags := []string{
		"spec/" + id,
		"step/" + step,
		"branch/" + branchTag,
		"status/" + status,
	}
	tags = append(tags, extras...)

	return "[" + strings.Join(tags, ", ") + "]"
}

// AppendLogLine appends "- <line>" under ## Log, ensuring a trailing newline
// and creating ## Log at EOF if absent.
func AppendLogLine(data []byte, line string) []byte {
	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}

	entry := "- " + line + "\n"

	if !hasHeading(text, "## Log") {
		if text != "" && !strings.HasSuffix(text, "\n\n") {
			text += "\n"
		}

		return []byte(text + "## Log\n" + entry)
	}

	return []byte(text + entry)
}

func hasHeading(text, heading string) bool {
	inFence := false

	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
		}

		if !inFence && t == heading {
			return true
		}
	}

	return false
}

// ValidateSingleLineLog rejects empty or multi-line log messages.
func ValidateSingleLineLog(msg string) (string, error) {
	if strings.ContainsAny(msg, "\r\n") {
		return "", ErrMultilineLog
	}

	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return "", ErrEmptyLogMessage
	}

	return trimmed, nil
}

// AtomicWriteFile writes data to a temporary file in the same directory,
// fsyncs it, preserves perm, and renames it atomically onto absPath.
func AtomicWriteFile(absPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(absPath)

	tmp, err := os.CreateTemp(dir, ".ink-spec-*.tmp")
	if err != nil {
		return fmt.Errorf("specflow: create temp: %w", err)
	}

	tmpName := tmp.Name()
	cleanup := true

	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("specflow: write temp: %w", err)
	}

	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("specflow: sync temp: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("specflow: close temp: %w", err)
	}

	if perm == 0 {
		perm = 0o600
	}

	if err := os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("specflow: chmod temp: %w", err)
	}

	if err := os.Rename(tmpName, absPath); err != nil {
		return fmt.Errorf("specflow: rename: %w", err)
	}

	cleanup = false

	return nil
}

// Spec levels (spec-flow): how much of the flow a spec gets.
var specLevels = map[string]bool{"light": true, "medium": true, "high": true}

// ValidateLevel accepts light, medium or high.
func ValidateLevel(level string) error {
	if !specLevels[level] {
		return ErrBadLevel
	}

	return nil
}

// SetLevelField writes `level: <level>` into the frontmatter as flow.sh's
// set_level does: over the level: line, or before branch: when there is none.
func SetLevelField(data []byte, level string) ([]byte, error) {
	lines := strings.Split(string(data), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != fmFence {
		return nil, errors.New("specflow: missing YAML frontmatter")
	}

	end := findFrontmatterEnd(lines)
	if end == -1 {
		return nil, errors.New("specflow: unterminated YAML frontmatter")
	}

	line := "level: " + level

	for i := 1; i < end; i++ {
		if strings.HasPrefix(lines[i], "level:") {
			lines[i] = line

			return []byte(strings.Join(lines, "\n")), nil
		}
	}

	for i := 1; i < end; i++ {
		if strings.HasPrefix(lines[i], "branch:") {
			out := append(append(append([]string{}, lines[:i]...), line), lines[i:]...)

			return []byte(strings.Join(out, "\n")), nil
		}
	}

	return nil, errors.New("specflow: no branch: line to put level: before")
}
