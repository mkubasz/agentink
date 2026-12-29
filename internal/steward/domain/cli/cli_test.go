package cli_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/domain/cli"
	"github.com/mkubasz/agentink/internal/steward/domain/provider"
)

const (
	testClaudeCLIID      = "claude-cli"
	testRoleUser         = "user"
	testChunkTextDelta   = "text_delta"
	testToolListProjects = "list_projects"
	testOSWindows        = "windows"
)

func TestCLIProvider_StreamsClaudeNDJSONAndExtractsStewardTools(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("shell script fake CLI test is unix-only")
	}

	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-claude")

	script := "#!/bin/sh\n" +
		"cat <<'JSON'\n" +
		"{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"inspecting...\"}}}\n" +
		"{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Sprawdzam włości.\\n```steward-tool\\n{\\\"tool_calls\\\":[{\\\"id\\\":\\\"c1\\\",\\\"name\\\":\\\"list_projects\\\",\\\"arguments\\\":{}}]}\\n```\"}}}\n" +
		"{\"type\":\"result\",\"is_error\":false,\"result\":\"done\"}\n" +
		"JSON\n"
	writeExecutable(t, fakeBin, script)

	prov := cli.NewCLIProvider(provider.Config{
		ID:         testClaudeCLIID,
		Kind:       api.ProviderKindCLI,
		CLIDialect: provider.DialectClaude,
		Binary:     fakeBin,
		ConfigDir:  filepath.Join(dir, ".claude"),
		Model:      "haiku",
	}, provider.FactoryOptions{
		LookPath: func(s string) (string, error) { return s, nil },
	})

	var (
		textOut  strings.Builder
		thinking strings.Builder
		toolEnds []api.StewardToolCall
	)

	err := prov.StreamChat(context.Background(), provider.ChatRequest{
		Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Lista projektów"}},
		Tools:    []api.StewardToolSchema{{Name: testToolListProjects, Description: "List projects"}},
	}, func(ch api.StewardStreamChunk) error {
		switch ch.Type {
		case testChunkTextDelta:
			textOut.WriteString(ch.Text)
		case "thinking_delta":
			thinking.WriteString(ch.Text)
		case "tool_use_end":
			if ch.ToolCall != nil {
				toolEnds = append(toolEnds, *ch.ToolCall)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("CLI StreamChat: %v", err)
	}

	if !strings.Contains(thinking.String(), "inspecting") {
		t.Errorf("expected thinking delta, got %q", thinking.String())
	}

	if strings.Contains(textOut.String(), "steward-tool") {
		t.Errorf("fenced steward-tool block leaked into prose text_delta: %q", textOut.String())
	}

	if len(toolEnds) != 1 || toolEnds[0].Name != testToolListProjects {
		t.Fatalf("expected 1 extracted list_projects tool call, got %+v", toolEnds)
	}
}

func TestExtractStewardToolCalls_HandlesNoisyOutput(t *testing.T) {
	t.Parallel()

	raw := "Sure!\n```steward-tool\n{\"tool_calls\":[{\"id\":\"t1\",\"name\":\"get_spec\",\"arguments\":{\"project\":\"agentink\",\"spec_id\":\"INK-8\"}}]} trailing\n```"

	calls := cli.ExtractStewardToolCalls(raw)
	if len(calls) != 1 || calls[0].Name != "get_spec" || calls[0].ID != "t1" {
		t.Fatalf("unexpected extracted calls: %+v", calls)
	}
}

func TestCLIProvider_StreamsPiNDJSONAndSetsAgentDir(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("shell script fake CLI test is unix-only")
	}

	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "pi")
	argsFile := filepath.Join(dir, "args.txt")
	envFile := filepath.Join(dir, "env.txt")

	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + argsFile + "\n" +
		"printf '%s' \"$PI_CODING_AGENT_DIR\" > " + envFile + "\n" +
		"cat <<'JSON'\n" +
		"{\"type\":\"session\",\"version\":3,\"id\":\"s1\",\"cwd\":\"/tmp\"}\n" +
		"{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"thinking_delta\",\"contentIndex\":0,\"delta\":\"checking pi...\"}}\n" +
		"{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"contentIndex\":1,\"delta\":\"Sprawdzam przez Pi.\\n```steward-tool\\n{\\\"tool_calls\\\":[{\\\"id\\\":\\\"p1\\\",\\\"name\\\":\\\"list_projects\\\",\\\"arguments\\\":{}}]}\\n```\"}}\n" +
		"{\"type\":\"message_end\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"fallback\"}],\"stopReason\":\"stop\"}}\n" +
		"JSON\n"
	writeExecutable(t, fakeBin, script)

	agentDir := filepath.Join(dir, ".pi", "agent")
	prov := cli.NewCLIProvider(provider.Config{
		ID:        "pi-cli",
		Kind:      api.ProviderKindCLI,
		Binary:    fakeBin,
		ConfigDir: agentDir,
		Model:     "gemini-3.5-flash-lite",
		Effort:    "none",
	}, provider.FactoryOptions{
		LookPath: func(s string) (string, error) { return s, nil },
	})

	var (
		textOut  strings.Builder
		thinking strings.Builder
		toolEnds []api.StewardToolCall
	)

	err := prov.StreamChat(context.Background(), provider.ChatRequest{
		Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Lista projektów"}},
		Tools:    []api.StewardToolSchema{{Name: testToolListProjects, Description: "List projects"}},
	}, func(ch api.StewardStreamChunk) error {
		switch ch.Type {
		case testChunkTextDelta:
			textOut.WriteString(ch.Text)
		case "thinking_delta":
			thinking.WriteString(ch.Text)
		case "tool_use_end":
			if ch.ToolCall != nil {
				toolEnds = append(toolEnds, *ch.ToolCall)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("Pi CLI StreamChat: %v", err)
	}

	assertPiStreamResult(t, thinking.String(), textOut.String(), toolEnds, argsFile, envFile, agentDir)
}

func assertPiStreamResult(
	t *testing.T,
	thinking, text string,
	toolEnds []api.StewardToolCall,
	argsFile, envFile, wantAgentDir string,
) {
	t.Helper()

	if !strings.Contains(thinking, "checking pi") {
		t.Errorf("expected thinking delta, got %q", thinking)
	}

	if !strings.Contains(text, "Sprawdzam przez Pi.") {
		t.Errorf("expected prose text_delta, got %q", text)
	}

	if strings.Contains(text, "steward-tool") {
		t.Errorf("fenced steward-tool block leaked into prose text_delta: %q", text)
	}

	if len(toolEnds) != 1 || toolEnds[0].Name != testToolListProjects {
		t.Fatalf("expected 1 extracted list_projects tool call, got %+v", toolEnds)
	}

	gotArgs, err := os.ReadFile(argsFile) //nolint:gosec // reading temp test fixture output
	if err != nil {
		t.Fatalf("read args: %v", err)
	}

	argsStr := string(gotArgs)
	for _, want := range []string{"-p\n", "--mode\njson\n", "--no-tools\n", "--no-session\n", "--model\ngemini-3.5-flash-lite\n", "--thinking\noff\n", "--\n"} {
		if !strings.Contains(argsStr, want) {
			t.Errorf("pi args missing %q in:\n%s", want, argsStr)
		}
	}

	gotEnv, err := os.ReadFile(envFile) //nolint:gosec // reading temp test fixture output
	if err != nil {
		t.Fatalf("read env: %v", err)
	}

	if string(gotEnv) != wantAgentDir {
		t.Errorf("PI_CODING_AGENT_DIR = %q, want %q", string(gotEnv), wantAgentDir)
	}
}

// Claude Code keys its login by CLAUDE_CONFIG_DIR: setting it, even to the
// default ~/.claude, hides the credentials of a plain `claude` login.
func TestCLIProvider_DefaultClaudeConfigDirLeavesEnvUnset(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake CLI test is unix-only")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("home dir: %v", err)
	}

	t.Setenv("CLAUDE_CONFIG_DIR", "/inherited/elsewhere")

	custom := filepath.Join(t.TempDir(), ".claude")

	for _, tc := range []struct{ configDir, want string }{
		{"~/.claude", "unset"},
		{filepath.Join(home, ".claude") + "/", "unset"},
		{custom, custom},
	} {
		fakeBin := filepath.Join(t.TempDir(), "claude")
		script := "#!/bin/sh\nprintf '%s\\n' \"${CLAUDE_CONFIG_DIR-unset}\"\n"

		writeExecutable(t, fakeBin, script)

		prov := cli.NewCLIProvider(provider.Config{
			ID:        testClaudeCLIID,
			Kind:      api.ProviderKindCLI,
			Binary:    fakeBin,
			ConfigDir: tc.configDir,
		}, provider.FactoryOptions{
			LookPath: func(s string) (string, error) { return s, nil },
		})

		var got strings.Builder

		err := prov.StreamChat(context.Background(), provider.ChatRequest{
			Messages: []api.StewardMessage{{Role: testRoleUser, Content: "hi"}},
		}, func(ch api.StewardStreamChunk) error {
			got.WriteString(ch.Text)

			return nil
		})
		if err != nil {
			t.Fatalf("StreamChat(%q): %v", tc.configDir, err)
		}

		if strings.TrimSpace(got.String()) != tc.want {
			t.Errorf("config dir %q: CLAUDE_CONFIG_DIR = %q, want %q", tc.configDir, got.String(), tc.want)
		}
	}
}

func writeFakeResidentCLI(t *testing.T, dir, name, script string) string {
	t.Helper()

	p := filepath.Join(dir, name)
	writeExecutable(t, p, script)

	return p
}

func TestSessionManager_WarmReuseAndDeltaClaudeAgyPi(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == testOSWindows {
		t.Skip("unix-only fake resident CLI test")
	}

	for _, tc := range []struct {
		name      string
		dialect   string
		wantFlags []string
		forbid    []string
		replyLine string
	}{
		{
			name:      "claude",
			dialect:   provider.DialectClaude,
			wantFlags: []string{"--input-format", "stream-json", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`},
			replyLine: `printf '{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"pid=%s"}}}\n{"type":"result","is_error":false,"result":"ok"}\n' "$$"`,
		},
		{
			name:      "agy",
			dialect:   provider.DialectAgy,
			wantFlags: []string{"--input-format", "stream-json", "--output-format"},
			forbid:    []string{"-p", "--print"},
			replyLine: `printf '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"pid=%s"}}\n{"event":"result","result":{"status":"SUCCESS","response":"ok"}}\n' "$$"`,
		},
		{
			name:      "pi",
			dialect:   provider.DialectPi,
			wantFlags: []string{"--mode", "rpc", "--no-session", "--no-tools"},
			forbid:    []string{"-p"},
			replyLine: `printf '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"pid=%s"}}\n{"type":"agent_settled"}\n' "$$"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			argsLog := filepath.Join(dir, "args.txt")
			envLog := filepath.Join(dir, "env.txt")
			stdinLog := filepath.Join(dir, "stdin.jsonl")

			script := "#!/bin/sh\n" +
				"printf '%s\\n' \"$@\" > " + argsLog + "\n" +
				"printf 'HOOK=%s MISSION=%s REX=%s\\n' \"$AGENTINK_HOOK_DISABLE\" \"$AGENTINK_MISSION_ID\" \"$REX_BLOCK\" > " + envLog + "\n" +
				"while IFS= read -r line; do\n" +
				"  printf '%s\\n' \"$line\" >> " + stdinLog + "\n" +
				"  " + tc.replyLine + "\n" +
				"done\n"
			bin := writeFakeResidentCLI(t, dir, tc.name, script)

			mgr := cli.NewSessionManager(cli.SessionManagerOptions{
				FactoryOpts:   provider.FactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
				TeardownGrace: 200 * time.Millisecond,
			})
			defer func() { _ = mgr.Close() }()

			cfg := provider.Config{ID: tc.name + "-cli", Kind: api.ProviderKindCLI, CLIDialect: tc.dialect, Binary: bin, Model: "fast", Enabled: true}
			req1 := provider.ChatRequest{
				SystemPrompt: "You are Steward.",
				Messages:     []api.StewardMessage{{Role: testRoleUser, Content: "First hello"}},
				Tools:        []api.StewardToolSchema{{Name: testToolListProjects, Description: "List"}},
			}
			req2 := provider.ChatRequest{
				SystemPrompt:  "You are Steward.",
				Messages:      []api.StewardMessage{{Role: testRoleUser, Content: "First hello"}, {Role: "assistant", Content: "hi"}, {Role: "tool", ToolCallID: "c1", Content: `{"ok":true}`}},
				DeltaMessages: []api.StewardMessage{{Role: "tool", ToolCallID: "c1", Content: `{"ok":true}`}},
				Tools:         []api.StewardToolSchema{{Name: testToolListProjects, Description: "List"}},
			}

			pid1 := runWarmTurnText(t, mgr, "tab-session-001", cfg, req1)

			pid2 := runWarmTurnText(t, mgr, "tab-session-001", cfg, req2)
			if pid1 == "" || pid1 != pid2 {
				t.Fatalf("warm reuse failed: turn1=%q turn2=%q", pid1, pid2)
			}

			assertResidentDialectArtifacts(t, tc.name, argsLog, envLog, stdinLog, tc.wantFlags, tc.forbid)
		})
	}
}

func assertResidentDialectArtifacts(t *testing.T, name, argsLog, envLog, stdinLog string, wantFlags, forbid []string) {
	t.Helper()

	rawArgs, err := os.ReadFile(argsLog) //nolint:gosec // test temp file
	if err != nil {
		t.Fatalf("read args: %v", err)
	}

	argLines := strings.Split(strings.TrimSpace(string(rawArgs)), "\n")
	for _, f := range wantFlags {
		if !strings.Contains(string(rawArgs), f) {
			t.Errorf("dialect %s missing arg %q in %v", name, f, argLines)
		}
	}

	for _, bad := range forbid {
		if slices.Contains(argLines, bad) {
			t.Errorf("dialect %s must omit arg %q, got %v", name, bad, argLines)
		}
	}

	rawEnv, err := os.ReadFile(envLog) //nolint:gosec // test temp file
	if err != nil {
		t.Fatalf("read env: %v", err)
	}

	if strings.TrimSpace(string(rawEnv)) != "HOOK=1 MISSION= REX=" {
		t.Errorf("child env = %q, want HOOK=1 MISSION= REX=", strings.TrimSpace(string(rawEnv)))
	}

	assertResidentStdinFrames(t, stdinLog)
}

func assertResidentStdinFrames(t *testing.T, stdinLog string) {
	t.Helper()

	rawStdin, err := os.ReadFile(stdinLog) //nolint:gosec // test temp file
	if err != nil {
		t.Fatalf("read stdin: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(rawStdin)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 stdin frames, got %d: %s", len(lines), string(rawStdin))
	}

	if !strings.Contains(lines[0], "<system_instructions>") || !strings.Contains(lines[0], "<steward_tool_protocol>") {
		t.Errorf("turn 1 missing cold bootstrap envelope: %s", lines[0])
	}

	if strings.Contains(lines[1], "<system_instructions>") || !strings.Contains(lines[1], "Tool Result id=c1") {
		t.Errorf("turn 2 should carry only delta without system_instructions: %s", lines[1])
	}
}

func runWarmTurnText(t *testing.T, mgr *cli.SessionManager, sid string, cfg provider.Config, req provider.ChatRequest) string {
	t.Helper()

	lease, err := mgr.Acquire(sid, cfg, req, 0.2, cfg.ID, req.SystemPrompt)
	if err != nil {
		t.Fatalf("Acquire(%s): %v", sid, err)
	}

	var out strings.Builder

	var gotMode string

	if err := mgr.RunTurn(context.Background(), lease, req, func(ch api.StewardStreamChunk) error {
		if ch.Type == testChunkTextDelta {
			out.WriteString(ch.Text)
		}

		if ch.Type == "done" {
			gotMode = ch.SessionMode
		}

		return nil
	}); err != nil {
		t.Fatalf("RunTurn(%s): %v", sid, err)
	}

	if gotMode != provider.SessionModeWarm {
		t.Fatalf("done chunk session_mode = %q, want warm", gotMode)
	}

	return strings.TrimSpace(out.String())
}

func TestSessionManager_PiErrorRecovery(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == testOSWindows {
		t.Skip("unix-only fake resident CLI test")
	}

	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"n=0\n" +
		"while IFS= read -r _line; do\n" +
		"  n=$((n+1))\n" +
		"  if [ \"$n\" -eq 1 ]; then\n" +
		"    printf '{\"type\":\"message_end\",\"message\":{\"role\":\"assistant\",\"stopReason\":\"error\",\"errorMessage\":\"HTTP 429 rate limited\"}}\\n'\n" +
		"    printf '{\"type\":\"turn_end\"}\\n'\n" +
		"    printf '{\"type\":\"agent_settled\"}\\n'\n" +
		"  else\n" +
		"    printf '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"recovered-ok\"}}\\n'\n" +
		"    printf '{\"type\":\"agent_settled\"}\\n'\n" +
		"  fi\n" +
		"done\n"
	bin := writeFakeResidentCLI(t, dir, "pi", script)

	mgr := cli.NewSessionManager(cli.SessionManagerOptions{
		FactoryOpts:   provider.FactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
		TeardownGrace: 200 * time.Millisecond,
	})
	defer func() { _ = mgr.Close() }()

	cfg := provider.Config{ID: "pi-cli", Kind: api.ProviderKindCLI, CLIDialect: provider.DialectPi, Binary: bin, Enabled: true}
	req := provider.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "hi"}}}

	lease1, err := mgr.Acquire("pi-session-001", cfg, req, 0.2, cfg.ID, "")
	if err != nil {
		t.Fatalf("Acquire turn 1: %v", err)
	}

	err = mgr.RunTurn(context.Background(), lease1, req, func(api.StewardStreamChunk) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("turn 1 err = %v, want 429 error", err)
	}

	got2 := runWarmTurnText(t, mgr, "pi-session-001", cfg, req)
	if got2 != "recovered-ok" {
		t.Fatalf("turn 2 = %q, want recovered-ok", got2)
	}
}

