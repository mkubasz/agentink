//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestE2E_INK73_QueueChain(t *testing.T) {
	t.Setenv("REX_CHILD", strconv.Itoa(os.Getpid()))

	s := newReviewStage(t)
	base := s.git("rev-parse", "HEAD")

	// 1. Launch mission A in its own worktree.
	ownA := s.inWorktree("build step A", agentClaude)
	commitA := ownA.commit("step_a.go", "package demo\nfunc StepA() {}\n", "feat: step A")

	// 2. Queue dependent mission C via CLI (--depends-on, --worktree).
	mC := launchDependentViaCLI(t, s, ownA.mission)

	// 3. cleanworktree refuses deleting A's worktree while C is queued (KeptForDependent).
	assertWorktreeKeptForDependent(t, s, ownA.mission, mC.MissionID)

	// 4. Finish A via `agentink-cli mission finish` using AGENTINK_MISSION_ID env default.
	envWithMission := append(slices.Clone(s.env), "AGENTINK_MISSION_ID="+ownA.mission)
	mustRun(t, inkCmd(s.ink, "mission", "finish"), envWithMission, ownA.repo)

	// 5. C automatically launches, branching from A's clean commit without auto-merging main.
	runC := waitMissionRunning(s, mC.MissionID)
	if runC.StartCommit != commitA {
		t.Fatalf("C StartCommit = %q, want %q", runC.StartCommit, commitA)
	}

	if gotMain := s.git("rev-parse", "main"); gotMain != base {
		t.Fatalf("main moved from %q to %q (no auto-merge allowed)", base, gotMain)
	}

	if _, err := os.Stat(filepath.Join(runC.Cwd, "step_a.go")); err != nil {
		t.Fatalf("C worktree missing step_a.go from A: %v", err)
	}

	// 6. Upstream stop halts dependent D in dependency_blocked.
	assertUpstreamStopHaltsDependent(t, s)
}

func launchDependentViaCLI(t *testing.T, s *reviewStage, parentID string) api.MissionView {
	t.Helper()

	outC := mustRun(t, inkCmd(s.ink, "mission", "launch", "--json",
		"--project", "demo",
		"--profile", agentClaude,
		"--depends-on", parentID,
		"--worktree",
		"build step C on top of A"), s.env, s.dir)

	var mC api.MissionView
	if err := json.Unmarshal(outC, &mC); err != nil {
		t.Fatalf("decode C: %v\n%s", err, outC)
	}

	if mC.Status != "queued" || mC.WaitsFor == nil || mC.WaitsFor.Reason != "dependency" {
		t.Fatalf("C after launch = %+v, want queued waiting on dependency", mC)
	}

	return mC
}

func assertWorktreeKeptForDependent(t *testing.T, s *reviewStage, parentID, childID string) {
	t.Helper()

	var refusal api.WorktreeRefusal
	s.panel(http.MethodDelete, "/v1/missions/"+parentID+"/worktree", nil, http.StatusConflict, &refusal)

	if !slices.ContainsFunc(refusal.Reasons, func(r api.WorktreeReason) bool {
		return r.Reason == "dependent" && r.MissionID == childID
	}) {
		t.Fatalf("cleanworktree refusal = %+v, want reason=dependent for %s", refusal, childID)
	}
}

func waitMissionRunning(s *reviewStage, missionID string) api.MissionView {
	var run api.MissionView

	waitFor(s.t, 20*time.Second, func() bool {
		var all []api.MissionView
		s.panel(http.MethodGet, "/v1/missions", nil, http.StatusOK, &all)

		for _, mv := range all {
			if mv.MissionID == missionID && mv.Status == "running" {
				run = mv

				return true
			}
		}

		return false
	})

	return run
}

func assertUpstreamStopHaltsDependent(t *testing.T, s *reviewStage) {
	t.Helper()

	ownB := s.inWorktree("build step B", agentClaude)

	var mD api.MissionView
	s.panel(http.MethodPost, "/v1/projects/demo/missions", api.LaunchMissionRequest{
		Prompt: "build step D", Profile: agentClaude, DependsOn: []string{ownB.mission}, Worktree: true,
	}, http.StatusCreated, &mD)

	s.panel(http.MethodPost, "/v1/missions/"+ownB.mission+"/stop", nil, http.StatusOK, &api.MissionView{})

	var all []api.MissionView
	s.panel(http.MethodGet, "/v1/missions", nil, http.StatusOK, &all)

	var viewD api.MissionView

	for _, mv := range all {
		if mv.MissionID == mD.MissionID {
			viewD = mv
		}
	}

	if viewD.Status != "queued" || viewD.WaitsFor == nil || viewD.WaitsFor.Reason != "dependency_blocked" {
		t.Fatalf("D after B stop = %+v, want queued with dependency_blocked", viewD)
	}
}
