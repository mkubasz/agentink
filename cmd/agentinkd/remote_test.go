package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

func runRemote(t *testing.T, extra ...string) (code int, stderr string) {
	t.Helper()

	tmp := t.TempDir()

	sockDir, err := os.MkdirTemp("", "rem") //nolint:usetesting // t.TempDir carries the test name, which can exceed macOS's 104-byte Unix socket limit
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	var out, errOut bytes.Buffer

	args := append([]string{"--data=" + tmp, "--socket=" + filepath.Join(sockDir, "s")},
		strings.Fields("--http-listen=off --webdav-listen=off --render=off --obsidian-backup=off --rex-bin=off")...)
	args = append(args, extra...)

	code = run(ctx, args, &out, &errOut)

	return code, errOut.String()
}

func TestRun_RemoteListenOffLoopbackWithoutTLSRefusesToStart(t *testing.T) {
	t.Parallel()

	code, stderr := runRemote(t, "--remote-listen", "0.0.0.0:0")
	if code != 1 || !strings.Contains(stderr, "TLS") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func TestRun_RemoteListenOffLoopbackWithoutAClientTokenRefusesToStart(t *testing.T) {
	t.Parallel()

	code, stderr := runRemote(t, "--remote-listen", "0.0.0.0:0", "--remote-tls-proxy")
	if code != 1 || !strings.Contains(stderr, "client token") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func newHubWithClient(t *testing.T, cfg config.Config) (*app.App, string) {
	t.Helper()

	cfg.DataDir = t.TempDir()
	cfg.RenderOff = true

	a, err := app.New(cfg, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	return a, ""
}

func addClient(t *testing.T, a *app.App) string {
	t.Helper()

	body, _ := json.Marshal(api.AddDeviceRequest{Name: "ipad", Kind: "client"})
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/devices", bytes.NewReader(body)))

	var res api.AddDeviceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Token == "" {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}

	return res.Token
}

func TestBindRemote_OffByDefault(t *testing.T) {
	t.Parallel()

	a, _ := newHubWithClient(t, config.Config{})

	bl, ok, err := bindRemote(t.Context(), config.Config{}, a, nil)
	if err != nil || ok || bl.ln != nil {
		t.Fatalf("bound %v %v %v", bl, ok, err)
	}
}

func TestBindRemote_LoopbackNeedsNeitherTLSNorATokenToStartButStillAuthenticates(t *testing.T) {
	t.Parallel()

	cfg := config.Config{RemoteListen: "127.0.0.1:0"}
	a, _ := newHubWithClient(t, cfg)

	bl, ok, err := bindRemote(t.Context(), cfg, a, nil)
	if err != nil || !ok {
		t.Fatalf("bind: %v %v", ok, err)
	}

	t.Cleanup(func() { _ = bl.ln.Close() })

	srv := httptest.NewUnstartedServer(bl.handler)
	srv.Listener = bl.ln
	srv.Start()

	t.Cleanup(srv.Close)

	get := func(token string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/v1/status", http.NoBody)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = res.Body.Close()

		return res.StatusCode
	}

	if code := get(""); code != http.StatusUnauthorized {
		t.Fatalf("no token over loopback = %d", code)
	}

	if code := get(addClient(t, a)); code != http.StatusOK {
		t.Fatalf("token over loopback = %d", code)
	}
}

func TestBindRemote_OffLoopbackNeedsAClientToken(t *testing.T) {
	t.Parallel()

	cfg := config.Config{RemoteListen: "127.0.0.1:0", RemoteTLSProxy: true}
	a, _ := newHubWithClient(t, cfg)

	// 127.0.0.1 is loopback, so use the wildcard to take the strict path.
	cfg.RemoteListen = "0.0.0.0:0"

	if _, _, err := bindRemote(t.Context(), cfg, a, nil); !errors.Is(err, errNoClientToken) {
		t.Fatalf("err = %v", err)
	}

	addClient(t, a)

	bl, ok, err := bindRemote(t.Context(), cfg, a, nil)
	if err != nil || !ok {
		t.Fatalf("bind: %v %v", ok, err)
	}

	_ = bl.ln.Close()
}
