package dispatchmission_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const ownWorktree = `{"worktree":true}`

func commit(t *testing.T, repo, file string) string {
	t.Helper()

	writeFile(t, repo, file)
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", file)

	return gitrepo.ReadState(t.Context(), repo).Head
}

// newRepoHub is a hub whose first project is a repository with a commit and with one
// file that nobody committed.
func newRepoHub(t *testing.T, with func(*dispatchmission.Options)) (*folderHub, string) {
	t.Helper()

	f := newFolderHub(t, with)
	git(t, f.here, "init", "-q")
	head := commit(t, f.here, "CLAUDE.md")
	writeFile(t, f.here, "draft.md")

	return f, head
}

func (f *folderHub) ownDir(id string) string {
	return filepath.Join(f.here, ".agentink", "worktrees", id)
}

// Two missions of one project work at once, each in files of its own.
func TestWorktree_StartsBesideTheHolder(t *testing.T) {
	t.Parallel()

	f, head := newRepoHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	dir := f.ownDir(second.MissionID)

	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)
	assertRunning(t, "the holder", f.view(t, first.MissionID))

	m := f.view(t, second.MissionID)
	if want := (api.MissionWorktree{Dir: dir, Branch: "agentink/" + second.MissionID}); m.Worktree == nil || *m.Worktree != want || m.Cwd != dir {
		t.Errorf("cwd %s, worktree %+v, want %+v", m.Cwd, m.Worktree, want)
	}

	if m.StartCommit != head || m.StartDirty != 0 {
		t.Errorf("starts at %s with %d files changed, want %s and none", m.StartCommit, m.StartDirty, head)
	}

	if got := gitrepo.ReadState(t.Context(), dir); got != (gitrepo.State{Head: head}) {
		t.Errorf("the directory is at %+v, want %s and clean", got, head)
	}

	req := f.rt.lastReq
	if prompt := strings.Join(req.Command, " "); req.Cwd != dir || !strings.Contains(prompt, dir) {
		t.Errorf("launched in %s with %s, want %s in both", req.Cwd, prompt, dir)
	}

	// It holds its own directory alone.
	third := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	assertWaits(t, "in the project's folder", third, mission.WaitsForFolder, first.MissionID)
	assertWaits(t, "in that directory", f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Cwd: dir}), mission.WaitsForFolder, second.MissionID)

	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, third.MissionID, mission.MissionStatusRunning)
}

// It starts from the project as it is when its turn comes, and its skills are the
// project's: the directory is not there before.
func TestWorktree_WaitsForASlot(t *testing.T) {
	t.Parallel()

	skills, err := profiles.ParseSkillsJSON([]byte(`{"rules":[{"id":"r1","match":{},"items":[{"kind":"doc","path":"CLAUDE.md","label":"Rules"}]}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	f, _ := newRepoHub(t, func(o *dispatchmission.Options) { o.Skills = skills })
	f.maxActive.Store(1)

	first := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	assertWaits(t, "second", f.view(t, second.MissionID), mission.WaitsForSlots, "")

	if _, err := os.Stat(f.ownDir(second.MissionID)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the directory of a waiting mission: %v, want none", err)
	}

	head := commit(t, f.here, "later.md")

	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)

	if m := f.view(t, second.MissionID); m.StartCommit != head || len(m.SkillItems) != 1 {
		t.Errorf("starts at %s with skills %v, want %s and the project's", m.StartCommit, m.SkillItems, head)
	}

	if prompt := strings.Join(f.rt.lastReq.Command, " "); !strings.Contains(prompt, "CLAUDE.md") {
		t.Errorf("launched without the skills: %s", prompt)
	}
}

// A project that is a folder of a repository stays that folder in the directory.
func TestWorktree_ProjectInsideARepository(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	app := filepath.Join(repo, "app")

	if err := os.Mkdir(app, 0o750); err != nil {
		t.Fatal(err)
	}

	git(t, repo, "init", "-q")
	commit(t, app, "a.txt")

	f := newFolderHub(t, func(o *dispatchmission.Options) {
		o.Projects = stubProjects{items: []api.Project{{Slug: testProjectAgentInk, Path: app}}}
	})
	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusRunning)

	if want := filepath.Join(app, ".agentink", "worktrees", m.MissionID, "app"); f.rt.lastReq.Cwd != want {
		t.Errorf("launched in %s, want %s", f.rt.lastReq.Cwd, want)
	}
}

func TestWorktree_Refusals(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{slug}/missions", f.HandleLaunch)

	for name, tc := range map[string]struct{ project, prompt string }{
		"leads a spec":     {testProjectAgentInk, "/spec INK-7"},
		"not a repository": {testProjectOther, "go"},
	} {
		rec := postMissionJSON(mux, "/v1/projects/"+tc.project+"/missions", `{"prompt":"`+tc.prompt+`","worktree":true}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s, want 422", name, rec.Code, rec.Body)
		}
	}

	if all := f.List(mission.MissionFilter{}); len(all) != 0 {
		t.Errorf("a refused launch left %+v", all)
	}
}

