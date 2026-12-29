//go:build e2e

package e2e_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const evidenceSpec = "SHP-21"

// evidenceStage is a hub that guards the moves of a shop's one open spec.
type evidenceStage struct {
	t                      *testing.T
	dir, repo, ink, socket string
	env                    []string
	web                    string
	stop                   func()
	// models lets the hub call the programs of the models that are in PATH.
	models bool
}

// A spec goes from its plan to its close on what the hub saw run: a move is refused
// until the rows are true for the code as it is, and the report says what the
// reviews missed. All of it holds after the hub was started again.
func TestE2E_SpecEvidence(t *testing.T) {
	t.Parallel()

	s := newEvidenceStage(t)

	s.refused("INK-2's guards ask for an accepted plan", "Fix:", "spec", "move", evidenceSpec, "QA")
	s.ok("spec", "move", evidenceSpec, "Developer")

	if s.checks().AcceptedAt == nil {
		t.Fatal("the move to Developer accepts the plan")
	}

	s.refused("QA needs the gate's result", "Fix: ink check run SHP-21 gate", "spec", "move", evidenceSpec, "QA")
	s.ok("check", "run", evidenceSpec, "gate")
	s.wantRow("G1", api.CheckConfirmed)

	// The code changes after its check, so the result no longer counts, until it runs again.
	s.append("hours.txt", "Friday: 9-15\n")

	if row := s.wantRow("G1", api.CheckStale); !slices.Equal(row.ChangedFiles, []string{"hours.txt"}) {
		t.Fatalf("changed files: %v", row.ChangedFiles)
	}

	s.refused("a stale gate does not open QA", "hours.txt", "spec", "move", evidenceSpec, "QA")
	s.ok("check", "run", evidenceSpec, "gate")

	// The reviews call the code clean, and a row fails after that.
	s.ok("check", "review", evidenceSpec, "--round", "1", "--findings", "reviews/round-1.json")
	s.ok("check", "review", evidenceSpec, "--round", "2", "--findings", "reviews/round-2.json")
	s.ok("spec", "move", evidenceSpec, "QA")
	s.refused("nobody wrote Sunday's hours", api.CheckFailed, "check", "run", evidenceSpec, "G2")
	s.append("hours.txt", "Sunday: closed\n")
	s.ok("check", "run", evidenceSpec, "G1", "G2", "G3")

	if row := s.wantRow("G2", api.CheckConfirmed); !row.Caught {
		t.Fatalf("G2 failed once and was mended: %+v", row)
	}

	s.refused("nobody looked at the sign", "G4", "spec", "move", evidenceSpec, "Done")
	s.pass("G4")

	// Writing the record is not a change of the code.
	s.append("docs/specs/notes.md", "The sign is blue.\n")
	s.ok("check", "ready", evidenceSpec, "--for", "done")
	s.ok("spec", "move", evidenceSpec, "Done")

	before, report := s.checks(), s.report()
	if !before.Closed || len(report.Rounds) != 2 || report.Right != 3 || report.Wrong != 1 || !slices.Equal(report.Missed, []string{"G2"}) {
		t.Fatalf("closed %v, report %+v", before.Closed, report)
	}

	// The close stays as it was, whatever happens to the code and to the hub.
	s.append("hours.txt", "Monday is a holiday\n")
	s.stop()
	s.serve()

	if after := s.checks(); !sameJSON(t, before.Rows, after.Rows) || !after.Closed {
		t.Fatalf("after a restart:\n%+v\nbefore:\n%+v", after, before)
	}

	if again := s.report(); !sameJSON(t, report, again) {
		t.Fatalf("after a restart: %+v, before: %+v", again, report)
	}
}

func newEvidenceStage(t *testing.T) *evidenceStage {
	t.Helper()

	return openShop(t, false, filepath.Join("testdata", "evidence"))
}

