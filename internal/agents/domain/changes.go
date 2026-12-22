package domain

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Change statuses of one path against the mission's base (INK-13).
const (
	ChangeAdded    = "added"
	ChangeModified = "modified"
	ChangeDeleted  = "deleted"
)

// GitStatusEntry is one changed path from `git status --porcelain=v1 -z
// --no-renames`, relative to the repository root.
type GitStatusEntry struct {
	Path      string
	Status    string
	Untracked bool
}

// ParseGitStatus reads `git status --porcelain=v1 -z --no-renames
// --untracked-files=all` output. Ignored entries and paths added to the index
// and then removed from the working tree (not present on either side) are
// skipped.
func ParseGitStatus(out []byte) []GitStatusEntry {
	var entries []GitStatusEntry

	seen := map[string]int{}

	for rec := range bytes.SplitSeq(out, []byte{0}) {
		if len(rec) < 4 || rec[2] != ' ' {
			continue
		}

		e, ok := statusEntry(rec[0], rec[1], string(rec[3:]))
		if !ok {
			continue
		}

		// A path listed twice (`git rm --cached`: "D " and "??") is still
		// on disk and differs from HEAD in place: one modified row.
		if i, dup := seen[e.Path]; dup {
			entries[i] = GitStatusEntry{Path: e.Path, Status: ChangeModified}

			continue
		}

		seen[e.Path] = len(entries)
		entries = append(entries, e)
	}

	return entries
}

// statusEntry classifies one porcelain XY code; ok is false for entries that
// differ on neither side (ignored, or added and then removed).
func statusEntry(x, y byte, path string) (GitStatusEntry, bool) {
	switch {
	case x == '!' && y == '!', x == 'A' && y == 'D':
		return GitStatusEntry{}, false
	case x == '?' && y == '?':
		return GitStatusEntry{Path: path, Status: ChangeAdded, Untracked: true}, true
	case x == 'A' || x == 'C' || y == 'A':
		return GitStatusEntry{Path: path, Status: ChangeAdded}, true
	case x == 'D' || y == 'D':
		return GitStatusEntry{Path: path, Status: ChangeDeleted}, true
	default:
		return GitStatusEntry{Path: path, Status: ChangeModified}, true
	}
}

// Numstat is the line count of one path from `git diff --numstat`.
type Numstat struct {
	Additions int
	Deletions int
	Binary    bool
}

// ParseNumstat reads `git diff --numstat -z --no-renames` output, keyed by
// repository-relative path; binary files count "-" and are marked Binary.
func ParseNumstat(out []byte) map[string]Numstat {
	stats := map[string]Numstat{}

	for rec := range bytes.SplitSeq(out, []byte{0}) {
		parts := strings.SplitN(string(rec), "\t", 3)
		if len(parts) != 3 || parts[2] == "" {
			continue
		}

		if parts[0] == "-" && parts[1] == "-" {
			stats[parts[2]] = Numstat{Binary: true}

			continue
		}

		add, errA := strconv.Atoi(parts[0])
		del, errD := strconv.Atoi(parts[1])

		if errA != nil || errD != nil {
			continue
		}

		stats[parts[2]] = Numstat{Additions: add, Deletions: del}
	}

	return stats
}

// ParseNameStatus reads `git diff --name-status -z --no-renames` output: the
// change status of each repository-relative path.
func ParseNameStatus(out []byte) map[string]string {
	statuses := map[string]string{}
	fields := strings.Split(string(out), "\x00")

	for i := 0; i+1 < len(fields); i += 2 {
		switch fields[i] {
		case "A":
			statuses[fields[i+1]] = ChangeAdded
		case "D":
			statuses[fields[i+1]] = ChangeDeleted
		default:
			statuses[fields[i+1]] = ChangeModified
		}
	}

	return statuses
}

// AgentTouch says when the mission's agent last wrote one path.
type AgentTouch struct {
	LastSeq int64
	LastAt  time.Time
	Writes  int
}

// writeTools are the file-writing tools whose input names the path written,
// compared in lower case (Claude Code, pi, agy and similar hooks).
var writeTools = map[string]bool{
	"write":        true,
	"edit":         true,
	"multiedit":    true,
	"notebookedit": true,
	"edit_file":    true,
	"write_file":   true,
}

// pathKeyRe finds the first path-naming key in a (possibly clipped) JSON tool
// input: clipping keeps the head and the tail, where these keys are.
var pathKeyRe = regexp.MustCompile(`"(?:file_path|filePath|notebook_path|path|Path)"\s*:\s*("(?:[^"\\]|\\.)*")`)

// AgentTouchedPaths maps repository-relative paths to the mission's finished
// or started Write/Edit tool records that named them. Relative tool paths are
// read against cwd (the mission's folder, inside the repository); roots are
// the repository root and its aliases (a symlink-resolved form), and paths
// outside every root are dropped.
func AgentTouchedPaths(records []api.MissionActivity, cwd string, roots ...string) map[string]AgentTouch {
	touched := map[string]AgentTouch{}

	if len(roots) == 0 {
		return touched
	}

	for _, rec := range records {
		if rec.Kind != api.ActivityToolStart && rec.Kind != api.ActivityToolEnd {
			continue
		}

		if !writeTools[strings.ToLower(rec.Tool)] || rec.Input == nil {
			continue
		}

		rel, ok := relativeToRoots(toolInputPath(rec.Input.Text), cwd, roots)
		if !ok {
			continue
		}

		touch := touched[rel]
		if rec.Seq >= touch.LastSeq {
			touch.LastSeq = rec.Seq
			touch.LastAt = rec.At
		}

		if rec.Kind == api.ActivityToolEnd {
			touch.Writes++
		}

		touched[rel] = touch
	}

	return touched
}

func toolInputPath(input string) string {
	m := pathKeyRe.FindStringSubmatch(input)
	if m == nil {
		return ""
	}

	var path string
	if err := json.Unmarshal([]byte(m[1]), &path); err != nil {
		return ""
	}

	return strings.TrimSpace(path)
}

func relativeToRoots(path, cwd string, roots []string) (string, bool) {
	if path == "" {
		return "", false
	}

	if !filepath.IsAbs(path) {
		if cwd == "" {
			cwd = roots[0]
		}

		path = filepath.Join(cwd, path)
	}

	path = filepath.Clean(path)

	for _, root := range roots {
		if root == "" {
			continue
		}

		rel, err := filepath.Rel(filepath.Clean(root), path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}

		return filepath.ToSlash(rel), true
	}

	return "", false
}