// Its directory is made at its turn, which never came: a reopen says so, and not that the
// project's folder is gone.
func TestWorktree_StoppedInTheQueueCannotBeReopened(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	f.maxActive.Store(1)
	f.launch(t, testProjectOther, api.LaunchMissionRequest{})

	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	f.stop(t, m.MissionID)

	if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, mission.ErrWorktreeMissing) {
		t.Errorf("reopen = %v, want %v", err, mission.ErrWorktreeMissing)
	}
}

// A directory that git cannot make ends the mission, and says why; no agent was started.
func TestWorktree_CannotBeMade(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	writeFile(t, f.here, ".agentink") // a file where the folder should be

	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusFailed)

	if v := f.view(t, m.MissionID); v.EndUnconfirmed || !strings.Contains(v.Reason, "worktree") {
		t.Errorf("unconfirmed %v, reason %q, want a sure end and git's reason", v.EndUnconfirmed, v.Reason)
	}

	if n := len(f.rt.launches()); n != 0 {
		t.Errorf("%d agents were started", n)
	}

	if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, mission.ErrWorktreeMissing) {
		t.Errorf("reopen = %v, want %v", err, mission.ErrWorktreeMissing)
	}

	// Nothing was left of it, so the panel offers neither to reopen nor to remove it.
	awaitView(t, f, m.MissionID, "without a directory", func(v api.MissionView) bool { return v.Worktree.Removed })
}

func awaitView(t *testing.T, f *folderHub, id, what string, ok func(api.MissionView) bool) {
	t.Helper()

	for deadline := time.Now().Add(time.Minute); !ok(f.view(t, id)); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the mission is not %s: %+v", what, f.view(t, id))
		}
	}
}

// In a directory without its checkout the agent's git would work on the project's files.
func TestReopen_DirectoryWithoutItsCheckout(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusRunning)
	f.stop(t, m.MissionID)

	refused := func(state string) {
		if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); !errors.Is(err, mission.ErrWorktreeMissing) {
			t.Errorf("%s: reopen = %v, want %v", state, err, mission.ErrWorktreeMissing)
		}
	}

	git(t, f.here, "worktree", "lock", "--reason", "initializing", f.ownDir(m.MissionID)) // as git does until it has written all
	refused("half made")

	if err := os.Remove(filepath.Join(f.ownDir(m.MissionID), ".git")); err != nil {
		t.Fatal(err)
	}

	refused("no checkout")

	if n := len(f.rt.launches()); n != 1 {
		t.Errorf("%d agents were started, want only the first", n)
	}
}

// The owner may ask for a spec also when the mission goes on.
func TestReopen_SpecFromAWorktree(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	waitForStatus(t, f.missions, m.MissionID, mission.MissionStatusRunning)
	f.stop(t, m.MissionID)

	if _, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{Prompt: "/spec INK-30"}); !errors.Is(err, mission.ErrWorktreeForSpec) {
		t.Errorf("reopen = %v, want %v", err, mission.ErrWorktreeForSpec)
	}

	if v, err := f.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{Prompt: "read docs/specs/INK-30.md"}); err != nil || v.Status != mission.MissionStatusRunning {
		t.Errorf("reopen = %s, %v, want it running", v.Status, err)
	}
}

// Git may need minutes for the files of a large repository, and the owner may stop the
// mission meanwhile: no agent starts after that.
func TestWorktree_StoppedWhileGitMakesIt(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	started, goOn := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "go-on")

	git(t, f.here, "config", "filter.slow.smudge", "touch '"+started+"'; while [ ! -e '"+goOn+"' ]; do sleep 0.05; done; cat")
	writeFile(t, filepath.Join(f.here, ".git", "info"), "attributes")

	if err := os.WriteFile(filepath.Join(f.here, ".git", "info", "attributes"), []byte("CLAUDE.md filter=slow\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	m := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})

	awaitView(t, f, m.MissionID, "being made", func(api.MissionView) bool {
		_, err := os.Stat(started)

		return err == nil
	})
	f.stop(t, m.MissionID)

	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	awaitView(t, f, m.MissionID, "confirmed", func(v api.MissionView) bool { return !v.EndUnconfirmed })
	f.Close() // all of the launch is written

	v := f.view(t, m.MissionID)
	if n := len(f.rt.launches()); v.Status != mission.MissionStatusStopped || n != 0 {
		t.Errorf("%s with %d agents started, want it stopped and none", v.Status, n)
	}

	if v.Worktree == nil || v.Worktree.Removed {
		t.Errorf("worktree = %+v, want it there for the owner to remove", v.Worktree)
	}
}

// "In its own directory": the waiting mission starts beside the one that is in its way.
func TestRequeue_IntoItsOwnDirectory(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	spec := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Prompt: "/spec INK-7"})

	f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	plain := f.launch(t, testProjectOther, api.LaunchMissionRequest{}) // not a repository

	for id, want := range map[string]bool{second.MissionID: true, spec.MissionID: false, plain.MissionID: false} {
		if got := f.view(t, id).WaitsFor.CanWorktree; got != want {
			t.Errorf("%s: offered %v, want %v", id, got, want)
		}
	}

	if code, _ := f.requeue(t, spec.MissionID, ownWorktree); code != http.StatusUnprocessableEntity {
		t.Errorf("a mission that leads a spec: %d, want 422", code)
	}

	if code, _ := f.requeue(t, second.MissionID, `{"worktree":true,"share_folder":true}`); code != http.StatusBadRequest {
		t.Errorf("both at once: %d, want 400", code)
	}

	assertWaits(t, "after the refusals", f.view(t, second.MissionID), mission.WaitsForFolder, first.MissionID)

	if code, m := f.requeue(t, second.MissionID, ownWorktree); code != http.StatusOK || m.MissionID != second.MissionID || m.Cwd != f.ownDir(second.MissionID) {
		t.Fatalf("requeue = %d %+v, want the same mission in its own directory", code, m)
	}

	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)

	if req := f.rt.lastReq; req.Cwd != f.ownDir(second.MissionID) || !strings.Contains(strings.Join(req.Command, " "), req.Cwd) {
		t.Errorf("launched in %s with %v, want its own directory in both", req.Cwd, req.Command)
	}

	assertWaits(t, "the one behind it", f.view(t, spec.MissionID), mission.WaitsForFolder, first.MissionID)
}

