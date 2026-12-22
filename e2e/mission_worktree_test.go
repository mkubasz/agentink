//go:build e2e

package e2e_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// inWorktree launches a mission in a directory of its own and is the stage there.
func (s *reviewStage) inWorktree(prompt, profile string) *reviewStage {
	s.t.Helper()

	var m api.MissionView

	s.panel(http.MethodPost, "/v1/projects/demo/missions", api.LaunchMissionRequest{Prompt: prompt, Profile: profile, Worktree: true}, http.StatusCreated, &m)

	if m.Worktree == nil || m.Cwd != m.Worktree.Dir {
		s.t.Fatalf("launched in %s with worktree %+v", m.Cwd, m.Worktree)
	}

	waitFor(s.t, 20*time.Second, func() bool {
		var all []api.MissionView

		s.panel(http.MethodGet, "/v1/missions", nil, http.StatusOK, &all)

		return slices.ContainsFunc(all, func(o api.MissionView) bool { return o.MissionID == m.MissionID && o.Status == stateKey })
	})

	own := *s
	own.repo, own.mission = m.Cwd, m.MissionID

	return &own
}

func (s *reviewStage) wantClean() {
	s.t.Helper()

	if got := s.git("status", "--porcelain"); got != "" {
		s.t.Fatalf("%s is not clean:\n%s", s.repo, got)
	}
}

// Two missions of one project change the same file at once, each in its own directory:
// neither waits, and each one's Changes tab lists only its own work.
func TestE2E_TwoMissionsOneProject(t *testing.T) {
	t.Setenv("REX_CHILD", strconv.Itoa(os.Getpid())) // the agents' process, for the stand-in

	s := newReviewStage(t)
	base := s.git("rev-parse", "HEAD")

	var m api.MissionView

	s.panel(http.MethodPost, "/v1/projects/demo/missions", api.LaunchMissionRequest{Prompt: "add a parser", Profile: agentClaude}, http.StatusCreated, &m)
	s.mission = m.MissionID

	own := s.inWorktree("add a faster parser", agentClaude)
	first := s.commit(reviewedFile, "package demo\n\n"+reviewedLine+"\n", "feat: parser")
	second := own.commit(reviewedFile, "package demo\n", "feat: faster parser")

	for _, tc := range []struct {
		stage  *reviewStage
		commit string
	}{{s, first}, {own, second}} {
		resp := tc.stage.wantChanged(reviewedFile)
		if resp.StartCommit != base || tc.stage.git("rev-parse", "HEAD") != tc.commit {
			t.Fatalf("%s: changes since %s, want %s and its own commit on top", tc.stage.repo, resp.StartCommit, base)
		}

		tc.stage.wantClean()
	}

	if got := own.git("branch", "--show-current"); got != "agentink/"+own.mission || s.git("branch", "--show-current") != "main" {
		t.Fatalf("the second mission works on %q", got)
	}

	// The hub's own file for agy is there too, and git does not see it.
	agy := s.inWorktree("look around", "agy")
	if _, err := os.Stat(filepath.Join(agy.repo, ".agents", "hooks.json")); err != nil {
		t.Fatal(err)
	}

	agy.wantClean()
	s.wantClean()
}

// The directory of an ended mission goes only when nothing is lost with it, and what the
// mission changed is still there to read.
func TestE2E_RemoveMissionWorktree(t *testing.T) {
	t.Setenv("REX_CHILD", strconv.Itoa(os.Getpid()))

	s := newReviewStage(t)
	own := s.inWorktree("add a parser", agentClaude)
	own.commit(reviewedFile, "package demo\n", "feat: parser")
	own.wantChanged(reviewedFile)

	route := "/v1/missions/" + own.mission + "/worktree"
	kept := func(want ...string) {
		t.Helper()

		var refusal api.WorktreeRefusal

		s.panel(http.MethodDelete, route, nil, http.StatusConflict, &refusal)

		got := []string{}
		for _, r := range refusal.Reasons {
			got = append(got, r.Reason)
		}

		if !slices.Equal(got, want) {
			t.Fatalf("kept for %q, want %q", got, want)
		}
	}

	kept("live", "unmerged")
	s.panel(http.MethodPost, "/v1/missions/"+own.mission+"/stop", nil, http.StatusOK, &api.MissionView{})
	kept("unmerged")
	s.git("merge", "-q", "--ff-only", "agentink/"+own.mission)

	var m api.MissionView

	s.panel(http.MethodDelete, route, nil, http.StatusOK, &m)

	if _, err := os.Stat(own.repo); !os.IsNotExist(err) || !m.Worktree.Removed || s.git("branch", "--list", "agentink/*") != "" {
		t.Fatalf("after the removal: %v, %+v, branches %q", err, m.Worktree, s.git("branch", "--list", "agentink/*"))
	}

	if resp := own.wantChanged(reviewedFile); !slices.Contains(resp.Notes, "dir_gone") {
		t.Errorf("notes = %q, want dir_gone", resp.Notes)
	}

	s.wantClean()
}
