package dispatchmission_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/dispatchmission"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // test helper

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

type depChainHarness struct {
	repo     string
	h        *dispatchmission.Handler
	missions *mission.Missions
	nowMu    sync.Mutex
	curNow   time.Time
	timerMu  sync.Mutex
	timerCh  chan time.Time
}

func newDepChainHarness(t *testing.T) *depChainHarness {
	t.Helper()

	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	gitRun(t, repo, "init", "-q", "-b", "main")

	if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "base")

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	b := bus.New(store, slog.New(slog.DiscardHandler))
	missions := mission.NewMissions()

	b.Subscribe("agents.missions", func(_ context.Context, e eventlog.Envelope) error { return missions.Apply(e) })

	dh := &depChainHarness{
		repo:     repo,
		missions: missions,
		curNow:   time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC),
	}

	dh.h = dispatchmission.New(dispatchmission.Options{
		Bus:          b,
		Projects:     fakeProjects{bySlug: map[string]api.Project{testProjectAgentInk: {Slug: testProjectAgentInk, Path: repo, Type: "go"}}},
		Missions:     missions,
		Runtime:      &fakeRuntime{},
		EnableLaunch: true,
		MaxActive:    4,
		QueueEnabled: true,
		DataDir:      t.TempDir(),
		Now:          dh.now,
		After:        dh.after,
	})
	b.React("agents.dispatchmission", dh.h.HandleEvent, dispatchmission.WakeEvents()...)
	t.Cleanup(dh.h.Close)

	return dh
}

func (d *depChainHarness) now() time.Time {
	d.nowMu.Lock()
	defer d.nowMu.Unlock()

	return d.curNow
}

func (d *depChainHarness) setNow(tm time.Time) {
	d.nowMu.Lock()
	d.curNow = tm
	d.nowMu.Unlock()
}

func (d *depChainHarness) after(_ time.Duration) <-chan time.Time {
	d.timerMu.Lock()
	defer d.timerMu.Unlock()

	ch := make(chan time.Time, 1)
	d.timerCh = ch

	return ch
}

