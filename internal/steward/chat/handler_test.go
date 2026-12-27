package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/chat"
	stewardcli "github.com/mkubasz/agentink/internal/steward/domain/cli"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

func newTestStewardMux(t *testing.T, upstream *httptest.Server) *http.ServeMux {
	t.Helper()

	vault, err := stewardvault.OpenVault(filepath.Join(t.TempDir(), "steward.json"), func(string) (string, error) {
		return "", stewardprovider.ErrMissingBinary
	})
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	h := chat.New(chat.Options{
		Vault: vault,
		FactoryOpts: stewardprovider.FactoryOptions{
			HTTPClient: upstream.Client(),
		},
	})

	t.Cleanup(func() { _ = h.Close() })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/steward/config", h.HandleGetConfig)
	mux.HandleFunc("PUT /v1/steward/config", h.HandleUpdateConfig)
	mux.HandleFunc("PUT /v1/steward/providers/{id}", h.HandleUpsertProvider)
	mux.HandleFunc("DELETE /v1/steward/providers/{id}", h.HandleDeleteProvider)
	mux.HandleFunc("POST /v1/steward/test", h.HandleTestProvider)
	mux.HandleFunc("POST /v1/steward/chat", h.HandleChat)
	mux.HandleFunc("POST /v1/steward/sessions/{id}/close", h.HandleCloseSession)

	return mux
}

func doStewardReq(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	mux.ServeHTTP(rec, req)

	return rec
}

func TestStewardHTTPFlow_ConfigProviderTestAndChatStream(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"tiny-model"}]}`))
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Cześć ze włości!\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	mux := newTestStewardMux(t, upstream)

	upsertBody := `{"label":"Cheap Local","kind":"openai","base_url":"` + upstream.URL + `/v1","api_key":"secret-xyz-9999","model":"tiny-model"}`

	rec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/providers/cheap-local", upsertBody)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret-xyz-9999") {
		t.Fatalf("PUT provider failed or leaked secret: %d %s", rec.Code, rec.Body.String())
	}

	rec = doStewardReq(t, mux, http.MethodPut, "/v1/steward/config", `{"active_provider":"cheap-local","permission_mode":"autonomous"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT config = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = doStewardReq(t, mux, http.MethodPost, "/v1/steward/test", `{"provider_id":"cheap-local"}`)

	var testResp api.StewardTestResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &testResp) != nil || !testResp.OK {
		t.Fatalf("POST test failed: %d %s", rec.Code, rec.Body.String())
	}

	chatReq, _ := json.Marshal(api.StewardChatRequest{
		Messages: []api.StewardMessage{{Role: "user", Content: "Hej"}},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/steward/chat", bytes.NewReader(chatReq)))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Cześć ze włości!") || !strings.Contains(rec.Body.String(), `"type":"done"`) {
		t.Fatalf("POST chat unexpected: %d %s", rec.Code, rec.Body.String())
	}

	rec = doStewardReq(t, mux, http.MethodGet, "/v1/steward/config", "")
	if strings.Contains(rec.Body.String(), "secret-xyz-9999") {
		t.Fatalf("raw API key leaked in GET /v1/steward/config")
	}
}

func TestStewardHTTP_LanguageConfigValidation(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.NotFoundHandler())
	defer upstream.Close()

	mux := newTestStewardMux(t, upstream)

	rec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/config", `{"language":"pl"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"language":"pl"`) {
		t.Fatalf("PUT language=pl: %d %s", rec.Code, rec.Body.String())
	}

	badRec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/config", `{"language":"fr"}`)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid language: %d, want 400", badRec.Code)
	}
}

func TestHandlerWarmSession_LifecyclePreHeader409429TestAndSelectiveInvalidation(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix-only fake resident CLI test")
	}

	mux, mgr, upstreamURL, holdFile := setupWarmStewardTestMux(t)

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"bad!","provider_id":"claude-cli","messages":[{"role":"user","content":"hi"}]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid session_id status = %d, want 400", rec.Code)
	}

	assertWarmPIDPreservedAcrossTestAndConfig(t, mux)
	assertWarmCloseAndSwitchToHTTP(t, mux, mgr, upstreamURL)
	assertPreHeaderBusyAndCapErrors(t, mux, mgr, holdFile)
}

