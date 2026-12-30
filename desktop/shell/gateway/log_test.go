package gateway_test

import (
	"bytes"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
)

type brokenFS struct{}

func (brokenFS) Open(string) (fs.File, error) { panic("broken assets") }

func TestGateway_LogsRoutesAndSignInsWithoutTheToken(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer

	hub, _, _ := fakeHub(t)
	h := newGateway(t, hub, func(o *gateway.Options) {
		o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		o.UI = brokenFS{}
	})

	from := func(forwarded, token string) *http.Cookie {
		t.Helper()

		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+publicHost+loginPath, strings.NewReader(tokenForm(token)))
		r.Header.Set("Content-Type", formType)
		r.Header.Set("Origin", "https://"+publicHost)
		r.Header.Add("X-Forwarded-For", forwarded)

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)

		if cs := rec.Result().Cookies(); len(cs) == 1 {
			return cs[0]
		}

		return nil
	}

	const badToken = "bad-token-9876543210"

	from("198.51.100.7, 203.0.113.9", badToken)
	from("made-up,"+strings.Repeat("9", 65), badToken)

	c := from("203.0.113.9", goodToken)
	if c == nil {
		t.Fatal("the sign-in was refused")
	}

	do(t, h, call{path: "/v1/questions/01SECRETID?note=SECRETNOTE", cookie: c})
	do(t, h, call{method: http.MethodPost, path: logoutPath, origin: "https://" + publicHost, cookie: c})

	c = from("203.0.113.9", goodToken)
	if rec := do(t, h, call{path: "/", cookie: c}); rec.Code != http.StatusInternalServerError {
		t.Errorf("a page that panics = %d, want 500", rec.Code)
	}

	got := logs.String()

	for _, want := range []string{
		"outcome=refused visitor=203.0.113.9\n",
		"outcome=refused visitor=" + strings.Repeat("9", 64) + "\n",
		"outcome=accepted visitor=203.0.113.9\n",
		`outcome="signed out"`,
		"msg=access request.method=POST request.path=/login response.status=401",
		"msg=access request.method=GET request.path=/v1/ response.status=200",
		"http handler panicked",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the log has no %q", want)
		}
	}

	for _, never := range []string{goodToken, badToken, "01SECRETID", "SECRETNOTE"} {
		if strings.Contains(got, never) {
			t.Errorf("the log holds %q", never)
		}
	}

	if t.Failed() {
		t.Log(got)
	}
}