func TestSessionManager_LRUEvictionBusyLimitIdleTTLAndProcessGroupKill(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == testOSWindows {
		t.Skip("unix-only fake resident CLI test")
	}

	dir := t.TempDir()
	childPIDFile := filepath.Join(dir, "child.pid")
	gateDir := filepath.Join(dir, "gates")

	if err := os.MkdirAll(gateDir, 0o700); err != nil {
		t.Fatalf("mkdir gates: %v", err)
	}

	script := "#!/bin/sh\n" +
		"sleep 60 &\n" +
		"echo $! > " + childPIDFile + "\n" +
		"while IFS= read -r line; do\n" +
		"  if [ -f " + gateDir + "/hold ]; then\n" +
		"    while [ -f " + gateDir + "/hold ]; do sleep 0.02; done\n" +
		"  fi\n" +
		"  printf '{\"type\":\"stream_event\",\"event\":{\"delta\":{\"type\":\"text_delta\",\"text\":\"pid=%s\"}}}\\n{\"type\":\"result\",\"is_error\":false,\"result\":\"ok\"}\\n' \"$$\"\n" +
		"done\n"
	bin := writeFakeResidentCLI(t, dir, "claude", script)

	var clockMu sync.Mutex

	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	advance := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	mgr := cli.NewSessionManager(cli.SessionManagerOptions{
		FactoryOpts:   provider.FactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
		MaxSessions:   4,
		IdleTTL:       15 * time.Minute,
		ReapInterval:  time.Hour,
		TeardownGrace: 100 * time.Millisecond,
		Now: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()

			return curNow
		},
	})
	defer func() { _ = mgr.Close() }()

	cfg := provider.Config{ID: "claude-cli", Kind: api.ProviderKindCLI, CLIDialect: provider.DialectClaude, Binary: bin, Enabled: true}
	req := provider.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "ping"}}}

	assertLRUEvictionAndIdleTTL(t, mgr, cfg, req, advance)
	assertBusyLimitAndProcessGroupKill(t, mgr, cfg, req, filepath.Join(gateDir, "hold"), childPIDFile)
}

