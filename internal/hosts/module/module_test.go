package module_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/hosts/module"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

const hostsPath = "/v1/hosts"

const attentionPath = "/v1/hosts/h/attention/a"

func registered(mux *http.ServeMux, method, path string) bool {
	_, pattern := mux.Handler(httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))

	return pattern != ""
}

func newModule(t *testing.T) *module.Module {
	t.Helper()

	m := module.New(module.Deps{Known: func(string) bool { return true }, Addr: func() string { return "" }})

	link, err := hostlink.New(hostlink.Config{Hosts: m.Hosts(), Dir: filepath.Join(t.TempDir(), "links")})
	if err != nil {
		t.Fatal(err)
	}

	m.SetLink(link)

	return m
}

func TestModule_SocketServesTheMachines(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	newModule(t).RegisterSocketRoutes(mux)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, hostsPath},
		{http.MethodPost, hostsPath},
		{http.MethodPost, "/v1/hosts/h/projects/p"},
		{http.MethodPost, "/v1/hosts/h/ssh"},
		{http.MethodDelete, "/v1/hosts/h"},
		{http.MethodDelete, attentionPath},
	} {
		if !registered(mux, tc.method, tc.path) {
			t.Errorf("%s %s is not registered on the socket", tc.method, tc.path)
		}
	}
}

func TestModule_WebOnlyListsAndDismissesBehindTheGuard(t *testing.T) {
	t.Parallel()

	guarded := 0
	mux := http.NewServeMux()
	newModule(t).RegisterWebRoutes(mux, func(next http.Handler) http.Handler {
		guarded++

		return next
	})

	if guarded != 2 {
		t.Errorf("guard wrapped %d handlers, want 2", guarded)
	}

	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, hostsPath, true},
		{http.MethodDelete, attentionPath, true},
		{http.MethodPost, hostsPath, false},
		{http.MethodDelete, "/v1/hosts/h", false},
	} {
		if got := registered(mux, tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s registered = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestModule_SharedRoutesAreEmpty(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	newModule(t).RegisterRoutes(mux)

	if registered(mux, http.MethodGet, hostsPath) {
		t.Error("machines are on the socket only, not on both surfaces")
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := newModule(t)
	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
