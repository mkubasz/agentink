package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
	"github.com/mkubasz/agentink/desktop/shell/tunnel"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// gatewayFor runs agentink-web --tunnel in front of hub, without a vendor's program, and returns
// the address the program would publish.
func gatewayFor(t *testing.T, hub string) string {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	started, done := make(chan string, 1), make(chan error, 1)

	o := &tunnelOptions{
		id: mine, listen: anyPort, hub: hub, dir: definition(t, serves),
		run: func(ctx context.Context, e tunnel.Endpoint, _ io.Writer) error {
			started <- e.Args[len(e.Args)-1]

			<-ctx.Done()

			return nil
		},
	}

	go func() { done <- o.serve(ctx, "", io.Discard) }()

	select {
	case base := <-started:
		t.Cleanup(func() {
			cancel()

			if err := <-done; err != nil {
				t.Errorf("serve = %v, want nil after the context ended", err)
			}
		})

		return base
	case err := <-done:
		cancel()
		t.Fatalf("ended early: %v", err)

		return ""
	}
}

// TestGateway_AgainstARealHub: the rules of ADR 0068 hold through the gateway, an answer goes
// through under the device's name, and revoking the device ends its session and its open stream.
// It is here because nothing below desktop/shell may import the hub: just shell-crosscheck builds
// that tree for systems the hub's database has no library for.
func TestGateway_AgainstARealHub(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	local := httptest.NewServer(a.Handler())
	t.Cleanup(local.Close)

	remote := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(remote.Close)

	open := httptest.NewServer(a.WebHandler())
	t.Cleanup(open.Close)

	if err := gateway.CheckHub(t.Context(), open.URL); !errors.Is(err, gateway.ErrHubNotGated) {
		t.Errorf("CheckHub(local web API) = %v, want ErrHubNotGated", err)
	}

	var added api.AddDeviceResponse

	hubDo(t, http.MethodPost, local.URL+"/v1/devices", `{"name":"tablet","kind":"client"}`, &added)

	base := gatewayFor(t, remote.URL)

	in := send(t, http.MethodPost, base, "/login", "token="+added.Token, nil) //nolint:bodyclose // send closes it
	if in.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign-in = %d", in.StatusCode)
	}

	status := func(method, path, body string) int {
		return send(t, method, base, path, body, in.Cookies()).StatusCode //nolint:bodyclose // send closes it
	}

	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "/v1/status", "", http.StatusOK},
		{http.MethodPost, "/v1/missions", "{}", http.StatusForbidden},
		{http.MethodGet, "/v1/devices", "", http.StatusNotFound},
	} {
		if got := status(tc.method, tc.path, tc.body); got != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, got, tc.want)
		}
	}

	answerFromTheTablet(t, local.URL, func(path, body string) int { return status(http.MethodPost, path, body) })

	events := send(t, http.MethodGet, base, "/v1/events", "", in.Cookies()) //nolint:bodyclose // send closes it
	revokeDuringAStream(t, local.URL, events)

	if got := status(http.MethodGet, "/v1/status", ""); got != http.StatusUnauthorized {
		t.Errorf("after revoking the device = %d, want 401", got)
	}

	if got := status(http.MethodGet, "/", ""); got != http.StatusSeeOther {
		t.Errorf("GET / with the ended session = %d, want 303", got)
	}
}

// answerFromTheTablet asks a question on the hub's own machine and answers it through the gateway.
func answerFromTheTablet(t *testing.T, hub string, answerWith func(path, body string) int) {
	t.Helper()

	reg, err := json.Marshal(api.RegisterProjectRequest{Slug: "demo", Name: "Demo", Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	hubDo(t, http.MethodPost, hub+"/v1/projects", string(reg), nil)

	var asked api.AskResponse

	hubDo(t, http.MethodPost, hub+"/v1/questions",
		`{"project":"demo","question":{"kind":"decision","title":"Ship it?","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}}`, &asked)

	question := "/v1/questions/" + asked.QuestionID
	if got := answerWith(question+"/answer", fmt.Sprintf(`{"question_rev":%d,"fields":{},"words":"yes"}`, asked.Rev)); got != http.StatusOK {
		t.Errorf("an answer = %d, want 200", got)
	}

	var (
		answered api.Question
		answer   struct{ Source struct{ Device string } }
	)

	hubDo(t, http.MethodGet, hub+question, "", &answered)

	if err := json.Unmarshal(answered.Answer, &answer); err != nil || answered.Words != "yes" || answer.Source.Device != "tablet" {
		t.Errorf("the hub holds %q from %q (%v), want yes from tablet", answered.Words, answer.Source.Device, err)
	}
}

// revokeDuringAStream revokes the tablet while events, its event stream, is open.
func revokeDuringAStream(t *testing.T, hub string, events *http.Response) {
	t.Helper()

	if n, err := events.Body.Read(make([]byte, 1)); events.StatusCode != http.StatusOK || n != 1 {
		t.Fatalf("event stream = %d, %v", events.StatusCode, err)
	}

	ended := make(chan struct{})

	go func() {
		defer close(ended)

		_, _ = io.Copy(io.Discard, events.Body)
	}()

	hubDo(t, http.MethodDelete, hub+"/v1/devices/tablet", "", nil)

	select {
	case <-ended:
	case <-time.After(patience):
		t.Fatal("the event stream of a revoked device is still open")
	}
}

// hubDo asks the hub as its own machine does and reads the answer into out, unless that is nil.
func hubDo(t *testing.T, method, target, body string, out any) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = res.Body.Close() }()

	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode >= http.StatusBadRequest {
		t.Fatalf("%s %s: %d %s (%v)", method, target, res.StatusCode, raw, err)
	}

	if out == nil {
		return
	}

	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s %s: %s: %v", method, target, raw, err)
	}
}
