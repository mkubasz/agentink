package app_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/hosts/hostlink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	hostMission  = "01MA0000000000000000000001"
	missionKind  = "mission"
	activityKind = "activity"
	notADir      = "not a directory"
)

// missionOn writes down a mission of a project as a launch on a machine does.
func (h *hostHub) missionOn(t *testing.T, host, project string) {
	t.Helper()

	data, err := json.Marshal(mission.MissionQueuedData{MissionID: hostMission, Project: project, Profile: testCLIClaude, Host: host, RuntimeKind: runtime.RuntimeKindHost})
	if err != nil {
		t.Fatal(err)
	}

	e := eventlog.Envelope{
		ID: eventlog.NewID(time.Now()), Type: mission.EventMissionQueued, At: time.Now().UTC(), Project: project,
		Subject: "mission/" + hostMission, Rev: 1, Data: data,
	}
	if err := h.app.Bus().Publish(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

func (h *hostHub) take(t *testing.T, host, kind, payload string) hostlink.Outcome {
	t.Helper()

	out, err := h.app.TakeHostItem(t.Context(), host, hostlink.Item{
		Epoch: "e1", N: 1, Kind: kind, Project: ownRepo, MissionID: hostMission, At: time.Now(), Payload: []byte(payload),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

const ownRepo = "agentink"

// TestHostMission_RemoteDirOpensNothingOnMac: a machine may name any directory as its
// mission's. The hub shows the name and opens nothing there, also when it has such a
// directory itself.
func TestHostMission_RemoteDirOpensNothingOnMac(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)
	h.missionOn(t, hostName, ownRepo)

	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("only here"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{"/", filepath.Dir(secret)} {
		payload, _ := json.Marshal(api.HostMissionItem{Status: "running", RemoteDir: dir}) //nolint:errchkjson // plain strings
		if out := h.take(t, hostName, missionKind, string(payload)); out.State != hostlink.Accepted {
			t.Fatalf("%s: %+v", dir, out)
		}

		for _, path := range []string{"/v1/missions/" + hostMission + "/changes", "/v1/files/content?project=" + ownRepo + "&path=" + secret} {
			rec := httptest.NewRecorder()
			h.app.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

			if rec.Code < http.StatusBadRequest || strings.Contains(rec.Body.String(), "only here") {
				t.Errorf("%s with the mission in %s: %d %s", path, dir, rec.Code, rec.Body)
			}
		}
	}
}

// TestHostMission_BadItemsAreRefused: a refused item is kept on the machine with the
// reason; one that the hub has no use for any more is taken and dropped.
func TestHostMission_BadItemsAreRefused(t *testing.T) {
	t.Parallel()

	h := startHostHub(t)
	h.addProject(t, ownRepo)

	if out := h.take(t, hostName, activityKind, `{"agent":"claude","kind":"prompt"}`); out.State != hostlink.Accepted {
		t.Errorf("an entry of a mission that is gone: %+v", out)
	}

	h.missionOn(t, hostName, ownRepo)

	for name, c := range map[string]struct{ host, kind, payload, want string }{
		"no JSON":           {hostName, missionKind, `[`, "not a mission"},
		"no such state":     {hostName, missionKind, `{"status":"queued"}`, "not a state"},
		"shell in the path": {hostName, missionKind, `{"status":"running","remote_dir":"/a;rm"}`, notADir},
		"way up":            {hostName, missionKind, `{"status":"running","remote_dir":"/a/../b"}`, notADir},
		"relative":          {hostName, missionKind, `{"status":"running","remote_dir":"a"}`, notADir},
		"too long":          {hostName, missionKind, `{"status":"running","remote_dir":"/` + strings.Repeat("a", 1100) + `"}`, notADir},
		"commit":            {hostName, missionKind, `{"status":"running","start_commit":"HEAD"}`, "not a commit"},
		"another's mission": {"vps-2", missionKind, `{"status":"stopped"}`, "not of this machine"},
		"entry, no JSON":    {hostName, activityKind, `[`, "not an entry"},
		"another's entry":   {"vps-2", activityKind, `{"agent":"claude","kind":"prompt"}`, "not of this machine"},
		"shell in session":  {hostName, activityKind, `{"agent":"claude","kind":"prompt","agent_session_id":"x; rm -rf ~"}`, "id of a session"},
		"flag for session":  {hostName, activityKind, `{"agent":"claude","kind":"prompt","agent_session_id":"--version"}`, "id of a session"},
		"no such entry":     {hostName, activityKind, `{"agent":"claude","kind":"nope"}`, "kind"},
	} {
		if out := h.take(t, c.host, c.kind, c.payload); out.State != hostlink.Refused || !strings.Contains(out.Reason, c.want) {
			t.Errorf("%s: %+v", name, out)
		}
	}

	long := `{"status":"failed","reason":"one\nline\u001b[31m ` + strings.Repeat("x", 500) + `"}`
	if out := h.take(t, hostName, missionKind, long); out.State != hostlink.Accepted {
		t.Fatalf("a long reason: %+v", out)
	}

	m, err := h.Missions(t.Context(), nil)
	if err != nil || len(m) != 1 || len(m[0].Reason) > 310 || strings.ContainsAny(m[0].Reason, "\n\x1b") {
		t.Fatalf("missions: %+v, %v", m, err)
	}
}
