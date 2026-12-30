//go:build e2e

package e2e_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	reviewWords  = "Return an error instead of zero"
	reviewedFile = "parse.go"
	reviewedLine = "func Parse() int { return 0 }"
)

// reviewStage is a hub with a stand-in for Rex and one repository, driven as the
// owner's panel, the mission's agent and its shell would.
type reviewStage struct {
	t                       *testing.T
	dir, repo, web, mission string
	ink                     string
	env                     []string
}

func newReviewStage(t *testing.T) *reviewStage {
	t.Helper()

	dir := shortDir(t)
	s := &reviewStage{t: t, dir: dir, repo: filepath.Join(dir, "demo"), ink: binary(t, "agentink-cli")}
	rex, socket := filepath.Join(dir, "rex.sh"), filepath.Join(dir, "d.sock")

	if err := os.WriteFile(rex, []byte(hostRex), 0o700); err != nil { //nolint:gosec // G306: the stand-in has to run
		t.Fatal(err)
	}

	if err := os.Mkdir(s.repo, 0o750); err != nil {
		t.Fatal(err)
	}

	s.git("init", "-q", "-b", "main")
	s.write("README.md", "# demo\n")
	s.git("add", "-A")
	s.git("commit", "-q", "-m", "base")

	a, err := app.New(config.Config{
		DataDir: filepath.Join(dir, "data"), SocketPath: socket, RenderOff: true, ObsidianBackup: e2eModeOff,
		RexBin: rex, InkBin: s.ink, EnableAgentLaunch: true, MaxActiveMissions: 4,
	}, "e2e-review", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = a.Close() })

	web, stop := serveUnixAndWeb(t, a, socket)
	t.Cleanup(stop)

	s.web = web
	s.env = slices.Concat(os.Environ(), []string{"AGENTINK_SOCKET=" + socket})

	mustRun(t, inkCmd(s.ink, "project", "add", s.repo, "--slug", "demo", "--orchestrator", "rex", "--type", "go"), s.env, dir)

	return s
}

