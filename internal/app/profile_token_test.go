package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const (
	kindClient = "client"
	profGhost  = "ghost"
)

// tokenHub is a two-profile hub with three client tokens: bound to alpha, bound to beta, and a
// legacy one with no scope. Alpha and beta already hold marked data (so both are composed).
type tokenHub struct {
	a                        *app.App
	alpha, beta, legacy, dir string
}

func newTokenHub(t *testing.T) tokenHub {
	t.Helper()

	a, dir := newTwoProfileHub(t)
	h := a.Handler()

	add := func(name string, scope *api.DeviceScope) string {
		rec := asProfile(t, h, http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: name, Kind: kindClient, Scope: scope})
		mustCode(t, rec, http.StatusCreated)

		var res api.AddDeviceResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}

		return res.Token
	}

	th := tokenHub{
		a: a, dir: dir,
		alpha:  add("a-ipad", &api.DeviceScope{Profile: profAlpha}),
		beta:   add("b-ipad", &api.DeviceScope{Profile: profBeta}),
		legacy: add("old-ipad", nil),
	}

	writeMarked(t, h, profAlpha, alphaMark)
	writeMarked(t, h, profBeta, betaMark)

	return th
}

func remoteAs(t *testing.T, h http.Handler, method, path, token, profile, body string) *httptest.ResponseRecorder {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), method, "https://hub.example"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:44444"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)

	if profile != "" {
		r.Header.Set(tenancy.ProfileHeader, profile)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	return rec
}

// G10, routes: a token of one profile reaches that profile and no other, whatever the header says;
// a token with no scope is bound to the default profile.
func TestTokens_ATokenOpensItsOwnProfileAndNoOther(t *testing.T) {
	t.Parallel()

	th := newTokenHub(t)
	h := th.a.RemoteHandler()

	for _, tc := range []struct {
		name, token, header string
		code                int
		has, hasNot         string
	}{
		{"alpha, no header", th.alpha, "", http.StatusOK, strings.ToLower(alphaMark), strings.ToLower(betaMark)},
		{"alpha, its own header", th.alpha, profAlpha, http.StatusOK, strings.ToLower(alphaMark), strings.ToLower(betaMark)},
		{"alpha asks for beta", th.alpha, profBeta, http.StatusForbidden, "", strings.ToLower(betaMark)},
		{"alpha asks for default", th.alpha, "default", http.StatusForbidden, "", ""},
		{"alpha, a traversing header", th.alpha, "../beta", http.StatusBadRequest, "", strings.ToLower(betaMark)},
		{"beta, no header", th.beta, "", http.StatusOK, strings.ToLower(betaMark), strings.ToLower(alphaMark)},
		{"beta asks for alpha", th.beta, profAlpha, http.StatusForbidden, "", strings.ToLower(alphaMark)},
		{"legacy, no header", th.legacy, "", http.StatusOK, "", strings.ToLower(alphaMark)},
		{"legacy asks for alpha", th.legacy, profAlpha, http.StatusForbidden, "", strings.ToLower(alphaMark)},
	} {
		rec := remoteAs(t, h, http.MethodGet, pathProjects, tc.token, tc.header, "")
		body := strings.ToLower(rec.Body.String())

		if rec.Code != tc.code || (tc.has != "" && !strings.Contains(body, tc.has)) || (tc.hasNot != "" && strings.Contains(body, tc.hasNot)) {
			t.Errorf("%s: %d %.200s", tc.name, rec.Code, body)
		}
	}

	// Every parameterless profile GET of the golden, with token alpha asking for beta, is refused.
	for _, path := range profileGETs(t) {
		if rec := remoteAs(t, h, http.MethodGet, path, th.alpha, profBeta, ""); rec.Code != http.StatusForbidden {
			t.Errorf("GET %s with alpha's token and beta's header = %d, want 403", path, rec.Code)
		}
	}
}

// The profile list shows a bound token its own profile only, and creating a profile is the owner's act.
func TestTokens_AProfileListAndCreationAreScoped(t *testing.T) {
	t.Parallel()

	th := newTokenHub(t)
	h := th.a.RemoteHandler()

	rec := remoteAs(t, h, http.MethodGet, "/v1/profiles", th.alpha, "", "")
	mustCode(t, rec, http.StatusOK)

	var list api.ProfileList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Profiles) != 1 || list.Profiles[0].Slug != profAlpha {
		t.Fatalf("alpha's token lists %+v, %v", list, err)
	}

	mustCode(t, remoteAs(t, h, http.MethodPost, "/v1/profiles", th.alpha, "", `{"slug":"mine"}`), http.StatusForbidden)

	// The owner's local socket still lists and creates.
	mustCode(t, asProfile(t, th.a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: "mine"}), http.StatusCreated)
}