func (d *depChainHarness) fireTimer(at time.Time) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.timerMu.Lock()
		ch := d.timerCh
		d.timerMu.Unlock()

		if ch != nil {
			select {
			case ch <- at:
			default:
			}

			return
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func (d *depChainHarness) findView(missionID string) api.MissionView {
	for _, mv := range d.h.List(mission.Filter{Project: testProjectAgentInk}) {
		if mv.MissionID == missionID {
			return mv
		}
	}

	return api.MissionView{}
}

func TestDispatch_DependencyChainWorktreeAndNotBefore(t *testing.T) {
	t.Parallel()

	d := newDepChainHarness(t)
	ctx := t.Context()

	// 1. Launch A in a worktree and commit feature_a.txt.
	mA, created, err := d.h.Launch(ctx, testProjectAgentInk, api.LaunchMissionRequest{Prompt: "build feature A", Worktree: true})
	if err != nil || !created {
		t.Fatalf("Launch A = (%+v, %v, %v)", mA, created, err)
	}

	waitForStatus(t, d.missions, mA.MissionID, mission.MissionStatusRunning)
	mA, _ = d.missions.Get(mA.MissionID)

	if err := os.WriteFile(filepath.Join(mA.Cwd, "feature_a.txt"), []byte("from A\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	gitRun(t, mA.Cwd, "add", "feature_a.txt")
	gitRun(t, mA.Cwd, "commit", "-q", "-m", "feat: A")
	commitA := gitRun(t, mA.Cwd, "rev-parse", "HEAD")

	// 2. Reject worktree=false with worktree parent; queue C with worktree=true + not_before.
	if _, _, err := d.h.Launch(ctx, testProjectAgentInk, api.LaunchMissionRequest{
		Prompt: "build C without worktree", DependsOn: []string{mA.MissionID}, Worktree: false,
	}); !errors.Is(err, mission.ErrDependentRequiresWorktree) {
		t.Fatalf("Launch C without worktree err = %v, want ErrDependentRequiresWorktree", err)
	}

	notBefore := d.now().Add(1 * time.Hour)

	mC, created, err := d.h.Launch(ctx, testProjectAgentInk, api.LaunchMissionRequest{
		Prompt: "build feature C on top of A", DependsOn: []string{mA.MissionID}, Worktree: true, NotBefore: &notBefore,
	})
	if err != nil || !created || mC.Status != mission.MissionStatusQueued {
		t.Fatalf("Launch C = (%+v, %v, %v)", mC, created, err)
	}

	assertRequeueGuards(t, d, mC, notBefore)

	// 3. Finish A with pre-cancelled caller context (self-kill safe).
	finishParentAndCheckNotBefore(t, d, mA.MissionID, mC.MissionID, commitA)

	// 4. Advance clock past not_before and fire timer -> C branches from A's commit.
	d.setNow(notBefore.Add(time.Second))
	d.fireTimer(notBefore.Add(time.Second))
	waitForStatus(t, d.missions, mC.MissionID, mission.MissionStatusRunning)
	assertChainedWorktree(t, d.missions, mC.MissionID, commitA)
}

func finishParentAndCheckNotBefore(t *testing.T, d *depChainHarness, parentID, childID, commitA string) {
	t.Helper()

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()

	finA, err := d.h.Finish(canceledCtx, parentID)
	if err != nil || finA.Status != mission.MissionStatusFinished || finA.EndCommit != commitA || finA.EndDirty != 0 {
		t.Fatalf("Finish A = (%+v, %v), want finished at %s clean", finA, err, commitA)
	}

	if mainHead := gitRun(t, d.repo, "rev-parse", "main"); mainHead == commitA {
		t.Fatalf("main was unexpectedly auto-merged to %s", commitA)
	}

	if viewC := d.findView(childID); viewC.WaitsFor == nil || viewC.WaitsFor.Reason != mission.WaitsForNotBefore {
		t.Fatalf("C after A finish waits_for = %+v, want not_before", viewC.WaitsFor)
	}
}

func assertRequeueGuards(t *testing.T, d *depChainHarness, mC api.MissionView, notBefore time.Time) {
	t.Helper()

	if mC.WaitsFor == nil || mC.WaitsFor.Reason != mission.WaitsForDependency || mC.WaitsFor.CanWorktree {
		t.Fatalf("C waits_for = %+v, want dependency with CanWorktree=false", mC.WaitsFor)
	}

	if _, err := d.h.Requeue(t.Context(), mC.MissionID, api.RequeueMissionRequest{
		NotBefore: &notBefore, ClearNotBefore: true,
	}); !errors.Is(err, mission.ErrBadSchedule) {
		t.Fatalf("Requeue both schedule flags err = %v, want ErrBadSchedule", err)
	}

	if _, err := d.h.Requeue(t.Context(), mC.MissionID, api.RequeueMissionRequest{ShareFolder: true}); err != nil {
		t.Fatalf("Requeue share_folder: %v", err)
	}

	if curC, _ := d.missions.Get(mC.MissionID); curC.Status != mission.MissionStatusQueued {
		t.Fatalf("Requeue bypassed depends_on: C status = %q", curC.Status)
	}
}

func assertChainedWorktree(t *testing.T, missions *mission.Missions, missionID, commitA string) {
	t.Helper()

	runC, _ := missions.Get(missionID)
	if runC.StartCommit != commitA {
		t.Fatalf("C StartCommit = %q, want parent A commit %q", runC.StartCommit, commitA)
	}

	if gotHead := gitRun(t, runC.Cwd, "rev-parse", "HEAD"); gotHead != commitA {
		t.Fatalf("C worktree HEAD = %q, want %q", gotHead, commitA)
	}

	if _, err := os.Stat(filepath.Join(runC.Cwd, "feature_a.txt")); err != nil {
		t.Fatalf("C worktree missing A's file: %v", err)
	}
}
