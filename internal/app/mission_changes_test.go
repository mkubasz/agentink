package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const changesProject = "changes-demo"

// changesRepo commits a base and leaves runtime.go modified (+2),
// telemetry.go untracked (+4), README.md modified (+2), old.txt deleted (-2).
func changesRepo(t *testing.T) string {
	t.Helper()

	repo := t.TempDir()
	gitArgs := []string{"-C", repo, "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
	gitRun := func(args ...string) {
		t.Helper()

		cmd := exec.CommandContext(t.Context(), "git", append(gitArgs, args...)...) //nolint:gosec // test-only git on a temp repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(rel, body string) {
		t.Helper()

		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	gitRun("init", "-q")
	write("internal/runtime.go", "package internal\n\nfunc A() {}\n")
	write("README.md", "# repo\n")
	write("old.txt", "one\ntwo\n")
	gitRun("add", "-A")
	gitRun("commit", "-q", "-m", "base")

	write("internal/runtime.go", "package internal\n\nfunc A() {}\n\nfunc B() {}\n")
	write("internal/telemetry.go", "package internal\n\n// T is new.\nfunc T() {}\n")
	write("README.md", "# repo\n\nowner edit\n")

	if err := os.Remove(filepath.Join(repo, "old.txt")); err != nil {
		t.Fatal(err)
	}

	return repo
}

// seedChangesMission registers the project at repo, queues a mission in cwd
// and reports a finished Write of each path, as the agent named it.
func seedChangesMission(t *testing.T, a *app.App, repo, cwd string, writes ...string) string {
	t.Helper()

	h := a.Handler()
	regBody, _ := json.Marshal(api.RegisterProjectRequest{Slug: changesProject, Name: "Demo", Path: repo})
	doJSONRequest(t, h, http.MethodPost, "/v1/projects", string(regBody), http.StatusCreated, nil)

	now := time.Now().UTC()
	missionID := eventlog.NewID(now)
	queued, _ := json.Marshal(agentsdomain.MissionQueuedData{
		MissionID: missionID, Project: changesProject, Cwd: cwd, Profile: testCLIClaude, RuntimeKind: "rex",
	})

	if err := a.Bus().Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: agentsdomain.EventMissionQueued, At: now,
		Project: changesProject, Subject: "mission/" + missionID, Rev: 1, Data: queued,
	}); err != nil {
		t.Fatalf("publish MissionQueued: %v", err)
	}

	for i, path := range writes {
		input, _ := json.Marshal(map[string]string{"file_path": path, "content": "x"})
		body, _ := json.Marshal(api.MissionActivity{
			At: now.Add(time.Duration(i+1) * time.Second), MissionID: missionID, Project: changesProject,
			Agent: testCLIClaude, Kind: api.ActivityToolEnd, Tool: "Write", Input: &api.ClippedText{Text: string(input)},
		})
		doJSONRequest(t, h, http.MethodPost, "/v1/missions/"+missionID+"/activity", string(body), http.StatusAccepted, nil)
	}

	return missionID
}

func newChangesApp(t *testing.T) *app.App {
	t.Helper()

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	return a
}

// A mission in a subfolder sees only that folder's changes, and a relative
// tool path is read against the mission's folder.
func TestMissionChangesScopedToSubdirCwd(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	repo := changesRepo(t)
	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo, filepath.Join(repo, "internal"), "runtime.go")

	var resp api.MissionChangesResponse
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/missions/"+missionID+"/changes", "", http.StatusOK, &resp)

	var got []string
	for _, f := range resp.Files {
		got = append(got, f.Path)
	}

	if len(resp.Files) != 2 || resp.Files[0].Path != "internal/runtime.go" || !resp.Files[0].ByAgent || resp.Files[1].Path != "internal/telemetry.go" {
		t.Fatalf("files = %v (%+v), want internal/runtime.go by agent, then internal/telemetry.go", got, resp.Files)
	}
}

func TestMissionChanges(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	repo := changesRepo(t)
	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo, repo, filepath.Join(repo, "internal/runtime.go"), filepath.Join(repo, "internal/telemetry.go"))
	h := a.Handler()

	var resp api.MissionChangesResponse
	doJSONRequest(t, h, http.MethodGet, "/v1/missions/"+missionID+"/changes", "", http.StatusOK, &resp)

	type row struct {
		path, status string
		add, del     int
		agent        bool
	}

	want := []row{
		{"internal/runtime.go", agentsdomain.ChangeModified, 2, 0, true},
		{"internal/telemetry.go", agentsdomain.ChangeAdded, 4, 0, true},
		{"README.md", agentsdomain.ChangeModified, 2, 0, false},
		{"old.txt", agentsdomain.ChangeDeleted, 0, 2, false},
	}

	if len(resp.Files) != len(want) {
		t.Fatalf("files = %+v, want %d rows", resp.Files, len(want))
	}

	for i, w := range want {
		f := resp.Files[i]
		if got := (row{f.Path, f.Status, f.Additions, f.Deletions, f.ByAgent}); got != w {
			t.Errorf("file %d = %+v, want %+v", i, f, w)
		}
	}

	if !resp.Files[1].Untracked || resp.AgentFiles != 2 || resp.Base != "HEAD" || resp.BaseCommit == "" {
		t.Errorf("resp = %+v, want telemetry untracked, 2 agent files, base HEAD with commit", resp)
	}

	doJSONRequest(t, h, http.MethodGet, "/v1/missions/no-such-mission/changes", "", http.StatusNotFound, nil)
}
