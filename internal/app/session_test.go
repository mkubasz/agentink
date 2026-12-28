package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/session"
)

// sessionClient dials the hub's session channel and says hello.
func sessionClient(t *testing.T, srv *httptest.Server, token string) (*websocket.Conn, int, error) {
	t.Helper()

	hdr := http.Header{}
	if token != "" {
		hdr.Set("Authorization", "Bearer "+token)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v1/session", &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: []string{session.Subprotocol}})

	status := 0

	if resp != nil {
		status = resp.StatusCode
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}

	if c != nil {
		t.Cleanup(func() { _ = c.CloseNow() })
	}

	return c, status, err
}

func exchange(t *testing.T, c *websocket.Conn, msg string) map[string]any {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if msg != "" {
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}

	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	if err := contracts.Validate(session.Contract, data); err != nil {
		t.Fatalf("frame breaks the contract: %v\n%s", err, data)
	}

	var f map[string]any
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}

	return f
}

const helloMsg = `{"type":"hello","version":1,"profile":"default","client":{"kind":"client","name":"iPad","device_id":"ipad-1"}}`

func TestApp_SessionChannelOnTheRemoteListener(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.RemoteHandler())
	t.Cleanup(srv.Close)

	refusedWithoutAClientToken(t, a, srv)

	c, _, err := sessionClient(t, srv, token)
	if err != nil {
		t.Fatalf("dial with a client token: %v", err)
	}

	if w := exchange(t, c, helloMsg); w["type"] != "welcome" || w["replay"] != "none" {
		t.Fatalf("welcome = %v", w)
	}

	// The first real command goes through the decider into the profile's event log.
	var ack, ev map[string]any

	if first := exchange(t, c, `{"type":"command","id":"c1","name":"note.add","expected_version":0,"payload":{"text":"hello hub"}}`); first["type"] == "ack" {
		ack, ev = first, exchange(t, c, "")
	} else {
		ev, ack = first, exchange(t, c, "")
	}

	if ack["status"] != "accepted" || ev["name"] != "note_added" {
		t.Fatalf("ack = %v, event = %v", ack, ev)
	}

	// Revoking the device from the CLI socket closes the open channel with bye revoked.
	del := httptest.NewRecorder()
	a.Handler().ServeHTTP(del, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "http://unix/v1/devices/ipad", http.NoBody))

	if del.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", del.Code)
	}

	if bye := exchange(t, c, ""); bye["type"] != "bye" || bye["code"] != "revoked" {
		t.Fatalf("got %v, want bye revoked", bye)
	}
}

func TestApp_SessionChannelOnTheShellSocketNeedsNoToken(t *testing.T) {
	t.Parallel()

	a, _ := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.ShellHandler())
	t.Cleanup(srv.Close)

	c, _, err := sessionClient(t, srv, "")
	if err != nil {
		t.Fatalf("dial the shell socket: %v", err)
	}

	if w := exchange(t, c, helloMsg); w["type"] != "welcome" {
		t.Fatalf("welcome = %v", w)
	}
}

func TestApp_SessionChannelIsNotOnTheLoopbackWebListener(t *testing.T) {
	t.Parallel()

	a, token := remoteHub(t, config.Config{})
	srv := httptest.NewServer(a.WebHandler())
	t.Cleanup(srv.Close)

	if _, status, err := sessionClient(t, srv, token); err == nil || status == http.StatusSwitchingProtocols {
		t.Fatalf("the loopback web listener upgraded a session: status %d, err %v", status, err)
	}
}

// refusedWithoutAClientToken checks that no token, a reader's token and an unknown one get 401.
func refusedWithoutAClientToken(t *testing.T, a *app.App, srv *httptest.Server) {
	t.Helper()

	readerBody, _ := json.Marshal(api.AddDeviceRequest{Name: "kindle", Kind: "reader", Projects: []string{"demo"}})
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://unix/v1/devices", bytes.NewReader(readerBody)))

	var reader api.AddDeviceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &reader); err != nil || reader.Token == "" {
		t.Fatalf("add reader: %d %s", rec.Code, rec.Body.String())
	}

	for name, tok := range map[string]string{"no token": "", "reader token": reader.Token, "unknown token": "nope"} {
		if _, status, err := sessionClient(t, srv, tok); err == nil || status != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, err %v, want 401", name, status, err)
		}
	}
}