// openShop starts a hub with a shop made of the files of these folders.
func openShop(t *testing.T, models bool, folders ...string) *evidenceStage {
	t.Helper()

	dir := shortDir(t)
	s := &evidenceStage{
		t: t, dir: dir, repo: filepath.Join(dir, "shop"), ink: binary(t, "agentink-cli"), socket: filepath.Join(dir, "d.sock"), models: models,
	}

	for _, folder := range folders {
		if err := os.CopyFS(s.repo, os.DirFS(folder)); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-qm", "a shop"}} {
		git := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "maintenance.auto=false"}, args...)
		mustRun(t, exec.CommandContext(t.Context(), "git", git...), os.Environ(), s.repo) //nolint:gosec // G204: the test's own arguments
	}

	// The test itself may run inside a mission, whose project is not this one.
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "AGENTINK_") {
			s.env = append(s.env, v)
		}
	}

	s.env = append(s.env, "AGENTINK_SOCKET="+s.socket)
	s.serve()
	s.ok("project", "add", s.repo, "--slug", "shop")

	return s
}

func (s *evidenceStage) serve() {
	s.t.Helper()

	cfg := config.Config{
		DataDir: filepath.Join(s.dir, "data"), SocketPath: s.socket, RenderOff: true, ObsidianBackup: e2eModeOff, RexBin: e2eModeOff,
	}
	if s.models {
		cfg.HTTPListen = config.DefaultHTTPListen // the hub does not listen by itself, it only reads that it has a panel
	}

	a, err := app.New(cfg, "e2e-evidence", slog.New(slog.DiscardHandler))
	if err != nil {
		s.t.Fatal(err)
	}

	web, stop := serveUnixAndWeb(s.t, a, s.socket)
	s.web = web
	s.stop = func() {
		stop()

		if err := a.Close(); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *evidenceStage) ok(args ...string) []byte {
	s.t.Helper()

	return mustRun(s.t, inkCmd(s.ink, args...), s.env, s.repo)
}

func (s *evidenceStage) refused(why, want string, args ...string) {
	s.t.Helper()

	cmd := inkCmd(s.ink, args...)
	cmd.Env, cmd.Dir = s.env, s.repo

	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), want) {
		s.t.Fatalf("%s: ink %v gave %v, want %q in:\n%s", why, args, err, want, out)
	}
}

func (s *evidenceStage) append(name, text string) {
	s.t.Helper()

	f, err := os.OpenFile(filepath.Join(s.repo, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: a file of the test's own repository
	if err != nil {
		s.t.Fatal(err)
	}

	if _, err := f.WriteString(text); err != nil {
		s.t.Fatal(err)
	}

	if err := f.Close(); err != nil {
		s.t.Fatal(err)
	}
}

func (s *evidenceStage) checks() api.SpecChecks {
	s.t.Helper()

	var got api.SpecChecks
	if err := json.Unmarshal(s.ok("check", "status", evidenceSpec, "--json"), &got); err != nil {
		s.t.Fatal(err)
	}

	return got
}

func (s *evidenceStage) wantRow(id, state string) api.CheckRow {
	s.t.Helper()

	rows := s.checks().Rows

	i := slices.IndexFunc(rows, func(r api.CheckRow) bool { return r.ID == id })
	if i < 0 || rows[i].State != state {
		s.t.Fatalf("%s is not %s: %+v", id, state, rows)
	}

	return rows[i]
}

func (s *evidenceStage) report() api.ReviewReport {
	s.t.Helper()

	var got api.ReviewReport

	doJSONDecode(s.t, http.MethodGet, s.web+"/v1/projects/shop/specs/"+evidenceSpec+"/review-report", nil, nil, http.StatusOK, &got)

	return got
}

// pass is the owner's own result, given in the panel.
func (s *evidenceStage) pass(id string) {
	s.t.Helper()

	checks := s.checks()
	row := checks.Rows[slices.IndexFunc(checks.Rows, func(r api.CheckRow) bool { return r.ID == id })]

	body, err := json.Marshal(api.PassCheckRequest{
		Folder: checks.Folder, Fingerprint: checks.Fingerprint, Identity: row.Identity, Outcome: api.CheckConfirmed, Reason: "I read it from the street",
	})
	if err != nil {
		s.t.Fatal(err)
	}

	doJSONDecode(s.t, http.MethodPost, s.web+"/v1/projects/shop/specs/"+evidenceSpec+"/checks/"+id+"/pass",
		strings.NewReader(string(body)), loopbackHeaders(s.web), http.StatusOK, nil)
}

func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()

	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}

	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}

	return string(x) == string(y)
}
