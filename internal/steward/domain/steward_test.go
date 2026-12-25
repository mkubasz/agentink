package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	"github.com/mkubasz/agentink/internal/steward/domain"
)

const (
	testClaudeCLIID      = "claude-cli"
	testRoleUser         = "user"
	testChunkTextDelta   = "text_delta"
	testToolListProjects = "list_projects"
	testOSWindows        = "windows"
)

func fakeClaudeLookPath(bin string) (string, error) {
	if bin == "claude" {
		return "/usr/local/bin/claude", nil
	}

	return "", errors.New("not found")
}

func TestVault_PersistenceMaskingAndCustomProviders(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if pub := v.Public(); pub.ActiveProvider != testClaudeCLIID {
		t.Fatalf("initial active_provider = %q, want claude-cli", pub.ActiveProvider)
	}

	testKey := "test-token-value-9876"
	model := "openai/gpt-4.1-nano"

	updated, err := v.UpsertProvider("openrouter", api.UpsertStewardProviderRequest{
		APIKey: &testKey,
		Model:  &model,
	}, time.Now())
	if err != nil || !updated.HasAPIKey || updated.APIKeyHint != "••••9876" || !updated.Available {
		t.Fatalf("UpsertProvider openrouter: item=%+v err=%v", updated, err)
	}

	info, err := os.Stat(vaultPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("vault stat perm=%v err=%v, want 0600", info, err)
	}

	assertVaultCustomLifecycle(t, vaultPath, testKey, model)
}

