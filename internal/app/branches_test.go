package app_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// The open stage of the workflow in TestBranch_SpecClosedFollowsTheWorkflow.
const (
	stageDoing  = "Doing"
	statusDoing = "doing"
)

// TestBranch_SpecClosedFollowsTheWorkflow: a spec is closed at its workflow's
// terminal stage, whatever the workflow calls it, or when it is archived.
func TestBranch_SpecClosedFollowsTheWorkflow(t *testing.T) {
	t.Parallel()

	store := specdomain.NewStore()
	store.SetWorkflow(ownRepo, api.ProjectWorkflow{Definition: api.WorkflowDefinition{ID: "ship", Stages: []api.StageDefinition{
		{ID: "doing", Label: stageDoing, AllowedStatuses: []string{statusDoing}},
		{ID: "shipped", Label: "Shipped", AllowedStatuses: []string{"shipped"}, Terminal: true},
	}}})
	store.ReplaceProject(ownRepo, []specdomain.ParsedSpec{
		{Summary: api.SpecSummary{ID: "INK-1", Column: stageDoing, Status: statusDoing}},
		{Summary: api.SpecSummary{ID: "INK-2", Column: "Shipped", Status: "shipped"}},
		{Summary: api.SpecSummary{ID: "INK-3", Column: stageDoing, Status: specdomain.StatusDone}},
		{Summary: api.SpecSummary{ID: "INK-4", Column: stageDoing, Status: statusDoing, Archived: true}},
	}, nil)

	for spec, want := range map[string]bool{"INK-1": false, "INK-2": true, "INK-3": false, "INK-4": true, "INK-5": false} {
		if got := app.SpecClosedIn(store, ownRepo, spec); got != want {
			t.Errorf("%s closed = %v, want %v", spec, got, want)
		}
	}
}

// queueHostMission is a mission of INK-30 launched on hostName from the panel.
func queueHostMission(t *testing.T, a *app.App) {
	t.Helper()

	data, err := json.Marshal(mission.MissionQueuedData{
		MissionID: hostMission, Project: ownRepo, SpecID: "INK-30", Profile: testCLIClaude, Host: hostName,
		RuntimeKind: runtime.RuntimeKindHost, Origin: runtime.OriginPanel,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := a.Bus().Publish(t.Context(), eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionQueued, At: time.Now().UTC(), Project: ownRepo,
		Subject: "mission/" + hostMission, Rev: 1, Data: data,
	}); err != nil {
		t.Fatal(err)
	}
}

// release asks the hub to let the host mission's branch go.
func release(t *testing.T, a *app.App) (int, string) {
	t.Helper()

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/v1/missions/"+hostMission+"/push/release", strings.NewReader(`{"findings":[]}`)))

	return rec.Code, rec.Body.String()
}

// wantBranch checks the missions list shows the branch only when the worker is on.
func wantBranch(t *testing.T, a *app.App, on bool) {
	t.Helper()

	var missions []api.MissionView
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/missions", "", http.StatusOK, &missions)

	if len(missions) != 1 || (missions[0].Branch != nil) != on {
		t.Fatalf("missions = %+v", missions)
	}

	if on && (missions[0].Branch.Name != "agentink/INK-30" || missions[0].Branch.State != api.BranchNone) {
		t.Fatalf("branch = %+v", missions[0].Branch)
	}
}

// TestBranch_OffWithoutHostPort: a hub without the machines' port relays no branch:
// no worker, no record, no route, and its missions show none. With the port the
// same mission shows its branch, and the routes answer.
func TestBranch_OffWithoutHostPort(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		listen string
		on     bool
	}{
		"zero config": {"", false},
		"port off":    {config.HTTPOff, false},
		"port on":     {"127.0.0.1:0", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()

			a, err := app.New(config.Config{DataDir: dir, HostListen: c.listen}, "test", slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = a.Close() })

			if got := app.BranchesOn(a); got != c.on {
				t.Fatalf("the worker is on: %v", got)
			}

			queueHostMission(t, a)

			wantBranch(t, a, c.on)

			// On: the mission has no branch yet. Off: there is no such route.
			if code, body := release(t, a); code != http.StatusNotFound || strings.Contains(body, `"error"`) != c.on {
				t.Fatalf("release: %d %s", code, body)
			}

			out, err := a.TakeHostItem(t.Context(), hostName, hostlink.Item{
				Epoch: "e1", N: 1, Kind: "branch", Project: ownRepo, MissionID: hostMission, At: time.Now(), Payload: []byte(`{`),
			})
			if err != nil || out.State != hostlink.Refused {
				t.Fatalf("a branch item: %+v, %v", out, err)
			}

			if _, err := os.Stat(filepath.Join(dir, "hosts", "branches")); !os.IsNotExist(err) {
				t.Fatalf("records: %v", err)
			}
		})
	}
}
