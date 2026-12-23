package app_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// The panel shows what an agent wrote; a program at the socket gets its bytes.
func TestWebHandler_CleansAgentText(t *testing.T) {
	t.Parallel()

	const (
		written = "do\x1b[31mne \u202ecod.exe"
		shown   = "done ‹U+202E›cod.exe"
	)

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true, WebDAVListen: config.WebDAVOff, HTTPListen: config.HTTPOff}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	socket, dir := a.Handler(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}

	register, _ := json.Marshal(api.RegisterProjectRequest{Slug: testProjectAgentInk, Name: "AgentInk", Path: dir})
	doJSONRequest(t, socket, http.MethodPost, "/v1/projects", string(register), http.StatusCreated, nil)

	id := seedRexMissionWithTurn(t, a, socket)
	record, _ := json.Marshal(api.MissionActivity{
		MissionID: id, Agent: testProfileAgy, At: time.Now(), Kind: api.ActivityToolEnd, Tool: "Read", Output: &api.ClippedText{Text: written},
	})
	doJSONRequest(t, socket, http.MethodPost, "/v1/missions/"+id+"/activity", string(record), http.StatusAccepted, nil)

	title, _ := json.Marshal(written)
	ask := fmt.Sprintf(`{"project":%q,"question":{"kind":"decision","title":%s,"mission_id":%q,"options":[{"key":"A","label":%s},{"key":"B","label":"no"}]}}`,
		testProjectAgentInk, title, id, title)

	var asked api.AskResponse

	doJSONRequest(t, socket, http.MethodPost, "/v1/questions", ask, http.StatusCreated, &asked)

	read := func(h http.Handler, path string) string {
		t.Helper()

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body)
		}

		return rec.Body.String()
	}

	raw := func(body string) bool {
		return strings.Contains(body, `do\u001b[31mne`) && strings.Contains(body, "\u202ecod.exe")
	}

	for _, path := range []string{"/v1/missions/" + id + "/activity", "/v1/missions/" + id + "/resume", "/v1/inbox", "/v1/questions/" + asked.QuestionID} {
		if body := read(a.WebHandler(), path); !strings.Contains(body, shown) || strings.Contains(body, `\u001b`) || strings.Contains(body, "\u202e") {
			t.Errorf("the panel gets %s: %s", path, body)
		}

		if body := read(socket, path); !raw(body) {
			t.Errorf("the socket changes %s: %s", path, body)
		}
	}

	if body := read(a.WebHandler(), "/v1/files/content?project="+testProjectAgentInk+"&path=notes.md"); !raw(body) {
		t.Errorf("a file is not what is on disk: %s", body)
	}
}

// The panel saves a plan with what it was given: the store keeps the bytes.
func TestWebHandler_LeavesAnExpeditionToItsEditors(t *testing.T) {
	t.Parallel()

	const written = "read \u202eabc\x1b[31m now"

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true, WebDAVListen: config.WebDAVOff, HTTPListen: config.HTTPOff}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	var made, shown, kept api.ScoutExpedition

	create, _ := json.Marshal(api.CreateScoutExpeditionRequest{
		Topic: "marks", Objective: written, ScholarNote: written, Waypoints: []api.ScoutWaypoint{{ID: "w1", Title: written, Goal: written}},
	})
	doJSONRequest(t, a.Handler(), http.MethodPost, "/v1/scout/expeditions", string(create), http.StatusCreated, &made)

	path := "/v1/scout/expeditions/" + made.ID
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1"+path, nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	a.WebHandler().ServeHTTP(rec, req)

	if err := json.Unmarshal(rec.Body.Bytes(), &shown); err != nil {
		t.Fatalf("GET %s = %d: %v", path, rec.Code, err)
	}

	save, _ := json.Marshal(api.UpdateScoutPlanRequest{Objective: shown.Objective, ScholarNote: shown.ScholarNote, Waypoints: shown.Waypoints})
	doJSONRequest(t, a.Handler(), http.MethodPut, path+"/plan", string(save), http.StatusOK, nil)
	doJSONRequest(t, a.Handler(), http.MethodGet, path, "", http.StatusOK, &kept)

	if w := kept.Waypoints[0]; kept.Objective != written || kept.ScholarNote != written || w.Title != written || w.Goal != written {
		t.Errorf("saved as it was shown, the plan is now %q, %q, %+v", kept.Objective, kept.ScholarNote, w)
	}
}

// A route that is renamed here only would serve the text as it is.
func TestWebHandler_KnowsTheRoutesOfAgentText(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true, WebDAVListen: config.WebDAVOff, HTTPListen: config.HTTPOff}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	// Another route here is a decision: what its answer holds is not sent back.
	want := []string{
		"GET /v1/hosts", "GET /v1/inbox", "GET /v1/knowledge/graph", "GET /v1/knowledge/reports",
		"GET /v1/missions", "GET /v1/missions/{id}/activity", "GET /v1/missions/{id}/resume",
		"GET /v1/plans", "GET /v1/projects/{slug}/modules/shipped", "GET /v1/projects/{slug}/specs/{id}",
		"GET /v1/questions/{id}", "GET /v1/scout/expeditions", "GET /v1/specs", "POST /v1/knowledge/report",
	}
	if got := slices.Sorted(maps.Keys(app.AgentTextRoutes)); !slices.Equal(got, want) {
		t.Errorf("cleaned routes = %q, want %q", got, want)
	}

	for pattern := range app.AgentTextRoutes {
		method, path, _ := strings.Cut(pattern, " ")
		if got := a.WebPattern(httptest.NewRequestWithContext(t.Context(), method, path, nil)); got != pattern {
			t.Errorf("%s is served by %q", pattern, got)
		}
	}
}