func assertVaultCustomLifecycle(t *testing.T, vaultPath, wantKey, wantModel string) {
	t.Helper()

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	customURL := "http://127.0.0.1:1234/v1"
	customModel := "local-tiny"

	if _, err := v.UpsertProvider("my-lmstudio", api.UpsertStewardProviderRequest{
		Label:   "LM Studio Local",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: &customURL,
		Model:   &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("UpsertProvider custom: %v", err)
	}

	if err := v.DeleteProvider(testClaudeCLIID); !errors.Is(err, domain.ErrBuiltinProtected) {
		t.Fatalf("DeleteProvider(builtin) = %v, want ErrBuiltinProtected", err)
	}

	rawOR, _, err := v.ResolveProvider("openrouter")
	if err != nil || rawOR.APIKey != wantKey || rawOR.Model != wantModel {
		t.Fatalf("reloaded openrouter mismatch: cfg=%+v err=%v", rawOR, err)
	}

	if err := v.DeleteProvider("my-lmstudio"); err != nil {
		t.Fatalf("DeleteProvider(custom): %v", err)
	}
}

func TestOpenAICompatProvider_StreamChatAndToolSalvage(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning\":\"checking inbox\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Sprawdzam \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tc_1\",\"function\":{\"name\":\"list_inbox\",\"arguments\":\"{\\\"status\\\":\\\"pen\"}}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"ding\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	prov := domain.NewOpenAICompatProvider(domain.ProviderConfig{
		ID:        "cloudflare",
		Kind:      api.ProviderKindOpenAI,
		BaseURL:   srv.URL + "/accounts/{account_id}/ai/v1",
		AccountID: "acct-42",
		APIKey:    "cf-token-1234",
		Model:     "@cf/google/gemma-4-26b-a4b-it",
	}, srv.Client())

	var chunks []api.StewardStreamChunk

	err := prov.StreamChat(context.Background(), domain.ChatRequest{
		SystemPrompt: "Be brief.",
		Messages:     []api.StewardMessage{{Role: testRoleUser, Content: "Co w inboxie?"}},
		Tools: []api.StewardToolSchema{{
			Name:        "list_inbox",
			Description: "List inbox",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"status":{"type":"string"}}}`),
		}},
	}, func(ch api.StewardStreamChunk) error {
		chunks = append(chunks, ch)

		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}

	if gotAuth != "Bearer cf-token-1234" || gotPath != "/accounts/acct-42/ai/v1/chat/completions" {
		t.Fatalf("unexpected request: auth=%q path=%q", gotAuth, gotPath)
	}

	assertOpenAIStreamChunks(t, chunks)
}

func assertOpenAIStreamChunks(t *testing.T, chunks []api.StewardStreamChunk) {
	t.Helper()

	seen := map[string]bool{}
	for _, ch := range chunks {
		seen[ch.Type] = true
		if ch.Type == "tool_use_end" && ch.ToolCall != nil &&
			ch.ToolCall.Name == "list_inbox" && string(ch.ToolCall.Arguments) == `{"status":"pending"}` {
			seen["tool_ok"] = true
		}
	}

	for _, key := range []string{"thinking_delta", testChunkTextDelta, "tool_ok", "done"} {
		if !seen[key] {
			t.Fatalf("missing expected stream chunk %q in %+v", key, chunks)
		}
	}
}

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
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake cli: %v", err)
	}

	prov := domain.NewCLIProvider(domain.ProviderConfig{
		ID:         testClaudeCLIID,
		Kind:       api.ProviderKindCLI,
		CLIDialect: domain.DialectClaude,
		Binary:     fakeBin,
		ConfigDir:  filepath.Join(dir, ".claude"),
		Model:      "haiku",
	}, domain.ProviderFactoryOptions{
		LookPath: func(s string) (string, error) { return s, nil },
	})

	var (
		textOut  strings.Builder
		thinking strings.Builder
		toolEnds []api.StewardToolCall
	)

	err := prov.StreamChat(context.Background(), domain.ChatRequest{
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

	calls := domain.ExtractStewardToolCalls(raw)
	if len(calls) != 1 || calls[0].Name != "get_spec" || calls[0].ID != "t1" {
		t.Fatalf("unexpected extracted calls: %+v", calls)
	}
}

func TestVault_DefaultsAndLanguagePersistence(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if pub := v.Public(); pub.Name != "Estate Steward" || pub.Language != domain.LanguageEnglish {
		t.Fatalf("defaults = (%q, %q), want (Estate Steward, en)", pub.Name, pub.Language)
	}

	badLang := "de"
	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{Language: &badLang}, time.Now()); !errors.Is(err, domain.ErrInvalidLanguage) {
		t.Fatalf("UpdateConfig invalid language = %v, want ErrInvalidLanguage", err)
	}

	plLang := domain.LanguagePolish
	customName := "Forest Steward"

	updated, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		Language: &plLang,
		Name:     &customName,
	}, time.Now())
	if err != nil || updated.Language != domain.LanguagePolish || updated.Name != customName {
		t.Fatalf("UpdateConfig pl: got=(%q,%q) err=%v", updated.Name, updated.Language, err)
	}

	reopened, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	if reopened.Language() != domain.LanguagePolish || reopened.Public().Name != customName {
		t.Fatalf("reopened mismatch: lang=%q name=%q", reopened.Language(), reopened.Public().Name)
	}
}

func TestVault_LegacyPolishNameMigratesToEnglishDefault(t *testing.T) {
	t.Parallel()

	legacyPath := filepath.Join(t.TempDir(), "legacy-steward.json")
	legacyDoc := `{"version":1,"enabled":true,"name":"Zarządca Włości","active_provider":"claude-cli","permission_mode":"ask","max_iterations":15,"temperature":0.2}`

	if err := os.WriteFile(legacyPath, []byte(legacyDoc), 0o600); err != nil {
		t.Fatalf("write legacy vault: %v", err)
	}

	migrated, err := domain.OpenVault(legacyPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault legacy: %v", err)
	}

	if got := migrated.Public(); got.Name != "Estate Steward" || got.Language != domain.LanguageEnglish {
		t.Fatalf("legacy migration = (%q, %q), want (Estate Steward, en)", got.Name, got.Language)
	}
}

func TestVault_MaxActiveMissionsValidationAndPersistence(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if got := v.MaxActiveMissions(); got != 0 {
		t.Fatalf("initial MaxActiveMissions = %d, want 0", got)
	}

	for _, bad := range []int{0, -5, domain.MaxMaxActiveMissions + 1} {
		n := bad
		if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{MaxActiveMissions: &n}, time.Now()); !errors.Is(err, domain.ErrInvalidMaxActiveMissions) {
			t.Fatalf("UpdateConfig(%d) = %v, want ErrInvalidMaxActiveMissions", bad, err)
		}
	}

	want := 100

	updated, err := v.UpdateConfig(api.UpdateStewardConfigRequest{MaxActiveMissions: &want}, time.Now())
	if err != nil || updated.MaxActiveMissions != want || v.MaxActiveMissions() != want {
		t.Fatalf("UpdateConfig(100) = (%+v, %d, %v)", updated, v.MaxActiveMissions(), err)
	}

	reopened, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	if reopened.MaxActiveMissions() != want || reopened.Public().MaxActiveMissions != want {
		t.Fatalf("reopened MaxActiveMissions = (%d, %d), want %d", reopened.MaxActiveMissions(), reopened.Public().MaxActiveMissions, want)
	}
}

func TestOpenAICompatProvider_ReasoningEffortNormalizesAndRetriesOn400(t *testing.T) {
	t.Parallel()

	var attempts []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		attempts = append(attempts, body)

		if _, hasEffort := body["reasoning_effort"]; hasEffort {
			http.Error(w, `{"error":{"message":"Unsupported parameter: reasoning_effort"}}`, http.StatusBadRequest)

			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	prov := domain.NewOpenAICompatProvider(domain.ProviderConfig{
		ID:      "openai",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: srv.URL,
		APIKey:  "sk-test-1234",
		Model:   "gpt-4.1-nano",
	}, srv.Client())

	var got strings.Builder

	err := prov.StreamChat(context.Background(), domain.ChatRequest{
		Effort:   "max",
		Messages: []api.StewardMessage{{Role: testRoleUser, Content: "hi"}},
	}, func(ch api.StewardStreamChunk) error {
		if ch.Type == testChunkTextDelta {
			got.WriteString(ch.Text)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat retry failed: %v", err)
	}

	if len(attempts) != 2 || attempts[0]["reasoning_effort"] != "high" {
		t.Fatalf("attempts = %+v, want 2 attempts with first reasoning_effort=high", attempts)
	}

	if _, stillHas := attempts[1]["reasoning_effort"]; stillHas {
		t.Fatalf("second attempt should omit reasoning_effort: %+v", attempts[1])
	}

	if got.String() != "OK" {
		t.Fatalf("got = %q, want OK", got.String())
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
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake pi cli: %v", err)
	}

	agentDir := filepath.Join(dir, ".pi", "agent")
	prov := domain.NewCLIProvider(domain.ProviderConfig{
		ID:        "pi-cli",
		Kind:      api.ProviderKindCLI,
		Binary:    fakeBin,
		ConfigDir: agentDir,
		Model:     "gemini-3.5-flash-lite",
		Effort:    "none",
	}, domain.ProviderFactoryOptions{
		LookPath: func(s string) (string, error) { return s, nil },
	})

	var (
		textOut  strings.Builder
		thinking strings.Builder
		toolEnds []api.StewardToolCall
	)

	err := prov.StreamChat(context.Background(), domain.ChatRequest{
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

		if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
			t.Fatalf("write fake cli: %v", err)
		}

		prov := domain.NewCLIProvider(domain.ProviderConfig{
			ID:        testClaudeCLIID,
			Kind:      api.ProviderKindCLI,
			Binary:    fakeBin,
			ConfigDir: tc.configDir,
		}, domain.ProviderFactoryOptions{
			LookPath: func(s string) (string, error) { return s, nil },
		})

		var got strings.Builder

		err := prov.StreamChat(context.Background(), domain.ChatRequest{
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

func TestVault_RetiredBuiltinsAreDroppedOnLoad(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")
	doc := `{"version":1,"enabled":true,"active_provider":"ollama","providers":[
		{"id":"gemini-cli","kind":"cli","binary":"gemini","builtin":true},
		{"id":"ollama","kind":"openai","builtin":true},
		{"id":"mine","kind":"openai","builtin":false}]}`

	if err := os.WriteFile(vaultPath, []byte(doc), 0o600); err != nil {
		t.Fatalf("write vault: %v", err)
	}

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	pub := v.Public()
	got := make(map[string]string, len(pub.Providers))

	for _, p := range pub.Providers {
		got[p.ID] = p.BaseURL
	}

	for _, id := range []string{"gemini-cli", "ollama"} {
		if _, ok := got[id]; ok {
			t.Errorf("retired provider %q still listed", id)
		}
	}

	if _, ok := got["mine"]; !ok {
		t.Error("custom provider was dropped")
	}

	if got["lmstudio"] != "http://127.0.0.1:1234/v1" {
		t.Errorf("lmstudio base_url = %q", got["lmstudio"])
	}

	if pub.ActiveProvider != testClaudeCLIID {
		t.Errorf("active provider = %q, want claude-cli", pub.ActiveProvider)
	}
}

func TestVaultAtomicity_ValidationAndPersistFailureRollback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vaultPath := filepath.Join(dir, "steward.json")

	v, err := domain.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	// Seed initial valid on-disk file and custom provider.
	enLang := domain.LanguageEnglish
	askMode := domain.PermissionAsk

	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		PermissionMode: &askMode,
		Language:       &enLang,
	}, time.Now()); err != nil {
		t.Fatalf("seed UpdateConfig: %v", err)
	}

	customURL := "http://127.0.0.1:4321/v1"
	customModel := "tiny-v1"

	if _, err := v.UpsertProvider("custom-atomic", api.UpsertStewardProviderRequest{
		Label:   "Custom Atomic",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: &customURL,
		Model:   &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("seed UpsertProvider: %v", err)
	}

	// 1. Validation failure midway through UpdateConfig must NOT mutate permission_mode in memory.
	autoMode := domain.PermissionAutonomous
	badLang := "zz"

	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		PermissionMode: &autoMode,
		Language:       &badLang,
	}, time.Now()); !errors.Is(err, domain.ErrInvalidLanguage) {
		t.Fatalf("UpdateConfig invalid language = %v, want ErrInvalidLanguage", err)
	}

	if got := v.Public(); got.PermissionMode != domain.PermissionAsk || got.Language != domain.LanguageEnglish {
		t.Fatalf("partial in-memory mutation after validation failure: perm=%q lang=%q", got.PermissionMode, got.Language)
	}

	// 2. Persist failure (read-only directory) must NOT mutate in-memory state on UpdateConfig, UpsertProvider, or DeleteProvider.
	assertVaultReadOnlyRollback(t, customURL, customModel, autoMode)
}

func assertVaultReadOnlyRollback(t *testing.T, customURL, customModel, autoMode string) {
	t.Helper()

	roDir := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(roDir, 0o700); err != nil {
		t.Fatalf("mkdir ro: %v", err)
	}

	vRO, err := domain.OpenVault(filepath.Join(roDir, "steward.json"), fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault ro: %v", err)
	}

	if _, err := vRO.UpsertProvider("custom-ro", api.UpsertStewardProviderRequest{
		Label: "Custom RO", Kind: api.ProviderKindOpenAI, BaseURL: &customURL, Model: &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("seed ro custom provider: %v", err)
	}

	if err := os.Chmod(roDir, 0o500); err != nil { //nolint:gosec // test read-only dir for persist rollback proof
		t.Fatalf("chmod roDir 0500: %v", err)
	}

	defer func() { _ = os.Chmod(roDir, 0o700) }() //nolint:gosec // restore dir perms for t.TempDir cleanup

	if _, err := vRO.UpdateConfig(api.UpdateStewardConfigRequest{PermissionMode: &autoMode}, time.Now()); err == nil {
		t.Fatal("UpdateConfig in read-only dir succeeded, want error")
	}

	if got := vRO.Public().PermissionMode; got != domain.PermissionAsk {
		t.Fatalf("UpdateConfig mutated in-memory permission_mode to %q despite persist error", got)
	}

	assertVaultProviderRollback(t, vRO, customURL, customModel)
}

func assertVaultProviderRollback(t *testing.T, vRO *domain.Vault, customURL, customModel string) {
	t.Helper()

	newModel := "tiny-v2"
	if _, err := vRO.UpsertProvider("custom-ro", api.UpsertStewardProviderRequest{Model: &newModel}, time.Now()); err == nil {
		t.Fatal("UpsertProvider in read-only dir succeeded, want error")
	}

	if cfg, _, err := vRO.ResolveProvider("custom-ro"); err != nil || cfg.Model != customModel {
		t.Fatalf("UpsertProvider mutated in-memory model to %q (err=%v) despite persist error", cfg.Model, err)
	}

	if _, err := vRO.UpsertProvider("custom-new-fail", api.UpsertStewardProviderRequest{
		Label: "Should Not Exist", Kind: api.ProviderKindOpenAI, BaseURL: &customURL, Model: &newModel,
	}, time.Now()); err == nil {
		t.Fatal("UpsertProvider new in read-only dir succeeded, want error")
	}

	if _, _, err := vRO.ResolveProvider("custom-new-fail"); !errors.Is(err, domain.ErrProviderUnknown) {
		t.Fatalf("UpsertProvider left new provider in memory after persist error: err=%v", err)
	}

	if err := vRO.DeleteProvider("custom-ro"); err == nil {
		t.Fatal("DeleteProvider in read-only dir succeeded, want error")
	}

	if _, _, err := vRO.ResolveProvider("custom-ro"); err != nil {
		t.Fatalf("DeleteProvider removed provider from memory despite persist error: err=%v", err)
	}
}

func writeFakeResidentCLI(t *testing.T, dir, name, script string) string {
	t.Helper()

	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake resident %s: %v", name, err)
	}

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
			dialect:   domain.DialectClaude,
			wantFlags: []string{"--input-format", "stream-json", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`},
			replyLine: `printf '{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"pid=%s"}}}\n{"type":"result","is_error":false,"result":"ok"}\n' "$$"`,
		},
		{
			name:      "agy",
			dialect:   domain.DialectAgy,
			wantFlags: []string{"--input-format", "stream-json", "--output-format"},
			forbid:    []string{"-p", "--print"},
			replyLine: `printf '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"pid=%s"}}\n{"event":"result","result":{"status":"SUCCESS","response":"ok"}}\n' "$$"`,
		},
		{
			name:      "pi",
			dialect:   domain.DialectPi,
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

			mgr := domain.NewSessionManager(domain.SessionManagerOptions{
				FactoryOpts:   domain.ProviderFactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
				TeardownGrace: 200 * time.Millisecond,
			})
			defer func() { _ = mgr.Close() }()

			cfg := domain.ProviderConfig{ID: tc.name + "-cli", Kind: api.ProviderKindCLI, CLIDialect: tc.dialect, Binary: bin, Model: "fast", Enabled: true}
			req1 := domain.ChatRequest{
				SystemPrompt: "You are Steward.",
				Messages:     []api.StewardMessage{{Role: testRoleUser, Content: "First hello"}},
				Tools:        []api.StewardToolSchema{{Name: testToolListProjects, Description: "List"}},
			}
			req2 := domain.ChatRequest{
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

func runWarmTurnText(t *testing.T, mgr *domain.SessionManager, sid string, cfg domain.ProviderConfig, req domain.ChatRequest) string {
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

	if gotMode != domain.SessionModeWarm {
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

	mgr := domain.NewSessionManager(domain.SessionManagerOptions{
		FactoryOpts:   domain.ProviderFactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
		TeardownGrace: 200 * time.Millisecond,
	})
	defer func() { _ = mgr.Close() }()

	cfg := domain.ProviderConfig{ID: "pi-cli", Kind: api.ProviderKindCLI, CLIDialect: domain.DialectPi, Binary: bin, Enabled: true}
	req := domain.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "hi"}}}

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

	mgr := domain.NewSessionManager(domain.SessionManagerOptions{
		FactoryOpts:   domain.ProviderFactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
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

	cfg := domain.ProviderConfig{ID: "claude-cli", Kind: api.ProviderKindCLI, CLIDialect: domain.DialectClaude, Binary: bin, Enabled: true}
	req := domain.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "ping"}}}

	assertLRUEvictionAndIdleTTL(t, mgr, cfg, req, advance)
	assertBusyLimitAndProcessGroupKill(t, mgr, cfg, req, filepath.Join(gateDir, "hold"), childPIDFile)
}

func assertLRUEvictionAndIdleTTL(
	t *testing.T,
	mgr *domain.SessionManager,
	cfg domain.ProviderConfig,
	req domain.ChatRequest,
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
	mgr *domain.SessionManager,
	cfg domain.ProviderConfig,
	req domain.ChatRequest,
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

		go func(l *domain.SessionLease) {
			defer wg.Done()

			started <- struct{}{}

			_ = mgr.RunTurn(context.Background(), l, req, func(api.StewardStreamChunk) error { return nil })
		}(lease)
	}

	for range 4 {
		<-started
	}

	if _, err := mgr.Acquire("busy-tab-1", cfg, req, 0.2, cfg.ID, ""); !errors.Is(err, domain.ErrSessionBusy) {
		t.Fatalf("duplicate Acquire = %v, want ErrSessionBusy", err)
	}

	if _, err := mgr.Acquire("busy-tab-5", cfg, req, 0.2, cfg.ID, ""); !errors.Is(err, domain.ErrSessionLimitReached) {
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

	mgr := domain.NewSessionManager(domain.SessionManagerOptions{
		FactoryOpts:   domain.ProviderFactoryOptions{LookPath: func(s string) (string, error) { return s, nil }},
		TeardownGrace: 100 * time.Millisecond,
	})

	cfg := domain.ProviderConfig{ID: "claude-cli", Kind: api.ProviderKindCLI, CLIDialect: domain.DialectClaude, Binary: bin, Enabled: true}
	req := domain.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "flood"}}}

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