// The owner's word can come while the queue already makes the command for the old
// folder: that command is not the one that starts.
func TestRequeue_WhileItsTurnComes(t *testing.T) {
	t.Parallel()

	var (
		f     *folderHub
		order string
		armed bool
	)

	f, _ = newRepoHub(t, func(o *dispatchmission.Options) {
		o.Modules = func(ctx context.Context, _ string) profiles.ModuleContext {
			if armed {
				armed = false

				if _, err := f.Requeue(ctx, order, api.RequeueMissionRequest{Worktree: true}); err != nil {
					t.Errorf("requeue: %v", err)
				}
			}

			return profiles.ModuleContext{}
		}
	})
	first := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	second := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	order, armed = second.MissionID, true

	f.stop(t, first.MissionID)
	waitForStatus(t, f.missions, second.MissionID, mission.MissionStatusRunning)

	if req := f.rt.lastReq; req.Cwd != f.ownDir(second.MissionID) || len(f.rt.launches()) != 2 {
		t.Errorf("launched %v, the last in %s, want one start in its own directory", f.rt.launches(), req.Cwd)
	}
}

// A mission that waits with a directory of its own still gets it after a restart.
func TestRestoreQueue_WithItsOwnDirectory(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)
	f.maxActive.Store(1)

	first := f.launch(t, testProjectOther, api.LaunchMissionRequest{})
	asked := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{Worktree: true})
	runs := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
	told := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})

	if code, _ := f.requeue(t, told.MissionID, ownWorktree); code != http.StatusOK {
		t.Fatalf("requeue = %d", code)
	}

	f.restart(t, nil)
	f.maxActive.Store(10)
	f.NotifyCapacityChanged()

	for _, id := range []string{asked.MissionID, runs.MissionID, told.MissionID} {
		waitForStatus(t, f.missions, id, mission.MissionStatusRunning)
	}

	for id, want := range map[string]string{
		first.MissionID: f.there, asked.MissionID: f.ownDir(asked.MissionID), runs.MissionID: f.here, told.MissionID: f.ownDir(told.MissionID),
	} {
		if m := f.view(t, id); m.Cwd != want || (m.Worktree != nil) != strings.Contains(want, "worktrees") {
			t.Errorf("%s works in %s (%+v), want %s", id, m.Cwd, m.Worktree, want)
		}
	}
}

func TestPreview_WhatAWorktreeWouldLack(t *testing.T) {
	t.Parallel()

	f, _ := newRepoHub(t, nil)

	for name, tc := range map[string]struct {
		project string
		req     api.MissionPreviewRequest
		want    api.WorktreePreview
	}{
		"not asked for":    {testProjectAgentInk, api.MissionPreviewRequest{Prompt: "go"}, api.WorktreePreview{}},
		"asked for":        {testProjectAgentInk, api.MissionPreviewRequest{Prompt: "go", Worktree: true}, api.WorktreePreview{Uncommitted: 1}},
		"leads a spec":     {testProjectAgentInk, api.MissionPreviewRequest{Prompt: "/spec", Worktree: true}, api.WorktreePreview{Refused: "spec"}},
		"not a repository": {testProjectOther, api.MissionPreviewRequest{Prompt: "go", Worktree: true}, api.WorktreePreview{Refused: "no_repository"}},
	} {
		got, err := f.Preview(t.Context(), tc.project, tc.req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if got.Worktree == nil || *got.Worktree != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got.Worktree, tc.want)
		}

		// The command is there to be copied, and nobody makes a directory for a copy.
		if strings.Contains(got.BriefPreview+got.Cwd, "worktrees") {
			t.Errorf("%s: works in %s: %s", name, got.Cwd, got.BriefPreview)
		}
	}
}
