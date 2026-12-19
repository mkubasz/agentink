package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
