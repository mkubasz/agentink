package dispatchmission_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// commitAll commits everything in dir and returns the commit.
func commitAll(t *testing.T, dir, msg string) string {
	t.Helper()

	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", msg)

	out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "rev-parse", "HEAD").Output() //nolint:gosec // G204: a folder of the test
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, name string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// stood is where a mission's folder was at its start and at its end.
type stood struct {
	start, end           string
	startDirty, endDirty int
}

func assertStood(t *testing.T, when string, m api.MissionView, want stood) {
	t.Helper()

	if got := (stood{start: m.StartCommit, startDirty: m.StartDirty, end: m.EndCommit, endDirty: m.EndDirty}); got != want {
		t.Errorf("%s: folder stood at %+v, want %+v", when, got, want)
	}
}

// A mission carries the commit and the number of uncommitted paths of its folder
// at its start and at its end; a reopened one keeps its start only.
func TestLaunch_RecordsWhereTheFolderStood(t *testing.T) {
	t.Parallel()

	h, _, repo := setupDispatch(t, true, 1)
	git(t, repo, "init", "-q")
	start := commitAll(t, repo, "start")
	writeFile(t, repo, "a.txt")
	writeFile(t, repo, "b.txt")

	m, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}

	assertStood(t, "launched", m, stood{start: start, startDirty: 2})

	end := commitAll(t, repo, "the mission's")
	writeFile(t, repo, "c.txt")

	if m, err = h.Stop(t.Context(), m.MissionID); err != nil {
		t.Fatal(err)
	}

	assertStood(t, "stopped", m, stood{start: start, startDirty: 2, end: end, endDirty: 1})

	if m, err = h.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); err != nil {
		t.Fatal(err)
	}

	assertStood(t, "reopened", m, stood{start: start, startDirty: 2})
}

func TestLaunch_OutsideARepositoryHasNoStart(t *testing.T) {
	t.Parallel()

	h, _, repo := setupDispatch(t, true, 1)

	m, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "go"})
	if err != nil || m.Status != domain.MissionStatusRunning || m.StartCommit != "" {
		t.Fatalf("launched = %+v, %v, want it running with no start", m, err)
	}

	// A commit of later is not its start.
	git(t, repo, "init", "-q")
	commitAll(t, repo, "the mission's")

	if _, err := h.Stop(t.Context(), m.MissionID); err != nil {
		t.Fatal(err)
	}

	if m, err = h.Reopen(t.Context(), m.MissionID, api.ReopenMissionRequest{}); err != nil || m.StartCommit != "" {
		t.Errorf("reopened = %+v, %v, want it with no start", m, err)
	}
}

// A mission that waited starts from where the folder stands when its turn comes.
func TestQueue_StartIsReadWhenTheTurnComes(t *testing.T) {
	t.Parallel()

	var maxActive atomic.Int32

	maxActive.Store(1)

	h, missions := setupQueuedDispatch(t, &maxActive, 1, &fakeRuntime{})

	first, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}

	git(t, first.Cwd, "init", "-q")
	commitAll(t, first.Cwd, "before the second was asked for")

	second, _, err := h.Launch(t.Context(), testProjectAgentInk, api.LaunchMissionRequest{Prompt: "two"})
	if err != nil {
		t.Fatal(err)
	}

	start := commitAll(t, first.Cwd, "while it waited")

	if _, err := h.Stop(t.Context(), first.MissionID); err != nil {
		t.Fatal(err)
	}

	waitForStatus(t, missions, second.MissionID, domain.MissionStatusRunning)

	if got, _ := missions.Get(second.MissionID); got.StartCommit != start {
		t.Errorf("start = %q, want %q", got.StartCommit, start)
	}

	if _, err := h.Stop(t.Context(), second.MissionID); err != nil {
		t.Fatal(err)
	}
}

// One that was stopped in the queue starts when it is reopened, also when Rex did not
// say whether it opened the pane. What its agent commits at once comes after it.
func TestReopen_IsTheStartOfOneStoppedInTheQueue(t *testing.T) {
	t.Parallel()

	for name, launchErr := range map[string]error{"opened": nil, "cut": errCut} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFolderHub(t, nil)
			git(t, f.here, "init", "-q")
			commitAll(t, f.here, "before it was asked for")

			f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
			waits := f.launch(t, testProjectAgentInk, api.LaunchMissionRequest{})
			f.stop(t, waits.MissionID)

			start := commitAll(t, f.here, "while nobody ran it")
			writeFile(t, f.here, "a.txt")
			f.rt.says(func(rt *fakeRuntime) {
				rt.launchErr = launchErr
				rt.onLaunch = func() { commitAll(t, f.here, "the agent's") }
			})

			if _, err := f.Reopen(t.Context(), waits.MissionID, api.ReopenMissionRequest{ShareFolder: true}); (err != nil) != (launchErr != nil) {
				t.Fatalf("reopen = %v, want %v", err, launchErr)
			}

			got := f.view(t, waits.MissionID)
			if got.StartCommit != start || got.StartDirty != 1 || got.StartedAt == nil || !got.StartedAt.After(waits.CreatedAt) {
				t.Errorf("start = %q with %d at %v, want %q with 1, after %v", got.StartCommit, got.StartDirty, got.StartedAt, start, waits.CreatedAt)
			}
		})
	}
}

// A session that a person opened is a mission from its first hook: its folder's
// state then is its start, and a later hook does not move it.
func TestRegister_RecordsWhereTheFolderStood(t *testing.T) {
	t.Parallel()

	var (
		f     *reconnectFixture
		start string
		reg   api.RegisterMissionResponse
	)

	for range 3 { // on a busy machine git may once get too little time
		f = newReconnectFixture(t)
		git(t, f.projDir, "init", "-q")
		start = commitAll(t, f.projDir, "start")
		writeFile(t, f.projDir, "a.txt")

		if reg = f.registerExternal(t); reg.Mission.StartDirty == 1 {
			break
		}
	}

	assertStood(t, "registered", reg.Mission, stood{start: start, startDirty: 1})

	if at := reg.Mission.StartedAt; at == nil || !at.Equal(f.now) {
		t.Errorf("started at %v, want the time of the first hook", at)
	}

	commitAll(t, f.projDir, "later")
	f.endSession(t, reg, "real", 2*time.Second, "prompt_input_exit", "exit", domain.MissionStatusFinished)
	f.reattach(t, reg)

	m, _ := f.missions.Get(reg.MissionID)
	assertStood(t, "attached again", m, stood{start: start, startDirty: 1})
}

// The hook that registers a session waits less than a second for the hub, and the
// session's first record comes after the answer: a slow git costs the start state
// and nothing else.
func TestRegister_DoesNotWaitForASlowGit(t *testing.T) {
	t.Parallel()

	const hookLimit = 800 * time.Millisecond

	var took time.Duration

	for range 3 { // on a busy machine one alone may be late
		f := newReconnectFixture(t)
		git(t, f.projDir, "init", "-q")

		head := filepath.Join(f.projDir, ".git", "HEAD")
		if err := errors.Join(os.Remove(head), syscall.Mkfifo(head, 0o600)); err != nil { // git hangs on it
			t.Fatal(err)
		}

		began := time.Now()

		f.registerExternal(t)

		if took = time.Since(began); took < hookLimit {
			return
		}
	}

	t.Errorf("registered in %s, and the hook waits %s", took, hookLimit)
}
