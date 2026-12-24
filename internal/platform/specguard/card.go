package specguard

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

const (
	// CardMarker is the line that makes a document a spec.
	CardMarker = "<!-- spec-card -->"
	fence      = "---"
	// maxSpec bounds what is read of one spec.
	maxSpec = 4 << 20
)

// ErrNoSpec means that a folder holds no spec with the id.
var ErrNoSpec = errors.New("specguard: no such spec")

// SpecsDir is where a project keeps its specs: the folder that it names, or the usual one.
func SpecsDir(named string) string {
	if named = strings.TrimSuffix(named, "/"); named != "" {
		return path.Clean(named)
	}

	return "docs/specs"
}

// Card is what a spec says about where it stands.
type Card struct{ ID, Step, Status string }

// ReadCard reads the card of the spec in the file name; it is false for another document.
func ReadCard(name, text string) (Card, bool) {
	if !HasMarker(text, CardMarker) {
		return Card{}, false
	}

	fields, _ := Frontmatter(text)

	c := Card{ID: fields["id"], Step: fields["step"], Status: fields["status"]}
	if c.ID == "" {
		c.ID = strings.TrimSuffix(path.Base(name), ".md")
	}

	return c, true
}

// FindSpec reads the spec with this id from the specs folder of a project, or
// from the archive in it. A link that leaves the project's folder is not followed.
func FindSpec(folder, specsDir, id string) (name, text string, err error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return "", "", fmt.Errorf("specguard: %w", err)
	}

	defer root.Close() //nolint:errcheck // only read from

	for _, dir := range []string{specsDir, path.Join(specsDir, "archive")} {
		d, err := root.Open(dir)
		if err != nil {
			continue
		}

		names, err := d.Readdirnames(-1)
		_ = d.Close()

		if err != nil {
			return "", "", fmt.Errorf("specguard: %w", err)
		}

		for _, n := range names {
			if !strings.HasSuffix(n, ".md") {
				continue
			}

			rel := path.Join(dir, n)

			info, err := root.Stat(rel)
			if err != nil || !info.Mode().IsRegular() || info.Size() > maxSpec {
				continue
			}

			data, err := root.ReadFile(rel)
			if err != nil {
				continue
			}

			if c, ok := ReadCard(rel, string(data)); ok && c.ID == id {
				return rel, string(data), nil
			}
		}
	}

	return "", "", fmt.Errorf("%w: %s in %s", ErrNoSpec, id, folder)
}

// HasMarker reports whether one line of the text is the marker.
func HasMarker(text, marker string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == marker {
			return true
		}
	}

	return false
}

// Frontmatter splits a document into its fields between --- lines and its body.
func Frontmatter(text string) (map[string]string, string) {
	fm := map[string]string{}

	lines := strings.Split(text, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != fence {
		return fm, text
	}

	end := -1

	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == fence {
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
