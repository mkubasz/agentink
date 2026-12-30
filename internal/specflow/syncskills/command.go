// Package syncskills synchronizes canonical AgentInk skills (spec-flow, spec*
// stubs, and ink) into local agent directories (Claude Code, .agents/skills,
// Antigravity CLI, and Codex).
package syncskills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Supported agent target names.
const (
	AgentAgents = "agents"
	AgentClaude = "claude"
	AgentAgy    = "agy"
	AgentPi     = "pi"
	AgentCodex  = "codex"
)

// Sync scopes.
const (
	ScopeGlobal  = "global"
	ScopeProject = "project"
)

// Per-target sync status values.
const (
	StatusSynced    = "synced"
	StatusUpToDate  = "up_to_date"
	StatusWouldSync = "would_sync"
)

// Per-file change actions.
const (
	ActionAdd    = "add"
	ActionUpdate = "update"
	ActionRemove = "remove"
)

const (
	skillSpecFlow = "spec-flow"
	skillInk      = "ink"
	skillSpec     = "spec"
)

// ErrUnknownAgent indicates an unsupported agent name was passed.
var ErrUnknownAgent = errors.New("syncskills: unknown agent")

// ErrInvalidSource indicates the skill source directory is missing required files.
var ErrInvalidSource = errors.New("syncskills: invalid skill source")

// ErrSelfSyncProtected indicates ScopeProject sync targeted a repository containing
// skills_embed.go, which embeds .agents/skills as the canonical source.
var ErrSelfSyncProtected = errors.New("syncskills: refusing project sync onto repository with skills_embed.go")

// canonicalOrder puts agents before claude so intra-repo symlinks from
// .claude to .agents observe updated files first.
var canonicalOrder = []string{AgentAgents, AgentClaude, AgentAgy, AgentPi, AgentCodex}

// Request describes a single skills synchronization run.
type Request struct {
	// Source is a filesystem rooted at the skills directory (containing spec-flow/, ink/, spec*/, etc.).
	Source fs.FS
	// SourceLabel describes Source in output (e.g., "embedded" or a filesystem path).
	SourceLabel string
	// Scope is ScopeGlobal (under user's home directory) or ScopeProject (under a repo directory).
	Scope string
	// Root is the home directory (for ScopeGlobal) or repository root (for ScopeProject).
	Root string
	// Agents lists explicit agent targets to sync (creating missing directories).
	Agents []string
	// All installs/updates all default agents for Scope even if their directories do not exist yet.
	All bool
	// DryRun plans and reports changes without writing to disk.
	DryRun bool
}

// Change records one added, updated, or removed file path.
type Change struct {
	Action string `json:"action"`
	Path   string `json:"path"`
}

// TargetResult summarizes what happened for one agent target.
type TargetResult struct {
	Agent     string   `json:"agent"`
	Status    string   `json:"status"`
	Paths     []string `json:"paths"`
	Skills    []string `json:"skills"`
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Removed   int      `json:"removed"`
	Unchanged int      `json:"unchanged"`
	Changes   []Change `json:"changes,omitempty"`
}

// Result is the structured outcome of a Sync call.
type Result struct {
	Source  string         `json:"source"`
	Scope   string         `json:"scope"`
	Root    string         `json:"root"`
	DryRun  bool           `json:"dry_run,omitempty"`
	Targets []TargetResult `json:"targets"`
}

// ValidAgents returns all supported agent names in display order.
func ValidAgents() []string {
	return []string{AgentClaude, AgentAgents, AgentAgy, AgentPi, AgentCodex}
}

// IsManagedSkill reports whether name is one of the skills managed by AgentInk.
func IsManagedSkill(name string) bool {
	return name == skillInk || name == skillSpec || strings.HasPrefix(name, "spec-")
}

// ParseAgents parses comma-separated or repeated agent names, validating and
// deduplicating them in canonical execution order.
func ParseAgents(raw []string) ([]string, error) {
	seen := make(map[string]bool, len(raw))

	for _, item := range raw {
		for part := range strings.SplitSeq(item, ",") {
			name := strings.ToLower(strings.TrimSpace(part))
			if name == "" {
				continue
			}

			if !slices.Contains(canonicalOrder, name) {
				return nil, fmt.Errorf("%w %q (supported: %s)", ErrUnknownAgent, name, strings.Join(ValidAgents(), ", "))
			}

			seen[name] = true
		}
	}

	out := make([]string, 0, len(seen))

	for _, name := range canonicalOrder {
		if seen[name] {
			out = append(out, name)
		}
	}

	return out, nil
}

// ResolveSourceDir locates the skills root inside dir (either dir/.agents/skills
// or dir itself) and verifies that spec-flow/SKILL.md exists.
func ResolveSourceDir(dir string) (fs.FS, string, error) {
	clean := filepath.Clean(dir)

	candidates := []string{
		filepath.Join(clean, ".agents", "skills"),
		clean,
	}

	for _, cand := range candidates {
		marker := filepath.Join(cand, skillSpecFlow, "SKILL.md")

		info, err := os.Stat(marker)
		if err == nil && !info.IsDir() {
			return os.DirFS(cand), cand, nil
		}
	}

	return nil, "", fmt.Errorf("%w: %q does not contain %s/SKILL.md or .agents/skills/%s/SKILL.md", ErrInvalidSource, dir, skillSpecFlow, skillSpecFlow)
}