// Adding a client for a profile that does not exist is a 404; a bad slug a 400; the scope shows in the list.
func TestTokens_AClientIsBoundOnlyToAProfileThatExists(t *testing.T) {
	t.Parallel()

	th := newTokenHub(t)
	h := th.a.Handler()

	mustCode(t, asProfile(t, h, http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: "ghost-ipad", Kind: kindClient, Scope: &api.DeviceScope{Profile: profGhost}}), http.StatusNotFound)
	mustCode(t, asProfile(t, h, http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: "bad-ipad", Kind: kindClient, Scope: &api.DeviceScope{Profile: "../x"}}), http.StatusBadRequest)
	mustCode(t, asProfile(t, h, http.MethodPost, devicesPath, "", api.AddDeviceRequest{Name: "r", Projects: []string{strings.ToLower(alphaMark)}, Scope: &api.DeviceScope{Profile: profAlpha}}), http.StatusBadRequest)

	list := asProfile(t, h, http.MethodGet, devicesPath, "", nil).Body.String()
	for _, want := range []string{`"name":"a-ipad"`, `"scope":{"user":"owner","profile":"alpha"}`, `"scope":{"user":"owner","profile":"default"}`} {
		if !strings.Contains(list, want) {
			t.Errorf("GET /v1/devices lacks %s: %s", want, list)
		}
	}
}

// Opening a second profile must not replace the instance's device registry: tokens keep working after it.
func TestTokens_OpeningAProfileKeepsTheDeviceRegistry(t *testing.T) {
	t.Parallel()

	th := newTokenHub(t) // alpha and beta were composed after the tokens were made

	for name, token := range map[string]string{"alpha": th.alpha, "beta": th.beta, "legacy": th.legacy} {
		if rec := remoteAs(t, th.a.RemoteHandler(), http.MethodGet, "/v1/status", token, "", ""); rec.Code != http.StatusOK {
			t.Errorf("%s token after composing profiles = %d: %s", name, rec.Code, rec.Body.String())
		}
	}
}

// G10, channel: a token bound to alpha cannot open beta's channel, answers in alpha's inbox only,
// and a revocation closes its socket.
func TestTokens_TheChannelIsBoundToTheTokensProfile(t *testing.T) {
	t.Parallel()

	th := newTokenHub(t)
	srv := httptest.NewServer(th.a.RemoteHandler())
	t.Cleanup(srv.Close)

	hello := func(profile string) string {
		return fmt.Sprintf(`{"type":"hello","version":1,"profile":%q,"client":{"kind":"client","name":"iPad","device_id":"ipad-1"}}`, profile)
	}

	// A hello for another profile is refused with bye unauthorized.
	c, _, err := sessionClient(t, srv, th.alpha)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	if bye := exchange(t, c, hello(profBeta)); bye["type"] != "bye" || bye["code"] != "unauthorized" {
		t.Fatalf("hello for beta with alpha's token = %v, want bye unauthorized", bye)
	}

	// Its own profile opens, and an answer lands in alpha's inbox, not in beta's or the default's.
	c, _, err = sessionClient(t, srv, th.alpha)
	if err != nil {
		t.Fatal(err)
	}

	if w := exchange(t, c, hello(profAlpha)); w["type"] != frameWelcome || w["profile"] != profAlpha {
		t.Fatalf("welcome = %v", w)
	}

	asked := askIn(t, th.a, profAlpha, alphaMark)
	cmd := fmt.Sprintf(`{"type":"command","id":"c1","name":"inbox.answer","payload":{"question_id":%q,"question_rev":%d,"words":"yes"}}`, asked.QuestionID, asked.Rev)

	if ack := exchange(t, c, cmd); ack["type"] == "ack" && ack["status"] != statusAccepted {
		t.Fatalf("answer = %v", ack)
	}

	if body := asProfile(t, th.a.Handler(), http.MethodGet, "/v1/questions/"+asked.QuestionID, profAlpha, nil).Body.String(); !strings.Contains(body, "confirmed") {
		t.Errorf("the answer did not land in alpha's inbox: %s", body)
	}

	// A header for another profile never reaches the upgrade.
	if _, status, _ := sessionClientAs(t, srv, th.alpha, profBeta); status != http.StatusForbidden {
		t.Errorf("upgrade with alpha's token and beta's header = %d, want 403", status)
	}

	revokeAndExpectBye(t, th, c)
}

// revokeAndExpectBye revokes alpha's device from the instance's socket (revocation is host-level) and
// waits for the open channel to say bye revoked.
func revokeAndExpectBye(t *testing.T, th tokenHub, c *websocket.Conn) {
	t.Helper()

	mustCode(t, asProfile(t, th.a.Handler(), http.MethodDelete, "/v1/devices/a-ipad", "", nil), http.StatusNoContent)

	for range 3 { // the answer's event may still be in flight before the bye
		if bye := exchange(t, c, ""); bye["type"] == "bye" {
			if bye["code"] != "revoked" {
				t.Fatalf("bye = %v, want revoked", bye)
			}

			return
		}
	}

	t.Fatal("the revoked token's socket got no bye")
}

// askIn registers a project in the profile and asks one question there.
func askIn(t *testing.T, a *app.App, profile, mark string) api.AskResponse {
	t.Helper()

	slug := strings.ToLower(mark)
	q := json.RawMessage(`{"kind":"decision","title":"channel ` + mark + `","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)
	rec := asProfile(t, a.Handler(), http.MethodPost, "/v1/questions", profile, api.AskRequest{Project: slug, Question: q})
	mustCode(t, rec, http.StatusCreated)

	var res api.AskResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}

	return res
}