func setupWarmStewardTestMux(t *testing.T) (*http.ServeMux, *stewardcli.SessionManager, string, string) {
	t.Helper()

	dir := t.TempDir()
	holdFile := filepath.Join(dir, "hold")
	fakeClaude := filepath.Join(dir, "claude")

	script := "#!/bin/sh\n" +
		"while IFS= read -r _line; do\n" +
		"  while [ -f " + holdFile + " ]; do sleep 0.02; done\n" +
		"  printf '{\"type\":\"stream_event\",\"event\":{\"delta\":{\"type\":\"text_delta\",\"text\":\"pid=%s\"}}}\\n{\"type\":\"result\",\"is_error\":false,\"result\":\"ok\"}\\n' \"$$\"\n" +
		"done\n"
	if err := os.WriteFile(fakeClaude, []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatalf("write fake claude: %v", err)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"http-ok\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	t.Cleanup(upstream.Close)

	lookPath := func(bin string) (string, error) {
		if bin == "claude" || bin == fakeClaude {
			return fakeClaude, nil
		}

		return "", stewardprovider.ErrMissingBinary
	}

	vault, err := stewardvault.OpenVault(filepath.Join(dir, "steward.json"), lookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	mgr := stewardcli.NewSessionManager(stewardcli.SessionManagerOptions{
		FactoryOpts:   stewardprovider.FactoryOptions{HTTPClient: upstream.Client(), LookPath: lookPath},
		MaxSessions:   4,
		TeardownGrace: 100 * time.Millisecond,
	})

	h := chat.New(chat.Options{
		Vault:          vault,
		FactoryOpts:    stewardprovider.FactoryOptions{HTTPClient: upstream.Client(), LookPath: lookPath},
		SessionManager: mgr,
	})

	t.Cleanup(func() { _ = h.Close() })

	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/steward/config", h.HandleUpdateConfig)
	mux.HandleFunc("PUT /v1/steward/providers/{id}", h.HandleUpsertProvider)
	mux.HandleFunc("POST /v1/steward/test", h.HandleTestProvider)
	mux.HandleFunc("POST /v1/steward/chat", h.HandleChat)
	mux.HandleFunc("POST /v1/steward/sessions/{id}/close", h.HandleCloseSession)

	return mux, mgr, upstream.URL, holdFile
}

func assertWarmPIDPreservedAcrossTestAndConfig(t *testing.T, mux *http.ServeMux) {
	t.Helper()

	pid1 := extractWarmPID(t, doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"warm-tab-0001","provider_id":"claude-cli","messages":[{"role":"user","content":"turn1"}]}`))

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/test", `{"provider_id":"claude-cli","ping":false}`); rec.Code != http.StatusOK {
		t.Fatalf("POST test status = %d", rec.Code)
	}

	if rec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/config", `{"permission_mode":"autonomous"}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT unrelated config status = %d", rec.Code)
	}

	pid2 := extractWarmPID(t, doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"warm-tab-0001","provider_id":"claude-cli","messages":[{"role":"user","content":"turn2"}],"delta_messages":[{"role":"user","content":"turn2"}]}`))
	if pid1 != pid2 {
		t.Fatalf("PID changed across test + unrelated config: %q vs %q", pid1, pid2)
	}

	if rec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/config", `{"system_prompt":"New instructions"}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT system_prompt status = %d", rec.Code)
	}

	pid3 := extractWarmPID(t, doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"warm-tab-0001","provider_id":"claude-cli","messages":[{"role":"user","content":"turn3"}]}`))
	if pid3 == pid2 {
		t.Fatalf("PID did not rotate after system_prompt change: still %q", pid3)
	}
}

func assertWarmCloseAndSwitchToHTTP(t *testing.T, mux *http.ServeMux, mgr *stewardcli.SessionManager, upstreamURL string) {
	t.Helper()

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/sessions/bad!/close", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("close bad id status = %d, want 400", rec.Code)
	}

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/sessions/warm-tab-0001/close", `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"closed":true`) {
		t.Fatalf("close first status = %d body=%s", rec.Code, rec.Body.String())
	}

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/sessions/warm-tab-0001/close", `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"closed":false`) {
		t.Fatalf("close second status = %d body=%s", rec.Code, rec.Body.String())
	}

	_ = extractWarmPID(t, doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"warm-tab-switch","provider_id":"claude-cli","messages":[{"role":"user","content":"hi"}]}`))
	if mgr.ActiveCount() != 1 {
		t.Fatalf("ActiveCount = %d, want 1 before switch", mgr.ActiveCount())
	}

	upsertBody := `{"label":"HTTP Test","kind":"openai","base_url":"` + upstreamURL + `/v1","api_key":"k-123","model":"tiny"}`
	if rec := doStewardReq(t, mux, http.MethodPut, "/v1/steward/providers/http-test", upsertBody); rec.Code != http.StatusOK {
		t.Fatalf("PUT http-test status = %d", rec.Code)
	}

	if rec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"warm-tab-switch","provider_id":"http-test","messages":[{"role":"user","content":"hi"}]}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"session_mode":"oneshot"`) {
		t.Fatalf("switch to openai status = %d body=%s", rec.Code, rec.Body.String())
	}

	if mgr.ActiveCount() != 0 {
		t.Fatalf("ActiveCount = %d after switch to openai, want 0", mgr.ActiveCount())
	}
}

func assertPreHeaderBusyAndCapErrors(t *testing.T, mux *http.ServeMux, mgr *stewardcli.SessionManager, holdFile string) {
	t.Helper()

	if err := os.WriteFile(holdFile, []byte("1"), 0o600); err != nil {
		t.Fatalf("write hold: %v", err)
	}

	var wg sync.WaitGroup

	for i := range 4 {
		sid := "concurrent-tab-00" + string(rune('1'+i))

		wg.Add(1)

		go func(id string) {
			defer wg.Done()

			_ = doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"`+id+`","provider_id":"claude-cli","messages":[{"role":"user","content":"hold"}]}`)
		}(sid)
	}

	deadline := time.Now().Add(time.Minute)
	for mgr.ActiveCount() < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if mgr.ActiveCount() != 4 {
		t.Fatalf("expected 4 active streaming sessions, got %d", mgr.ActiveCount())
	}

	busyRec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"concurrent-tab-001","provider_id":"claude-cli","messages":[{"role":"user","content":"dup"}]}`)
	if busyRec.Code != http.StatusConflict || strings.Contains(busyRec.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("busy response = %d ct=%q body=%s, want 409 JSON", busyRec.Code, busyRec.Header().Get("Content-Type"), busyRec.Body.String())
	}

	capRec := doStewardReq(t, mux, http.MethodPost, "/v1/steward/chat", `{"session_id":"concurrent-tab-005","provider_id":"claude-cli","messages":[{"role":"user","content":"fifth"}]}`)
	if capRec.Code != http.StatusTooManyRequests || strings.Contains(capRec.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("cap response = %d ct=%q body=%s, want 429 JSON", capRec.Code, capRec.Header().Get("Content-Type"), capRec.Body.String())
	}

	_ = os.Remove(holdFile)

	wg.Wait()
}

func extractWarmPID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	if rec.Code != http.StatusOK {
		t.Fatalf("chat status = %d body=%s", rec.Code, rec.Body.String())
	}

	for line := range strings.SplitSeq(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}

		var ch api.StewardStreamChunk
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ch); err == nil && ch.Type == "text_delta" {
			return strings.TrimSpace(ch.Text)
		}
	}

	t.Fatalf("no text_delta PID found in SSE body: %s", rec.Body.String())

	return ""
}
