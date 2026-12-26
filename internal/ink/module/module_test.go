package module_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mkubasz/agentink/internal/ink/module"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

var _ platformmodule.Module = (*module.Module)(nil)

func registered(t *testing.T, mux *http.ServeMux, method, path string) bool {
	t.Helper()

	_, pattern := mux.Handler(httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))

	return pattern != ""
}

func TestModule_SocketRoutesServeTheDevices(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	mux := http.NewServeMux()
	m.RegisterSocketRoutes(mux)

	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/v1/devices"},
		{http.MethodPost, "/v1/devices"},
		{http.MethodDelete, "/v1/devices/x"},
	} {
		if !registered(t, mux, r.method, r.path) {
			t.Errorf("%s %s is not registered", r.method, r.path)
		}
	}
}

// security.md #20: the loopback TCP surface never serves the devices.
func TestModule_RegisterRoutesLeavesTheDevicesOff(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)

	if registered(t, mux, http.MethodGet, "/v1/devices") {
		t.Error("RegisterRoutes served /v1/devices on the shared surface")
	}
}

func TestModule_CloseIsIdempotent(t *testing.T) {
	t.Parallel()

	m := module.New(module.Deps{})

	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
