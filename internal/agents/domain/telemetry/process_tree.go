package telemetry

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	processInspectTimeout = 500 * time.Millisecond
	maxShellCommandLen    = 140
)

// OSProcess is one parsed process entry from the local OS process table.
type OSProcess struct {
	PID  int
	PPID int
	Comm string
	Args string
}

// ProcessInspector inspects descendant shell and agent processes of a live
// mission root PID. Implementations must be fast and fail-open, reporting ok=true
// only when the OS process table scan completed without error or timeout.
type ProcessInspector func(ctx context.Context, rootPID int) (shells []api.MissionShellView, subagents []api.MissionSubagentView, ok bool)

var knownShellNames = map[string]bool{
	"sh":          true,
	shellNameBash: true,
	"zsh":         true,
	"fish":        true,
	"dash":        true,
	"ash":         true,
	"ksh":         true,
	"mksh":        true,
	"tcsh":        true,
	"csh":         true,
	"nu":          true,
	"nushell":     true,
	"pwsh":        true,
	"powershell":  true,
	"cmd":         true,
	"cmd.exe":     true,
}

var knownAgentProcessNames = map[string]bool{
	activity.AgentClaude: true,
	activity.AgentAgy:    true,
	activity.AgentPi:     true,
	"codex":              true,
}

// CanonicalProcessName strips login-shell dashes, surrounding parentheses, and
// directory prefixes from a process name or argv[0].
func CanonicalProcessName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	s = strings.TrimPrefix(s, "(")
	s = strings.TrimSuffix(s, ")")
	s = strings.TrimPrefix(s, "-")

	if s == "" {
		return ""
	}

	return strings.ToLower(filepath.Base(s))
}

// IsShellProcessName reports whether name refers to an interactive or command shell.
func IsShellProcessName(name string) bool {
	return knownShellNames[CanonicalProcessName(name)]
}

// IsAgentProcessName reports whether name refers to a coding-agent CLI binary.
func IsAgentProcessName(name string) bool {
	return knownAgentProcessNames[CanonicalProcessName(name)]
}

// DefaultProcessInspector returns a bounded fail-open Unix `ps` process tree
// inspector that discovers descendant shells and nested agent processes.
func DefaultProcessInspector() ProcessInspector {
	return func(ctx context.Context, rootPID int) ([]api.MissionShellView, []api.MissionSubagentView, bool) {
		if rootPID <= 0 {
			return nil, nil, false
		}

		scanCtx, cancel := runtime.WithBoundedTimeout(ctx, processInspectTimeout)
		defer cancel()

		out, err := exec.CommandContext(scanCtx, "ps", "-eo", "pid=,ppid=,args=").Output()
		if err != nil || len(out) == 0 {
			return nil, nil, false
		}

		shells, subagents := DetectDescendantProcesses(ParseProcessTable(out), rootPID, time.Now().UTC())

		return shells, subagents, true
	}
}

// ParseProcessTable parses lines produced by `ps -eo pid=,ppid=,args=`.
func ParseProcessTable(raw []byte) []OSProcess {
	if len(raw) == 0 {
		return nil
	}

	lines := bytes.Split(raw, []byte{'\n'})
	procs := make([]OSProcess, 0, len(lines))

	for _, line := range lines {
		text := strings.TrimSpace(string(line))
		if text == "" {
			continue
		}

		pidStr, rest, ok := CutWhitespace(text)
		if !ok {
			continue
		}

		ppidStr, args, ok := CutWhitespace(rest)
		if !ok {
			continue
		}

		pid, err1 := strconv.Atoi(pidStr)
		ppid, err2 := strconv.Atoi(ppidStr)

		if err1 != nil || err2 != nil || pid <= 0 || ppid < 0 {
			continue
		}

		comm, _, _ := CutWhitespace(args)
		procs = append(procs, OSProcess{
			PID:  pid,
			PPID: ppid,
			Comm: CanonicalProcessName(comm),
			Args: strings.TrimSpace(args),
		})
	}

	return procs
}

// DetectDescendantProcesses walks all descendants of rootPID (excluding rootPID
// itself) and extracts active shell processes and nested coding-agent processes.
func DetectDescendantProcesses(procs []OSProcess, rootPID int, now time.Time) ([]api.MissionShellView, []api.MissionSubagentView) {
	if rootPID <= 0 || len(procs) == 0 {
		return nil, nil
	}

	children := make(map[int][]OSProcess, len(procs))
	for _, p := range procs {
		children[p.PPID] = append(children[p.PPID], p)
	}

	queue := append([]OSProcess(nil), children[rootPID]...)
	visited := map[int]bool{rootPID: true}

	var (
		shells    []api.MissionShellView
		subagents []api.MissionSubagentView
	)

	at := now.UTC()

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		if visited[cur.PID] {
			continue
		}

		visited[cur.PID] = true
		queue = append(queue, children[cur.PID]...)

		if IsAgentInkHookProcess(cur.Args) {
			continue
		}

		switch {
		case IsShellProcessName(cur.Comm):
			shells = append(shells, api.MissionShellView{
				ID:        fmt.Sprintf("pid:%d", cur.PID),
				Name:      cur.Comm,
				Command:   ClipShellCommand(redact.Patterns(cur.Args)),
				PID:       cur.PID,
				Source:    TelemetrySourceProcess,
				StartedAt: &at,
			})
		case IsAgentProcessName(cur.Comm):
			subagents = append(subagents, api.MissionSubagentView{
				ID:        fmt.Sprintf("pid:%d", cur.PID),
				AgentType: cur.Comm,
				Source:    TelemetrySourceProcess,
				StartedAt: &at,
			})
		}
	}

	sort.Slice(shells, func(i, j int) bool {
		return shells[i].PID < shells[j].PID
	})
	sort.Slice(subagents, func(i, j int) bool {
		return subagents[i].ID < subagents[j].ID
	})

	return shells, subagents
}

// IsAgentInkHookProcess says whether args is an agentink-cli hook process.
func IsAgentInkHookProcess(args string) bool {
	lower := strings.ToLower(args)

	return strings.Contains(lower, " hook claude") ||
		strings.Contains(lower, " hook agy") ||
		strings.Contains(lower, " hook pi") ||
		strings.Contains(lower, "agentink_bin")
}

// CutWhitespace splits s at its first space or tab.
func CutWhitespace(s string) (head, tail string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}

	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, "", true
	}

	return s[:idx], strings.TrimSpace(s[idx+1:]), true
}

// ClipShellCommand collapses whitespace and clips a shell command for display.
func ClipShellCommand(raw string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if len(s) <= maxShellCommandLen {
		return s
	}

	return strings.TrimSpace(s[:maxShellCommandLen-1]) + "…"
}
