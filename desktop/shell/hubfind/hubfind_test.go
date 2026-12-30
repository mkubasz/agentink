package hubfind_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/hubfind"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// socketDir is short: a Unix socket path has a small OS limit that t.TempDir can exceed on macOS.
func socketDir(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("/tmp", "hubfind") //nolint:usetesting // t.TempDir is too long for a Unix socket on macOS
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func serveHub(t *testing.T, socket string, h http.HandlerFunc) {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	srv := &http.Server{Handler: h} //nolint:gosec // a test server on a private socket

	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })
}

func statusHub(httpURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status" {
			http.NotFound(w, r)

			return
		}

		httpapi.WriteJSON(w, http.StatusOK, api.Status{Version: "abc1234", DataDir: "/data", HTTP: httpURL})
	}
}

func TestFind_RunningHub(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ reported, want string }{
		"loopback":       {"http://127.0.0.1:11975", "http://127.0.0.1:11975"},
		"all interfaces": {"http://[::]:11975", "http://127.0.0.1:11975"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			data := socketDir(t)
			serveHub(t, filepath.Join(data, "agentink.sock"), statusHub(tc.reported))

			got, err := hubfind.Find(context.Background(), env(map[string]string{config.EnvData: data}))
			if err != nil {
				t.Fatal(err)
			}

			if want := (hubfind.Hub{URL: tc.want, Version: "abc1234", DataDir: "/data"}); got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestFind_NoHubRunning(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(socketDir(t), "agentink.sock")

	stale := filepath.Join(socketDir(t), "agentink.sock")

	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}

	ln.SetUnlinkOnClose(false)

	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}

	for name, socket := range map[string]string{"no socket": missing, "socket of a killed hub": stale} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := hubfind.Find(context.Background(), env(map[string]string{config.EnvSocket: socket}))
			if !errors.Is(err, hubfind.ErrNotRunning) {
				t.Fatalf("got %v, want ErrNotRunning", err)
			}
		})
	}
}

func TestFind_HubThatCannotBeUsedIsNotReportedAsMissing(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		want    error
	}{
		"web API off":          {statusHub(config.HTTPOff), hubfind.ErrNoWebAPI},
		"web API not reported": {statusHub(""), hubfind.ErrNoWebAPI},
		"not loopback":         {statusHub("http://192.0.2.7:11975"), nil},
		"status fails": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "broken", http.StatusInternalServerError)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			socket := filepath.Join(socketDir(t), "agentink.sock")
			serveHub(t, socket, tc.handler)

			_, err := hubfind.Find(context.Background(), env(map[string]string{config.EnvSocket: socket}))
			if err == nil || errors.Is(err, hubfind.ErrNotRunning) {
				t.Fatalf("got %v, want an error other than ErrNotRunning", err)
			}

			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}
