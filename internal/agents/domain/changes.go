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

	for rec := range bytes.SplitSeq(out, []byte{0}) {
		if len(rec) < 4 || rec[2] != ' ' {
			continue
		}

		x, y, path := rec[0], rec[1], string(rec[3:])

		switch {
		case x == '!' && y == '!':
			continue
		case x == '?' && y == '?':
			entries = append(entries, GitStatusEntry{Path: path, Status: ChangeAdded, Untracked: true})
		case x == 'A' && y == 'D':
			continue
		case x == 'A' || x == 'C':
			entries = append(entries, GitStatusEntry{Path: path, Status: ChangeAdded})
		case x == 'D' || y == 'D':
			entries = append(entries, GitStatusEntry{Path: path, Status: ChangeDeleted})
		default:
			entries = append(entries, GitStatusEntry{Path: path, Status: ChangeModified})
		}
	}

	return entries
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

// AgentTouch says when the mission's agent last wrote one path.
type AgentTouch struct {
	LastSeq int64
	LastAt  time.Time
	Writes  int
}

// writeTools are the file-writing tools whose input names the path written,
// compared in lower case (Claude Code, pi and similar hooks).
var writeTools = map[string]bool{
	"write":        true,
	"edit":         true,
	"multiedit":    true,
	"notebookedit": true,
}

// pathKeyRe finds the first path-naming key in a (possibly clipped) JSON tool
// input: clipping keeps the head, where these keys come first.
var pathKeyRe = regexp.MustCompile(`"(?:file_path|filePath|notebook_path|path)"\s*:\s*("(?:[^"\\]|\\.)*")`)

// AgentTouchedPaths maps repository-relative paths to the mission's finished
// or started Write/Edit tool records that named them. roots are the
// repository root and its aliases (a symlink-resolved form); paths outside
// every root are dropped, and relative paths are read against the first root.
func AgentTouchedPaths(records []api.MissionActivity, roots ...string) map[string]AgentTouch {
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

		rel, ok := relativeToRoots(toolInputPath(rec.Input.Text), roots)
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

func relativeToRoots(path string, roots []string) (string, bool) {
	if path == "" {
		return "", false
	}

	if !filepath.IsAbs(path) {
		path = filepath.Join(roots[0], path)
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