func assertLRUEvictionAndIdleTTL(
	t *testing.T,
	mgr *cli.SessionManager,
	cfg provider.Config,
	req provider.ChatRequest,
	advance func(time.Duration),
) {
	t.Helper()

	pids := make([]string, 4)

	for i := range 4 {
		advance(time.Minute)

		pids[i] = runWarmTurnText(t, mgr, fmt.Sprintf("session-tab-%d", i+1), cfg, req)
	}

	advance(time.Minute)

	_ = runWarmTurnText(t, mgr, "session-tab-5", cfg, req)

	if mgr.ActiveCount() != 4 {
		t.Fatalf("ActiveCount = %d, want 4 after LRU eviction", mgr.ActiveCount())
	}

	if newPID1 := runWarmTurnText(t, mgr, "session-tab-1", cfg, req); newPID1 == pids[0] {
		t.Fatalf("evicted session-tab-1 unexpectedly reused old PID %s", newPID1)
	}

	advance(16 * time.Minute)
	mgr.ReapIdle()

	if mgr.ActiveCount() != 0 {
		t.Fatalf("ActiveCount = %d after ReapIdle, want 0", mgr.ActiveCount())
	}
}

func assertBusyLimitAndProcessGroupKill(
	t *testing.T,
	mgr *cli.SessionManager,
	cfg provider.Config,
	req provider.ChatRequest,
	holdPath, childPIDFile string,
) {
	t.Helper()

	if err := os.Remove(childPIDFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("remove stale child pid file: %v", err)
	}

	if err := os.WriteFile(holdPath, []byte("1"), 0o600); err != nil {
		t.Fatalf("write hold: %v", err)
	}

	var wg sync.WaitGroup

	started := make(chan struct{}, 4)

	for i := range 4 {
		sid := fmt.Sprintf("busy-tab-%d", i+1)

		lease, err := mgr.Acquire(sid, cfg, req, 0.2, cfg.ID, "")
		if err != nil {
			t.Fatalf("Acquire(%s): %v", sid, err)
		}

		wg.Add(1)

		go func(l *cli.SessionLease) {
			defer wg.Done()

			started <- struct{}{}

			_ = mgr.RunTurn(context.Background(), l, req, func(api.StewardStreamChunk) error { return nil })
		}(lease)
	}

	for range 4 {
		<-started
	}

	if _, err := mgr.Acquire("busy-tab-1", cfg, req, 0.2, cfg.ID, ""); !errors.Is(err, provider.ErrSessionBusy) {
		t.Fatalf("duplicate Acquire = %v, want ErrSessionBusy", err)
	}

	if _, err := mgr.Acquire("busy-tab-5", cfg, req, 0.2, cfg.ID, ""); !errors.Is(err, provider.ErrSessionLimitReached) {
		t.Fatalf("5th Acquire = %v, want ErrSessionLimitReached", err)
	}

	gpid := waitForLiveGrandchildPID(t, childPIDFile, 3*time.Second)

	if err := mgr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	wg.Wait()

	deadline := time.Now().Add(time.Minute)

	for {
		killErr := syscall.Kill(gpid, 0)
		if errors.Is(killErr, syscall.ESRCH) {
			break
		}

		if time.Now().After(deadline) {
			t.Errorf("grandchild pid %d still alive after Close (kill 0 err=%v)", gpid, killErr)

			break
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func waitForLiveGrandchildPID(t *testing.T, pidFile string, timeout time.Duration) int {
	t.Helper()

	deadline := time.Now().Add(timeout)

	var (
		lastRaw string
		lastErr error
	)

	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(pidFile) //nolint:gosec // test temp file
		if err != nil {
			lastErr = err

			time.Sleep(10 * time.Millisecond)

			continue
		}

		lastRaw = strings.TrimSpace(string(raw))

		gpid, pErr := strconv.Atoi(lastRaw)
		if pErr != nil || gpid <= 0 {
			lastErr = pErr

			time.Sleep(10 * time.Millisecond)

			continue
		}

		killErr := syscall.Kill(gpid, 0)
		if killErr == nil {
			return gpid
		}

		lastErr = killErr

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("grandchild pid file %s did not report a live process before Close (lastRaw=%q, lastErr=%v)", pidFile, lastRaw, lastErr)

	return 0
}

func TestSessionManager_CancelMidStreamCloseDoesNotDeadlock(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == testOSWindows {
		t.Skip("unix-only fake resident CLI test")
	}

	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"while IFS= read -r _line; do\n" +
		"  i=0\n" +
		"  while [ \"$i\" -lt 200 ]; do\n" +
		"    i=$((i+1))\n" +
		"    printf '{\"type\":\"stream_event\",\"event\":{\"delta\":{\"type\":\"text_delta\",\"text\":\"chunk-%d\"}}}\\n' \"$i\"\n" +
		"  done\n" +
		"  sleep 60\n" +
		"done\n"
	bin := writeFakeResidentCLI(t, dir, "claude", script)

	mgr := cli.NewSessionManager(cli.SessionManagerOptions{
		FactoryOpts:   provider.FactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
		TeardownGrace: 100 * time.Millisecond,
	})

	cfg := provider.Config{ID: "claude-cli", Kind: api.ProviderKindCLI, CLIDialect: provider.DialectClaude, Binary: bin, Enabled: true}
	req := provider.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "flood"}}}

	lease, err := mgr.Acquire("flood-session-01", cfg, req, 0.2, cfg.ID, "")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var chunks int

	runErr := mgr.RunTurn(ctx, lease, req, func(api.StewardStreamChunk) error {
		chunks++
		if chunks == 1 {
			// Give the scanner goroutine time to fill the buffered lines channel
			// and block on sending subsequent stdout lines.
			time.Sleep(100 * time.Millisecond)
			cancel()
		}

		return nil
	})
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("RunTurn err = %v, want context.Canceled", runErr)
	}

	closeDone := make(chan error, 1)

	go func() {
		closeDone <- mgr.Close()
	}()

	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("SessionManager.Close deadlocked after mid-stream turn cancellation")
	}
}

