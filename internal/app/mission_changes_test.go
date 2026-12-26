package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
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

// seedChangesMission registers the project at repo, starts a mission in cwd
// and reports a finished Write of each path, as the agent named it.
func seedChangesMission(t *testing.T, a *app.App, repo, cwd string, writes ...string) string {
	t.Helper()

	h := a.Handler()
	regBody, _ := json.Marshal(api.RegisterProjectRequest{Slug: changesProject, Name: changesProject, Path: repo})
	doJSONRequest(t, h, http.MethodPost, "/v1/projects", string(regBody), http.StatusCreated, nil)

	return startChangesMission(t, a, cwd, writes...)
}

// startChangesMission adds a mission of the registered project whose agent
// wrote the given paths, from before the hub kept a record of the folder.
func startChangesMission(t *testing.T, a *app.App, cwd string, writes ...string) string {
	t.Helper()

	h := a.Handler()
	now := time.Now().UTC()
	missionID := queueChangesMission(t, a, cwd, now)

	running, _ := json.Marshal(mission.MissionRunningData{MissionID: missionID, RuntimeKind: rex.RuntimeKindRex})
	if err := a.ApplyOld(missionEvent(missionID, mission.EventMissionRunning, now, running)); err != nil {
		t.Fatal(err)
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

// queueChangesMission adds a mission that waits in the queue.
func queueChangesMission(t *testing.T, a *app.App, cwd string, now time.Time) string {
	t.Helper()

	missionID := eventlog.NewID(now)
	queued, _ := json.Marshal(mission.MissionQueuedData{
		MissionID: missionID, Project: changesProject, Cwd: cwd, Profile: testCLIClaude, RuntimeKind: rex.RuntimeKindRex,
	})

	publishMission(t, a, missionEvent(missionID, mission.EventMissionQueued, now, queued))

	return missionID
}

func missionEvent(missionID, eventType string, at time.Time, data []byte) eventlog.Envelope {
	return eventlog.Envelope{
		ID: eventlog.NewID(at), Type: eventType, At: at, Project: changesProject, Subject: "mission/" + missionID, Rev: 1, Data: data,
	}
}

func publishMission(t *testing.T, a *app.App, e eventlog.Envelope) {
	t.Helper()

	if err := a.Bus().Publish(context.Background(), e); err != nil {
		t.Fatalf("publish %s: %v", e.Type, err)
	}
}

func newChangesApp(t *testing.T) *app.App {
	t.Helper()

	return openChangesApp(t, t.TempDir())
}

func openChangesApp(t *testing.T, dataDir string) *app.App {
	t.Helper()

	a, err := app.New(config.Config{
		DataDir:      dataDir,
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
		{"internal/runtime.go", telemetry.ChangeModified, 2, 0, true},
		{"internal/telemetry.go", telemetry.ChangeAdded, 4, 0, true},
		{"README.md", telemetry.ChangeModified, 2, 0, false},
		{"old.txt", telemetry.ChangeDeleted, 0, 2, false},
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

// sinceRepo is a repository whose commits are dated by the test, so that a
// mission's start falls where the test puts it.
type sinceRepo struct {
	t   *testing.T
	dir string
}

func newSinceRepo(t *testing.T) sinceRepo {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	r := sinceRepo{t: t, dir: t.TempDir()}
	r.git(time.Now(), "init", "-q")

	return r
}

func (r sinceRepo) git(at time.Time, args ...string) string {
	r.t.Helper()

	base := []string{"-C", r.dir, "-c", "user.email=t@example.invalid", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
	cmd := exec.CommandContext(r.t.Context(), "git", append(base, args...)...) //nolint:gosec // test-only git on a temp repo
	stamp := at.UTC().Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)

	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func (r sinceRepo) write(rel, body string) {
	r.t.Helper()
	writeFileWithDirs(r.t, filepath.Join(r.dir, filepath.FromSlash(rel)), body)
}

// commit records everything in the working tree as one commit made at.
func (r sinceRepo) commit(at time.Time, msg string) string {
	r.t.Helper()
	r.git(at, "add", "-A")
	r.git(at, "commit", "-q", "-m", msg)

	return r.git(at, "rev-parse", "HEAD")
}

func missionChanges(t *testing.T, a *app.App, missionID string) api.MissionChangesResponse {
	t.Helper()

	var resp api.MissionChangesResponse
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/missions/"+missionID+"/changes", "", http.StatusOK, &resp)

	return resp
}

// changeRows is what a list says, one "path status +a -d by@base" a file.
func changeRows(resp api.MissionChangesResponse) []string {
	rows := make([]string, 0, len(resp.Files))

	for _, f := range resp.Files {
		by, base := "other", "HEAD"
		if f.ByAgent {
			by = "agent"
		}

		if f.Base != "" {
			base = atStart
		}

		rows = append(rows, fmt.Sprintf("%s %s +%d -%d %s@%s", f.Path, f.Status, f.Additions, f.Deletions, by, base))
	}

	return rows
}

func assertChangeRows(t *testing.T, resp api.MissionChangesResponse, want ...string) {
	t.Helper()

	if got := changeRows(resp); !slices.Equal(got, want) {
		t.Fatalf("changes:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// The agent's files stay on the list whenever they are committed, by anyone,
// during the mission or after it; a commit of other files never enters it.
func TestMissionChanges_AgentFilesStayAfterCommit(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	now := time.Now()

	repo.write("internal/log.go", "package internal\n")
	repo.write("internal/gone.go", "package internal\n\n// Gone.\n")
	repo.write("theirs.md", "one\n")
	start := repo.commit(now.Add(-time.Hour), "before the mission")

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, repo.dir, "internal/log.go", "internal/new.go", "internal/gone.go", "draft.md")

	repo.write("internal/log.go", "package internal\n\nfunc A() {}\n")
	repo.write("internal/new.go", "package internal\n")
	repo.git(now, "rm", "-q", "internal/gone.go")
	repo.commit(now.Add(time.Minute), "the agent's work")
	repo.write("theirs.md", "one\ntwo\n")
	repo.commit(now.Add(2*time.Minute), "someone else's commit")
	repo.write("internal/log.go", "package internal\n\nfunc A() {}\n\nfunc B() {}\n")
	repo.write("draft.md", "draft\n")
	repo.write("notes.txt", "mine\n")

	resp := missionChanges(t, a, missionID)
	assertChangeRows(t, resp,
		"draft.md added +1 -0 agent@HEAD",
		"internal/gone.go deleted +0 -3 agent@start",
		"internal/log.go modified +4 -0 agent@start",
		"internal/new.go added +1 -0 agent@start",
		"notes.txt added +1 -0 other@HEAD",
	)

	if resp.StartCommit != start || resp.AgentFiles != 4 || resp.Base != "HEAD" || resp.BaseCommit == start {
		t.Errorf("resp = %+v, want start %s, 4 agent files and HEAD as the base of the rest", resp, start)
	}

	// The diff of a committed file is read against the mission's start.
	var content api.FileContentResponse

	query := url.Values{"path": {filepath.Join(repo.dir, "internal/log.go")}, "base": {resp.Files[2].Base}}
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/files/content?"+query.Encode(), "", http.StatusOK, &content)

	if !content.HasDiff || content.Original != "package internal\n" {
		t.Errorf("original = %q, want the file at the mission's start", content.Original)
	}

	query.Set("base", "--output=/tmp/x")
	doJSONRequest(t, a.Handler(), http.MethodGet, "/v1/files/content?"+query.Encode(), "", http.StatusBadRequest, nil)
}

// What lies in the folder before a mission starts is somebody else's.
func TestMissionChanges_MissionThatHasNotStarted(t *testing.T) {
	t.Parallel()

	a, repo := newChangesApp(t), changesRepo(t)
	seedChangesMission(t, a, repo, repo)

	now := time.Now().UTC()
	missionID := queueChangesMission(t, a, repo, now)

	for _, when := range []string{"while it waits", "stopped in the queue"} {
		resp := missionChanges(t, a, missionID)
		if resp.Files == nil || len(resp.Files) != 0 || !slices.Equal(resp.Notes, []string{"not_started"}) || resp.StartCommit != "" {
			t.Errorf("%s: %q, notes %q, start %q, want nothing but the note", when, changeRows(resp), resp.Notes, resp.StartCommit)
		}

		stopped, _ := json.Marshal(mission.MissionStoppedData{MissionID: missionID})
		publishMission(t, a, missionEvent(missionID, mission.EventMissionStopped, now, stopped))
	}
}

// A file the agent put back to what it was is no change of the mission, unless
// it still waits to be committed.
func TestMissionChanges_RevertedAgentFile(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	now := time.Now()

	repo.write("a.go", "package a\n")
	repo.write("b.go", "package b\n")
	repo.commit(now.Add(-time.Hour), "before the mission")

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, repo.dir, "a.go", "b.go")

	repo.write("a.go", "package a\n\nvar X int\n")
	repo.write("b.go", "package b\n\nvar Y int\n")
	repo.commit(now.Add(time.Minute), "the agent's work")
	repo.write("a.go", "package a\n")
	repo.commit(now.Add(2*time.Minute), "revert a")
	repo.write("b.go", "package b\n")

	assertChangeRows(t, missionChanges(t, a, missionID), "b.go modified +0 -2 agent@HEAD")
}

// A file the agent took out of git is still on disk: it is listed as untracked,
// not as deleted since the start.
func TestMissionChanges_FileTakenOutOfGit(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	now := time.Now()

	repo.write("local.env", "a=1\n")
	repo.commit(now.Add(-time.Hour), "before the mission")

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, repo.dir, "local.env")

	repo.git(now, "rm", "-q", "--cached", "local.env")
	repo.git(now.Add(time.Minute), "commit", "-q", "-m", "keep it out of git")

	resp := missionChanges(t, a, missionID)
	if len(resp.Files) != 1 || !resp.Files[0].Untracked || resp.Files[0].Status == "deleted" || !resp.Files[0].ByAgent {
		t.Fatalf("files = %+v, want local.env as the agent's untracked file", resp.Files)
	}
}

// With no commit from before the mission there is no start to compare with:
// the list is against HEAD, and says so by the empty start.
func TestMissionChanges_NoCommitBeforeStart(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	now := time.Now()

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, repo.dir, "a.go", "b.go")

	repo.write("a.go", "package a\n")
	head := repo.commit(now.Add(time.Minute), "first commit, after the start")
	repo.write("b.go", "package b\n")

	resp := missionChanges(t, a, missionID)
	assertChangeRows(t, resp, "b.go added +1 -0 agent@HEAD")

	if resp.StartCommit != "" || resp.BaseCommit != head {
		t.Errorf("start = %q, base commit = %q, want no start and %s", resp.StartCommit, resp.BaseCommit, head)
	}
}

// A mission in a subfolder keeps to it after a commit too, and a file name git
// would read as a pattern names that file alone.
func TestMissionChanges_CommittedFilesKeepToTheMissionFolder(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	now := time.Now()

	repo.write("web/[id].js", "1\n")
	repo.write("web/i.js", "1\n")
	repo.write("outside.go", "package x\n")
	repo.commit(now.Add(-time.Hour), "before the mission")

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, filepath.Join(repo.dir, "web"), "[id].js", filepath.Join(repo.dir, "outside.go"))

	repo.write("web/[id].js", "1\n2\n")
	repo.write("web/i.js", "1\n2\n")
	repo.write("outside.go", "package x\n\nvar X int\n")
	repo.commit(now.Add(time.Minute), "all of it")

	assertChangeRows(t, missionChanges(t, a, missionID), "web/[id].js modified +1 -0 agent@start")
}

// markedRows is the marked part of a list: "path module by".
func markedRows(resp api.MissionChangesResponse) []string {
	rows := []string{}

	for _, f := range resp.Files {
		if !f.Critical && f.Module == "" {
			continue
		}

		by := "unknown"
		if f.ByAgent {
			by = "agent"
		}

		rows = append(rows, fmt.Sprintf("%s %q %s", f.Path, f.Module, by))
	}

	return rows
}

// The critical modules' files open the list, whoever wrote them, and are
// marked before a long list is cut.
func TestMissionChanges_CriticalModulesFirst(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	repo.write("zz/core/log.go", "package core\n")
	repo.write("zz/core/gen/out.go", "package gen\n")
	repo.write("zz/corelib/x.go", "package corelib\n")
	repo.commit(time.Now().Add(-time.Hour), "before the mission")

	a := newChangesApp(t)
	missionID := seedChangesMission(t, a, repo.dir, repo.dir, "zz/core/log.go", "cmd/main.go")
	putModulesOf(t, a, changesProject, http.StatusOK, api.SetProjectModulesRequest{Modules: []api.ProjectModule{
		{Path: "zz/core", Name: eventLogModule, Importance: levelHigh},
		{Path: "zz/core/gen", Name: "Generated"},
	}})

	repo.write("zz/core/log.go", "package core\n\nvar A int\n")
	repo.write("zz/core/gen/out.go", "package gen\n\nvar B int\n")
	repo.write("zz/corelib/x.go", "package corelib\n\nvar C int\n")
	repo.write("zz/core/new.go", "package core\n")
	repo.write("cmd/main.go", "package main\n")

	for i := range 2001 {
		repo.write(fmt.Sprintf("a/%04d.txt", i), "x\n")
	}

	resp := missionChanges(t, a, missionID)

	want := []string{`zz/core/log.go "Event log" agent`, `zz/core/new.go "Event log" unknown`}
	if got := markedRows(resp); !slices.Equal(got, want) {
		t.Fatalf("marked files = %q, want %q", got, want)
	}

	if !resp.Truncated || len(resp.Files) != 2000 {
		t.Fatalf("truncated = %v with %d files, want the list cut to 2000", resp.Truncated, len(resp.Files))
	}

	for i, path := range []string{"zz/core/log.go", "zz/core/new.go", "cmd/main.go", "a/0000.txt"} {
		if resp.Files[i].Path != path {
			t.Errorf("file %d = %s, want %s", i, resp.Files[i].Path, path)
		}
	}
}

// Module paths are relative to the project folder: a project below the
// repository's root and a mission in a worktree still find their modules.
func TestMissionChanges_CriticalModulesInWorktreeAndSubfolder(t *testing.T) {
	t.Parallel()

	repo := newSinceRepo(t)
	repo.write("backend/core/log.go", "package core\n")
	repo.commit(time.Now().Add(-time.Hour), "before the mission")

	worktree := filepath.Join(repo.dir, "backend", ".worktrees", "fix")
	repo.git(time.Now(), "worktree", "add", "-q", "-b", "fix", worktree)

	a := newChangesApp(t)
	project := filepath.Join(repo.dir, "backend")
	modules := api.SetProjectModulesRequest{Modules: []api.ProjectModule{{Path: "core", Name: eventLogModule, Importance: levelHigh}, {Path: libPath, Name: "Library"}}}

	inFolder := seedChangesMission(t, a, project, project)
	putModulesOf(t, a, changesProject, http.StatusOK, modules)
	repo.write("backend/core/log.go", "package core\n\nvar A int\n")
	repo.write("backend/lib/x.go", "package lib\n")

	if got, want := markedRows(missionChanges(t, a, inFolder)), []string{`backend/core/log.go "Event log" unknown`}; !slices.Equal(got, want) {
		t.Errorf("project below the root: marked files = %q, want %q", got, want)
	}

	inWorktree := startChangesMission(t, a, worktree)
	writeFileWithDirs(t, filepath.Join(worktree, "backend", "core", "new.go"), "package core\n")

	if got, want := markedRows(missionChanges(t, a, inWorktree)), []string{`backend/core/new.go "Event log" unknown`}; !slices.Equal(got, want) {
		t.Errorf("worktree: marked files = %q, want %q", got, want)
	}
}
