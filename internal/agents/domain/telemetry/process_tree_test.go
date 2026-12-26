package telemetry_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestParseProcessTableAndDetectDescendants(t *testing.T) {
	t.Parallel()

	psOut := strings.Join([]string{
		"  100     1 /Applications/Rex Server.app/Contents/MacOS/rex-server",
		"  200   100 /opt/homebrew/bin/agy --model gemini",
		"  201   200 /bin/zsh -c npm run dev",
		"  202   201 /usr/local/bin/node server.js",
		"  203   200 /bin/sh -c \"${AGENTINK_BIN:-ink}\" hook agy 2>/dev/null || echo '{}'",
		"  207   200 /Users/me/.local/bin/agentink-cli hook pi",
		"  204   200 /bin/bash -lc sleep 60 && echo sk-1234567890abcdef1234567890abcdef",
		"  205   200 /opt/homebrew/bin/claude -p helper",
		"  208   200 /Users/me/.local/bin/pi -p worker",
		"  206   205 -zsh",
		"  999     1 /bin/zsh -l",
	}, "\n")

	procs := telemetry.ParseProcessTable([]byte(psOut))
	if len(procs) != 11 {
		t.Fatalf("parsed %d processes, want 11: %+v", len(procs), procs)
	}

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	shells, subagents := telemetry.DetectDescendantProcesses(procs, 200, now)

	assertDescendantShells(t, shells)
	assertDescendantSubagents(t, subagents)
}

// assertDescendantShells checks the shells found under the agent process.
func assertDescendantShells(t *testing.T, shells []api.MissionShellView) {
	t.Helper()

	// Expect PIDs 201 (zsh), 204 (bash), 206 (-zsh -> zsh).
	// Excluded: 200 (root itself), 203 (AgentInk hook), 999 (unrelated tree), 202 (node, non-shell).
	if len(shells) != 3 {
		t.Fatalf("shells = %d (%+v), want 3", len(shells), shells)
	}

	if shells[0].PID != 201 || shells[0].Name != testShellZsh || !strings.Contains(shells[0].Command, "npm run dev") {
		t.Fatalf("shells[0] = %+v", shells[0])
	}

	if shells[1].PID != 204 || shells[1].Name != testShellBash || strings.Contains(shells[1].Command, "sk-1234567890abcdef") {
		t.Fatalf("shells[1] should redact secrets: %+v", shells[1])
	}

	if shells[2].PID != 206 || shells[2].Name != testShellZsh {
		t.Fatalf("shells[2] = %+v", shells[2])
	}
}

// assertDescendantSubagents checks the nested agents found under the agent process.
func assertDescendantSubagents(t *testing.T, subagents []api.MissionSubagentView) {
	t.Helper()

	// Expect PID 205 (nested claude) and PID 208 (nested pi); PID 207 (agentink-cli hook pi) is ignored.
	if len(subagents) != 2 || subagents[0].ID != "pid:205" || subagents[0].AgentType != activity.AgentClaude ||
		subagents[1].ID != "pid:208" || subagents[1].AgentType != "pi" {
		t.Fatalf("subagents = %+v, want claude pid:205 and pi pid:208", subagents)
	}
}

func TestIsShellProcessName(t *testing.T) {
	t.Parallel()

	for _, yes := range []string{"zsh", "-zsh", "/bin/bash", "(/bin/sh)", "FISH", "pwsh", "nu"} {
		if !telemetry.IsShellProcessName(yes) {
			t.Errorf("IsShellProcessName(%q) = false, want true", yes)
		}
	}

	for _, no := range []string{"", "agy", "claude", "node", "go", "python3"} {
		if telemetry.IsShellProcessName(no) {
			t.Errorf("IsShellProcessName(%q) = true, want false", no)
		}
	}
}