// writeExecutable writes a fake CLI script. It holds syscall.ForkLock while the
// file is open for writing: a process forked in that window would inherit the
// write descriptor until it execs, and executing the script meanwhile fails with
// "text file busy" (ETXTBSY).
func writeExecutable(t *testing.T, path, script string) {
	t.Helper()

	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake cli %s: %v", path, err)
	}
}

func TestCLIProvider_ClosingAndTimeout(t *testing.T) {
	t.Parallel()

	prompt := cli.BuildCLIPromptEnvelope(provider.ChatRequest{Closing: "JSON alone.", Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Judge"}}})
	if !strings.HasSuffix(prompt, "JSON alone.") || strings.Contains(prompt, "Steward") {
		t.Errorf("prompt: %q", prompt)
	}

	slow := filepath.Join(t.TempDir(), "slow")
	writeExecutable(t, slow, "#!/bin/sh\nsleep 5\n")

	prov := cli.NewCLIProvider(provider.Config{ID: testClaudeCLIID, Kind: api.ProviderKindCLI, CLIDialect: provider.DialectClaude, Binary: slow},
		provider.FactoryOptions{Timeout: time.Millisecond, LookPath: func(s string) (string, error) { return s, nil }})

	err := prov.StreamChat(t.Context(), provider.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Judge"}}},
		func(api.StewardStreamChunk) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow answer: %v", err)
	}
}

// One argument may have 128 KB on Linux, and everybody on the computer can read it.
func TestCLIProvider_PromptOnStdin(t *testing.T) {
	t.Parallel()

	const answer = `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}}`

	for _, dialect := range []string{provider.DialectClaude, provider.DialectPi} {
		t.Run(dialect, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			bin := filepath.Join(dir, dialect)

			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + dir + "/args'\ncat > '" + dir + "/stdin'\necho '" + answer + "'\n"
			writeExecutable(t, bin, script)

			prov := cli.NewCLIProvider(
				provider.Config{ID: dialect, Kind: api.ProviderKindCLI, CLIDialect: dialect, Binary: bin},
				provider.FactoryOptions{PromptOnStdin: true, LookPath: func(s string) (string, error) { return s, nil }},
			)
			long := strings.Repeat("A decision of the owner. ", 12<<10) + "The end."

			// What the stand-in answers does not matter here, only what it was given.
			_ = prov.StreamChat(t.Context(), provider.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: long}}},
				func(api.StewardStreamChunk) error { return nil })

			args, err := os.ReadFile(filepath.Join(dir, "args")) //nolint:gosec // the test's own folder
			if err != nil {
				t.Fatal(err)
			}

			if strings.Contains(string(args), "decision") || strings.Contains(string(args), "\n--\n") {
				t.Errorf("the arguments: %.400s", args)
			}

			given, err := os.ReadFile(filepath.Join(dir, "stdin")) //nolint:gosec // the test's own folder
			if err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(string(given), long) {
				t.Errorf("stdin has %d bytes, not the whole prompt of %d", len(given), len(long))
			}
		})
	}
}