func TestCLIProvider_ClosingAndTimeout(t *testing.T) {
	t.Parallel()

	prompt := domain.BuildCLIPromptEnvelope(domain.ChatRequest{Closing: "JSON alone.", Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Judge"}}})
	if !strings.HasSuffix(prompt, "JSON alone.") || strings.Contains(prompt, "Steward") {
		t.Errorf("prompt: %q", prompt)
	}

	slow := filepath.Join(t.TempDir(), "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 5\n"), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatal(err)
	}

	prov := domain.NewCLIProvider(domain.ProviderConfig{ID: testClaudeCLIID, Kind: api.ProviderKindCLI, CLIDialect: domain.DialectClaude, Binary: slow},
		domain.ProviderFactoryOptions{Timeout: time.Millisecond, LookPath: func(s string) (string, error) { return s, nil }})

	err := prov.StreamChat(t.Context(), domain.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: "Judge"}}},
		func(api.StewardStreamChunk) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow answer: %v", err)
	}
}

// One argument may have 128 KB on Linux, and everybody on the computer can read it.
func TestCLIProvider_PromptOnStdin(t *testing.T) {
	t.Parallel()

	const answer = `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}}`

	for _, dialect := range []string{domain.DialectClaude, domain.DialectPi} {
		t.Run(dialect, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			bin := filepath.Join(dir, dialect)

			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + dir + "/args'\ncat > '" + dir + "/stdin'\necho '" + answer + "'\n"
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
				t.Fatal(err)
			}

			prov := domain.NewCLIProvider(
				domain.ProviderConfig{ID: dialect, Kind: api.ProviderKindCLI, CLIDialect: dialect, Binary: bin},
				domain.ProviderFactoryOptions{PromptOnStdin: true, LookPath: func(s string) (string, error) { return s, nil }},
			)
			long := strings.Repeat("A decision of the owner. ", 12<<10) + "The end."

			// What the stand-in answers does not matter here, only what it was given.
			_ = prov.StreamChat(t.Context(), domain.ChatRequest{Messages: []api.StewardMessage{{Role: testRoleUser, Content: long}}},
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
