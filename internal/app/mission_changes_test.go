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

func TestMissionChanges(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	repo := t.TempDir()
	gitRun := func(args ...string) {
		t.Helper()

		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo, "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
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

	a, err := app.New(config.Config{
		DataDir:      t.TempDir(),
		RenderOff:    true,
		WebDAVListen: config.WebDAVOff,
		HTTPListen:   config.HTTPOff,
	}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	defer func() { _ = a.Close() }()

	h := a.Handler()

	regBody, _ := json.Marshal(api.RegisterProjectRequest{Slug: "demo", Name: "Demo", Path: repo})
	doJSONRequest(t, h, http.MethodPost, "/v1/projects", string(regBody), http.StatusCreated, nil)

	now := time.Now().UTC()
	missionID := eventlog.NewID(now)
	queued, _ := json.Marshal(agentsdomain.MissionQueuedData{
		MissionID: missionID, Project: "demo", Cwd: repo, Profile: "claude", RuntimeKind: "rex",
	})
	if err := a.Bus().Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: agentsdomain.EventMissionQueued, At: now,
		Project: "demo", Subject: "mission/" + missionID, Rev: 1, Data: queued,
	}); err != nil {
		t.Fatalf("publish MissionQueued: %v", err)
	}

	for i, path := range []string{"internal/runtime.go", "internal/telemetry.go"} {
		input, _ := json.Marshal(map[string]string{"file_path": filepath.Join(repo, path), "content": "x"})
		body, _ := json.Marshal(api.MissionActivity{
			At: now.Add(time.Duration(i+1) * time.Second), MissionID: missionID, Project: "demo",
			Agent: "claude", Kind: api.ActivityToolEnd, Tool: "Write", Input: &api.ClippedText{Text: string(input)},
		})
		doJSONRequest(t, h, http.MethodPost, "/v1/missions/"+missionID+"/activity", string(body), http.StatusAccepted, nil)
	}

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
		if f.Path != w.path || f.Status != w.status || f.Additions != w.add || f.Deletions != w.del || f.ByAgent != w.agent {
			t.Errorf("file %d = %+v, want %+v", i, f, w)
		}
	}

	if !resp.Files[1].Untracked || resp.AgentFiles != 2 || resp.Base != "HEAD" || resp.BaseCommit == "" {
		t.Errorf("resp = %+v, want telemetry untracked, 2 agent files, base HEAD with commit", resp)
	}

	doJSONRequest(t, h, http.MethodGet, "/v1/missions/no-such-mission/changes", "", http.StatusNotFound, nil)
}
