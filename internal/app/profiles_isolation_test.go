package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/app/scopegate"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const (
	pathProjects = "/v1/projects"
	pathOrders   = "/v1/orders"
	profAlpha    = "alpha"
	profBeta     = "beta"
	alphaMark    = "ALPHAMARKER"
	betaMark     = "BETAMARKER"
)

func asProfile(t *testing.T, h http.Handler, method, path, profile string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var raw []byte

	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}

	var reader *bytes.Reader
	if raw != nil {
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	req := httptest.NewRequestWithContext(t.Context(), method, "http://127.0.0.1"+path, reader)
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if profile != "" {
		req.Header.Set(tenancy.ProfileHeader, profile)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func mustCode(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()

	if rec.Code != want {
		t.Fatalf("status = %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
}

func newTwoProfileHub(t *testing.T) (*app.App, string) {
	t.Helper()

	dir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dir}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	for _, p := range []api.CreateProfileRequest{{Slug: profAlpha, World: "edo"}, {Slug: profBeta}} {
		mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", p), http.StatusCreated)
	}

	return a, dir
}

// writeMarked fills one profile with data that carries mark: a project (with a spec file), a
// question, an order and, for the world, whatever the profile was created with.
func writeMarked(t *testing.T, h http.Handler, profile, mark string) {
	t.Helper()

	slug := strings.ToLower(mark)
	checkout := t.TempDir()
	specs := filepath.Join(checkout, "docs", "specs")

	if err := os.MkdirAll(specs, 0o700); err != nil {
		t.Fatal(err)
	}

	spec := "---\nid: " + mark + "-1\ntitle: " + mark + " spec\nstep: analyst\nstatus: todo\nbranch: main\nupdated: 2026-12-29\n---\n<!-- spec-card -->\n\n# " + mark + "-1 spec\n\n## Log\n- 2026-12-29 10:00 opened\n"
	if err := os.WriteFile(filepath.Join(specs, mark+"-1.md"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}

	mustCode(t, asProfile(t, h, http.MethodPost, pathProjects, profile,
		api.RegisterProjectRequest{Slug: slug, Name: mark + " project", Path: checkout}), http.StatusCreated)

	q := json.RawMessage(`{"kind":"decision","title":"` + mark + ` question","options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)
	mustCode(t, asProfile(t, h, http.MethodPost, "/v1/questions", profile, api.AskRequest{Project: slug, Question: q}), http.StatusCreated)

	mustCode(t, asProfile(t, h, http.MethodPost, pathOrders, profile,
		map[string]string{"id": "ord-" + slug, "name": mark + " order", "prompt": "p"}), http.StatusCreated)
}

// profileGETs are the parameterless GET routes of class profile in routes_scope.golden, minus the two
// streams (the SSE test covers /v1/events; /v1/session is a socket).
func profileGETs(t *testing.T) []string {
	t.Helper()

	var routes []string

	for _, p := range scopegate.Patterns() {
		class, _ := scopegate.ClassOf(p)

		method, path, _ := strings.Cut(p, " ")
		if class != scopegate.Profile || method != http.MethodGet || strings.Contains(path, "{") ||
			path == "/v1/events" || path == "/v1/session" {
			continue
		}

		routes = append(routes, path)
	}

	if len(routes) < 15 {
		t.Fatalf("only %d parameterless profile GET routes were found; the golden changed shape", len(routes))
	}

	return routes
}

// sweepForLeaks requests every route as alpha, beta and the default profile and fails when a
// response holds a mark that belongs to another profile. It returns the routes that showed a
// profile its own mark, so the caller can prove the sweep had something to find.
func sweepForLeaks(t *testing.T, name string, h http.Handler, routes []string) map[string]bool {
	t.Helper()

	seen := map[string]bool{}

	for _, path := range routes {
		for _, c := range []struct {
			profile, own string
			foreign      []string
		}{
			{profAlpha, alphaMark, []string{betaMark}}, {profBeta, betaMark, []string{alphaMark}}, {"", "", []string{alphaMark, betaMark}},
		} {
			body := strings.ToLower(asProfile(t, h, http.MethodGet, path, c.profile, nil).Body.String())

			for _, foreign := range c.foreign {
				if strings.Contains(body, strings.ToLower(foreign)) {
					t.Errorf("%s: GET %s as %q leaked %s: %.300s", name, path, c.profile, foreign, body)
				}
			}

			if c.own != "" && strings.Contains(body, strings.ToLower(c.own)) {
				seen[path] = true
			}
		}
	}

	return seen
}

// G9: two profiles of one user; whatever is written in one is never readable from the other, on
// the socket and on the web handler. The routes come from routes_scope.golden: every parameterless
// GET of class profile is requested as each profile and as the default one.
func TestIsolation_NothingWrittenInOneProfileIsReadableFromAnother(t *testing.T) {
	t.Parallel()

	a, _ := newTwoProfileHub(t)
	h := a.Handler()

	writeMarked(t, h, profAlpha, alphaMark)
	writeMarked(t, h, profBeta, betaMark)

	routes := profileGETs(t)

	for name, handler := range map[string]http.Handler{"socket": h, "web": a.WebHandler()} {
		seen := sweepForLeaks(t, name, handler, routes)

		for _, must := range []string{pathProjects, "/v1/inbox", pathOrders, "/v1/specs"} {
			if !seen[must] {
				t.Errorf("%s: GET %s never showed a profile its own data: the sweep would pass with nothing to leak", name, must)
			}
		}
	}

	assertWorldsPerProfile(t, h)
}

// The world is per profile too: a profile starts in the world it was created with and a selection stays in it.
func assertWorldsPerProfile(t *testing.T, h http.Handler) {
	t.Helper()

	for profile, want := range map[string]string{profAlpha: `"world":"edo"`, profBeta: `"world":"rome"`, "": `"world":"rome"`} {
		if got := asProfile(t, h, http.MethodGet, "/v1/world", profile, nil).Body.String(); !strings.Contains(got, want) {
			t.Errorf("GET /v1/world as %q = %s, want %s", profile, got, want)
		}
	}

	mustCode(t, asProfile(t, h, http.MethodPut, "/v1/world", profBeta, map[string]string{"world": "forest"}), http.StatusOK)

	if got := asProfile(t, h, http.MethodGet, "/v1/world", profAlpha, nil).Body.String(); !strings.Contains(got, `"world":"edo"`) {
		t.Errorf("selecting a world in beta changed alpha: %s", got)
	}
}

// A profile's data is on its own disk and each log holds only its own events.
func TestIsolation_EachProfileHasItsOwnLogOnDisk(t *testing.T) {
	t.Parallel()

	a, dir := newTwoProfileHub(t)
	h := a.Handler()

	writeMarked(t, h, profAlpha, alphaMark)
	writeMarked(t, h, profBeta, betaMark)

	read := func(profile string) string {
		var all strings.Builder

		root := filepath.Join(dir, "users", "owner", "profiles", profile)
		_ = filepath.WalkDir(root, //nolint:gosec // a temp dir of this test
			func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
					raw, _ := os.ReadFile(p) //nolint:gosec // a temp dir of this test
					all.Write(raw)
				}

				return nil
			})

		return strings.ToLower(all.String())
	}

	alpha, beta := read(profAlpha), read(profBeta)
	if !strings.Contains(alpha, "alphamarker") || strings.Contains(alpha, "betamarker") {
		t.Errorf("alpha's logs do not hold exactly its own events")
	}

	if !strings.Contains(beta, "betamarker") || strings.Contains(beta, "alphamarker") {
		t.Errorf("beta's logs do not hold exactly its own events")
	}
}

// Each profile has its own panel stream: a write in alpha is never announced on beta's.
func TestIsolation_SSEStreamsDoNotCross(t *testing.T) {
	t.Parallel()

	a, _ := newTwoProfileHub(t)
	srv := httptest.NewServer(a.Handler())

	t.Cleanup(srv.Close)

	alpha, stopA := profileStream(t, srv, profAlpha)
	beta, stopB := profileStream(t, srv, profBeta)

	defer stopA()
	defer stopB()

	writeMarked(t, a.Handler(), profAlpha, alphaMark)
	waitFor(t, alpha, strings.ToLower(alphaMark))

	writeMarked(t, a.Handler(), profBeta, betaMark)
	waitFor(t, beta, strings.ToLower(betaMark))

	for {
		select {
		case m := <-beta:
			if strings.Contains(strings.ToLower(m.Project+m.Subject), "alphamarker") {
				t.Fatalf("beta's stream carried alpha's event %+v", m)
			}
		default:
			return
		}
	}
}

func profileStream(t *testing.T, srv *httptest.Server, profile string) (<-chan api.EventStreamMessage, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/events", http.NoBody)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	req.Header.Set(tenancy.ProfileHeader, profile)

	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = resp.Body.Close() })

	ch := make(chan api.EventStreamMessage, 256)

	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var m api.EventStreamMessage
				if json.Unmarshal([]byte(line), &m) == nil {
					ch <- m
				}
			}
		}
	}()

	return ch, cancel
}

func waitFor(t *testing.T, ch <-chan api.EventStreamMessage, project string) {
	t.Helper()

	deadline := time.After(10 * time.Second)

	for {
		select {
		case m := <-ch:
			if strings.Contains(strings.ToLower(m.Project+m.Subject), project) {
				return
			}
		case <-deadline:
			t.Fatalf("no event for %s on the stream", project)
		}
	}
}

// A profile name cannot traverse, and no header reaches another user.
func TestIsolation_AProfileNameCannotTraverse(t *testing.T) {
	t.Parallel()

	a, dir := newTwoProfileHub(t)
	h := a.Handler()

	for _, name := range []string{"../alpha", "alpha/../beta", "..", ".", "alpha/", "/etc", "owner/alpha", "a b", "ALPHA", strings.Repeat("a", 65)} {
		if rec := asProfile(t, h, http.MethodGet, pathProjects, name, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("header %q = %d, want 400", name, rec.Code)
		}
	}

	// A name that is a valid slug but belongs to no profile of the user is a 404, never another user's profile.
	mustCode(t, asProfile(t, h, http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: "anna-work"}), http.StatusCreated)

	for _, name := range []string{"anna", "anna-private", "nobody"} {
		if rec := asProfile(t, h, http.MethodGet, pathProjects, name, nil); rec.Code != http.StatusNotFound {
			t.Errorf("header %q = %d, want 404", name, rec.Code)
		}
	}

	// Creating cannot traverse either, and no refusal left a directory behind.
	for _, slug := range []string{"../evil", "a/b", "..", "A"} {
		mustCode(t, asProfile(t, h, http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: slug}), http.StatusBadRequest)
	}

	if entries, _ := os.ReadDir(filepath.Join(dir, "users", "owner", "profiles")); len(entries) != 4 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}

		t.Errorf("profiles on disk = %v, want default, alpha, beta, anna-work", names)
	}
}

func TestProfiles_CreateListAndRefuseDuplicates(t *testing.T) {
	t.Parallel()

	a, dir := newTwoProfileHub(t)

	for name, h := range map[string]http.Handler{"socket": a.Handler(), "web": a.WebHandler()} {
		rec := asProfile(t, h, http.MethodGet, "/v1/profiles", "", nil)
		mustCode(t, rec, http.StatusOK)

		var list api.ProfileList
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}

		slugs := []string{}
		for _, p := range list.Profiles {
			slugs = append(slugs, p.Slug)

			if p.User != "owner" || len(p.ID) != 26 {
				t.Errorf("%s: profile %+v", name, p)
			}
		}

		if strings.Join(slugs, ",") != "alpha,beta,default" {
			t.Errorf("%s: profiles = %v", name, slugs)
		}
	}

	mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: profAlpha}), http.StatusConflict)
	mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: "gamma", World: "atlantis"}), http.StatusBadRequest)
	mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: "default"}), http.StatusConflict)

	// An unknown profile is a 404 until it is created, then it opens; nothing was made by the 404.
	mustCode(t, asProfile(t, a.Handler(), http.MethodGet, pathProjects, "gamma", nil), http.StatusNotFound)

	if _, err := os.Stat(filepath.Join(dir, "users", "owner", "profiles", "gamma")); err == nil {
		t.Fatal("a request for an unknown profile created a directory")
	}

	mustCode(t, asProfile(t, a.Handler(), http.MethodPost, "/v1/profiles", "", api.CreateProfileRequest{Slug: "gamma"}), http.StatusCreated)
	mustCode(t, asProfile(t, a.Handler(), http.MethodGet, pathProjects, "gamma", nil), http.StatusOK)
}

// Both profiles survive a restart with their own data and are reopened lazily.
func TestIsolation_ProfilesSurviveARestart(t *testing.T) {
	t.Parallel()

	a, dir := newTwoProfileHub(t)

	writeMarked(t, a.Handler(), profAlpha, alphaMark)
	writeMarked(t, a.Handler(), profBeta, betaMark)

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	b, err := app.New(config.Config{DataDir: dir}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = b.Close() })

	for profile, mark := range map[string]string{profAlpha: alphaMark, profBeta: betaMark} {
		for _, path := range []string{pathProjects, "/v1/inbox", pathOrders} {
			if body := asProfile(t, b.Handler(), http.MethodGet, path, profile, nil).Body.String(); !strings.Contains(strings.ToLower(body), strings.ToLower(mark)) {
				t.Errorf("after restart GET %s as %s lost %s: %.200s", path, profile, mark, body)
			}
		}
	}
}
