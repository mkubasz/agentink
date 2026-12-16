package domain

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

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
