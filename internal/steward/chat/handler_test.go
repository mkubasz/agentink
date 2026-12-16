package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/chat"
	"github.com/mkubasz/agentink/internal/steward/domain"
)

func newTestStewardMux(t *testing.T, upstream *httptest.Server) *http.ServeMux {
	t.Helper()

	vault, err := domain.OpenVault(filepath.Join(t.TempDir(), "steward.json"), func(string) (string, error) {
		return "", domain.ErrMissingBinary
	})
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	h := chat.New(chat.Options{
		Vault: vault,
		FactoryOpts: domain.ProviderFactoryOptions{
			HTTPClient: upstream.Client(),
		},
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/steward/config", h.HandleGetConfig)
	mux.HandleFunc("PUT /v1/steward/config", h.HandleUpdateConfig)
	mux.HandleFunc("PUT /v1/steward/providers/{id}", h.HandleUpsertProvider)
	mux.HandleFunc("DELETE /v1/steward/providers/{id}", h.HandleDeleteProvider)
	mux.HandleFunc("POST /v1/steward/test", h.HandleTestProvider)
	mux.HandleFunc("POST /v1/steward/chat", h.HandleChat)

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