func (s *reviewStage) git(args ...string) string {
	s.t.Helper()

	cmd := exec.CommandContext(s.t.Context(), "git", append([]string{"-C", s.repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // G204: the test's own arguments

	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func (s *reviewStage) write(name, body string) {
	s.t.Helper()

	if err := os.WriteFile(filepath.Join(s.repo, name), []byte(body), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// panel sends a request as the owner's page does.
func (s *reviewStage) panel(method, path string, in any, want int, out any) {
	s.t.Helper()

	raw := []byte{}

	if in != nil {
		var err error
		if raw, err = json.Marshal(in); err != nil {
			s.t.Fatal(err)
		}
	}

	doJSONDecode(s.t, method, s.web+path, strings.NewReader(string(raw)), loopbackHeaders(s.web), want, out)
}

// shell runs work as one Bash command of the agent, reported by its hooks.
func (s *reviewStage) shell(command string, work func()) {
	s.t.Helper()

	hook := func(event string) {
		payload, err := json.Marshal(map[string]any{
			"hook_event_name": event, "session_id": "e2e-" + s.mission, "cwd": s.repo, "tool_name": "Bash", "tool_use_id": "toolu_" + eventlog.NewID(time.Now()),
			"tool_input": map[string]string{"command": command}, "tool_response": map[string]string{"stdout": ""},
		})
		if err != nil {
			s.t.Fatal(err)
		}

		cmd := inkCmd(s.ink, "hook", agentClaude)
		cmd.Stdin = bytes.NewReader(payload)
		mustRun(s.t, cmd, append(slices.Clone(s.env), "AGENTINK_MISSION_ID="+s.mission), s.repo)
	}

	hook("PreToolUse")
	work()
	hook("PostToolUse")
}

func (s *reviewStage) commit(name, body, msg string) string {
	s.t.Helper()

	s.shell("printf … > "+name+" && git add -A && git commit -m '"+msg+"'", func() {
		s.write(name, body)
		s.git("add", "-A")
		s.git("commit", "-q", "-m", msg)
	})

	return s.git("rev-parse", "HEAD")
}

// wantChanged reads the Changes tab, which must list these paths and no other.
func (s *reviewStage) wantChanged(want ...string) api.MissionChangesResponse {
	s.t.Helper()

	var resp api.MissionChangesResponse

	s.panel(http.MethodGet, "/v1/missions/"+s.mission+"/changes", nil, http.StatusOK, &resp)

	paths := make([]string, 0, len(resp.Files))
	for _, f := range resp.Files {
		paths = append(paths, f.Path)
	}

	if !slices.Equal(paths, want) {
		s.t.Fatalf("changed files = %v, want %v", paths, want)
	}

	return resp
}

// typed is what Rex was told to type into the mission's pane.
func (s *reviewStage) typed() string {
	raw, _ := os.ReadFile(filepath.Join(s.dir, "rex", "b0.typed")) // absent until the first line

	return string(raw)
}

// The owner's round over a mission that commits in its shell: the committed file
// is listed, a comment goes back to the agent as one line, the agent reads it
// with ink, and the second review accepts and closes the mission.
func TestE2E_MissionCommitReviewAndAccept(t *testing.T) {
	t.Setenv("REX_CHILD", strconv.Itoa(os.Getpid())) // the agent's process, for the stand-in

	s := newReviewStage(t)
	base := s.git("rev-parse", "HEAD")

	var m api.MissionView

	s.panel(http.MethodPost, "/v1/projects/demo/missions", api.LaunchMissionRequest{Prompt: "add a parser", Profile: agentClaude}, http.StatusCreated, &m)

	s.mission = m.MissionID
	if m.Status != stateKey || m.StartCommit != base {
		t.Fatalf("launched = %s from %q, want running from %s", m.Status, m.StartCommit, base)
	}

	s.commit(reviewedFile, "package demo\n\n"+reviewedLine+"\n", "feat: parser")

	if resp := s.wantChanged(reviewedFile); resp.StartCommit != base {
		t.Fatalf("changes since %s, want %s", resp.StartCommit, base)
	}

	s.sendBack()

	end := s.commit("parse_test.go", "package demo\n", "test: parser")
	s.wantChanged(reviewedFile, "parse_test.go")

	// Local Review Accept & Close finishes the mission so dependents unblock (ADR 0077).
	if m = s.accept(); m.Status != "finished" || m.EndCommit != end {
		t.Fatalf("closed = %s at %q, want finished at %s", m.Status, m.EndCommit, end)
	}

	s.wantChanged(reviewedFile, "parse_test.go")
}

// sendBack asks for a change of one line and checks what reaches the agent.
func (s *reviewStage) sendBack() {
	s.t.Helper()

	raw, err := os.ReadFile(filepath.Join(s.repo, reviewedFile))
	if err != nil {
		s.t.Fatal(err)
	}

	sum := sha256.Sum256(raw)

	var round api.MissionReviewsResponse

	s.panel(http.MethodPut, "/v1/missions/"+s.mission+"/review/comments/"+eventlog.NewID(time.Now()), api.PutReviewCommentRequest{
		Path: reviewedFile, Side: "new", StartLine: 3, EndLine: 3, SHA256: hex.EncodeToString(sum[:]), Quote: reviewedLine, Text: reviewWords,
	}, http.StatusOK, &round)

	id := s.finish(api.FinishReviewRequest{Revision: round.Revision, Verdict: "changes"}).Review.ID
	line := "AgentInk review " + id + " of mission " + s.mission + ": changes requested. Read it with: agentink-cli review show " + id

	waitFor(s.t, 10*time.Second, func() bool { return strings.Contains(s.typed(), line) })

	if got := s.typed(); strings.Contains(got, reviewWords) || strings.Contains(got, reviewedFile) {
		s.t.Fatalf("the owner's words or a path were typed into the pane:\n%s", got)
	}

	waitFor(s.t, 10*time.Second, func() bool { return s.reviews().Finished[0].Delivery == "sent" })

	shown := string(mustRun(s.t, inkCmd(s.ink, "review", "show", id), s.env, s.repo))
	if !strings.Contains(shown, "changes requested") || !strings.Contains(shown, "1. "+reviewedFile+":3\n  > "+reviewedLine+"\n  "+reviewWords+"\n") {
		s.t.Fatalf("agentink-cli review show printed:\n%s", shown)
	}
}

// accept takes the work and closes the mission; the agent hears nothing of it.
func (s *reviewStage) accept() api.MissionView {
	s.t.Helper()

	done := s.finish(api.FinishReviewRequest{Revision: s.reviews().Revision, Verdict: "accept", Close: true})
	if !done.Closed || done.Review.Delivery != "" || strings.Count(s.typed(), "AgentInk review") != 1 {
		s.t.Fatalf("accepted = %+v, want the mission closed and nothing to deliver; typed:\n%s", done, s.typed())
	}

	var rows []api.MissionView

	s.panel(http.MethodGet, "/v1/missions?project=demo", nil, http.StatusOK, &rows)

	if len(rows) != 1 {
		s.t.Fatalf("missions = %+v, want one", rows)
	}

	return rows[0]
}

func (s *reviewStage) finish(req api.FinishReviewRequest) api.FinishReviewResponse {
	s.t.Helper()

	var done api.FinishReviewResponse

	s.panel(http.MethodPost, "/v1/missions/"+s.mission+"/review/finish", req, http.StatusOK, &done)

	return done
}

func (s *reviewStage) reviews() api.MissionReviewsResponse {
	s.t.Helper()

	var all api.MissionReviewsResponse

	s.panel(http.MethodGet, "/v1/missions/"+s.mission+"/reviews", nil, http.StatusOK, &all)

	return all
}
