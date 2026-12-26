package module_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mkubasz/agentink/internal/inbox/module"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

func TestModule_RegistersTheQuestionRoutes(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/inbox"},
		{http.MethodPost, "/v1/questions"},
		{http.MethodGet, "/v1/questions/x"},
		{http.MethodPost, "/v1/questions/x/answer"},
		{http.MethodPost, "/v1/questions/confirm-batch"},
		{http.MethodPost, "/v1/questions/x/withdraw"},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody)
		if _, pattern := mux.Handler(req); pattern == "" {
			t.Errorf("%s %s is not registered", tc.method, tc.path)
		}
	}
}

func TestModule_EmptyInboxIsAList(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/inbox", http.NoBody))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/inbox = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
