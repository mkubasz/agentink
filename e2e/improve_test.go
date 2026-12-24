//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	improvedSpec = "SHP-22"
	twoCompanies = "claude_gemini"
)

// A spec is improved by one model and judged by another against what the owner
// decided before. The owner takes one change and turns one down: the file has the
// first alone, the hub keeps both, and the next run knows of the refusal.
//
//nolint:paralleltest // it sets PATH and HOME
func TestE2E_SpecImproved(t *testing.T) {
	s := newImproveStage(t)
	s.decide()

	settings := send[api.ImproveSettings](s, http.MethodPut, "/v1/improve/settings", api.SetImproveSettingsRequest{Strategy: twoCompanies}, http.StatusOK)
	if settings.Strategy != twoCompanies {
		t.Fatalf("the strategy: %+v", settings)
	}

	about := s.preview()
	if about.Cases != 3 || about.HeldBack != 2 || about.Calls != 3 || about.Problem != "" {
		t.Fatalf("three decisions are sent, SHP-21's two are kept from the judge: %+v", about)
	}

	run := s.improve()
	s.wantRun(run)

	// The proposals wait for the owner also in a hub that was started again.
	s.stop()
	s.serve()

	if again := send[api.ImproveRunResponse](s, http.MethodGet, "/v1/improve/runs/"+run.ID, nil, http.StatusOK).Run; !sameJSON(t, run, again) {
		t.Fatalf("after a restart:\n%+v\nbefore:\n%+v", again, run)
	}

	if got := send[api.ImproveSettings](s, http.MethodGet, "/v1/improve/settings", nil, http.StatusOK); got.Strategy != twoCompanies {
		t.Fatalf("the strategy after a restart: %q", got.Strategy)
	}

	s.decideAll(run)

	if about = s.preview(); about.Cases != 4 {
		t.Fatalf("the refusal is a decision for the next run: %+v", about)
	}
}

// wantRun checks what the owner is shown before they decide.
func (s *evidenceStage) wantRun(run api.ImproveRun) {
	s.t.Helper()

	if run.Writer.Company != "Anthropic" || run.Judge.Company != "Google" || run.Calls != 3 {
		s.t.Fatalf("who writes and who judges, in three calls: %+v", run)
	}

	if len(run.Proposals) != 3 || len(run.Dropped) != 1 {
		s.t.Fatalf("three proposals and one aimed at a decision: %+v, dropped %+v", run.Proposals, run.Dropped)
	}

	if !sameJSON(s.t, run.Before, api.ImproveScore{NotRespected: 2, NotApplying: 1, Of: 2}) ||
		!sameJSON(s.t, run.After, api.ImproveScore{Respected: 2, NotApplying: 1, Of: 2}) {
		s.t.Fatalf("0 of 2 before, 2 of 2 after: %+v, %+v", run.Before, run.After)
	}

	if s.text() != run.Text {
		s.t.Fatal("a run writes nothing by itself")
	}
}

// decideAll takes the first change and turns the second down. The third comes too
// late: somebody edited the plan by hand.
func (s *evidenceStage) decideAll(run api.ImproveRun) {
	s.t.Helper()

	s.decideOn(run, 1, "accept", nil, http.StatusOK)

	kettle := run.Proposals[0]
	want := strings.Replace(run.Text, kettle.OldText, kettle.NewText, 1)
	s.wantText(want, "the first change and one line in the log")

	s.decideOn(run, 2, "reject", api.RejectProposalRequest{Reason: "the street is enough"}, http.StatusOK)
	s.wantText(want, "a refusal changes nothing in the file")

	s.append("docs/specs/SHP-22-tea-by-the-window.md", "\n## Notes\nThe window sticks.\n")

	edited := s.text()
	s.decideOn(run, 3, "accept", nil, http.StatusConflict)

	if s.text() != edited {
		s.t.Fatal("a refused change was written")
	}
}

// newImproveStage is a shop whose hub finds stand-ins for the models' programs and
// nothing of the person's own.
func newImproveStage(t *testing.T) *evidenceStage {
	t.Helper()

	standIns, err := filepath.Abs(filepath.Join("testdata", "improve", "bin"))
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", standIns+":/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())

	for _, name := range []string{"claude", "pi"} {
		if got, err := exec.LookPath(name); err != nil || got != filepath.Join(standIns, name) {
			t.Fatalf("%s would be %q (%v), not the stand-in", name, got, err)
		}
	}

	return openShop(t, true, filepath.Join("testdata", "evidence"), filepath.Join("testdata", "improve", "shop"))
}

// decide asks what the shop's agents asked, and answers as the owner did: the
// letter in the file's name.
func (s *evidenceStage) decide() {
	s.t.Helper()

	files, err := filepath.Glob(filepath.Join("testdata", "improve", "decisions", "*.json"))
	if err != nil || len(files) == 0 {
		s.t.Fatalf("no decisions: %v", err)
	}

	for _, name := range files {
		path, err := filepath.Abs(name)
		if err != nil {
			s.t.Fatal(err)
		}

		var asked struct {
			QuestionID string `json:"question_id"`
		}
		if err := json.Unmarshal(s.ok("--json", "ask", path, "--project", "shop"), &asked); err != nil {
			s.t.Fatal(err)
		}

		letter := strings.TrimSuffix(name[strings.LastIndex(name, "-")+1:], ".json")
		send[any](s, http.MethodPost, "/v1/questions/"+asked.QuestionID+"/answer", map[string]any{
			"question_rev": 1, "words": letter,
			"fields": map[string]any{kindChoice: map[string]any{kindField: kindChoice, valueField: letter, confidenceField: 1, "confirmed": true}},
		}, http.StatusOK)
	}
}

func (s *evidenceStage) preview() api.ImprovePreview {
	s.t.Helper()

	query := url.Values{"kind": {api.ImproveSpec}, "project": {"shop"}, "spec_id": {improvedSpec}}

	return send[api.ImprovePreview](s, http.MethodGet, "/v1/improve/preview?"+query.Encode(), nil, http.StatusOK)
}

// improve starts a run and waits until the owner is asked.
func (s *evidenceStage) improve() api.ImproveRun {
	s.t.Helper()

	run := send[api.ImproveRunResponse](s, http.MethodPost, "/v1/improve/runs",
		api.StartImproveRequest{Kind: api.ImproveSpec, Project: "shop", SpecID: improvedSpec}, http.StatusAccepted).Run

	for run.State == api.ImproveRunning {
		time.Sleep(20 * time.Millisecond) // the whole test's limit ends this

		run = send[api.ImproveRunResponse](s, http.MethodGet, "/v1/improve/runs/"+run.ID, nil, http.StatusOK).Run
	}

	if run.State != api.ImproveWaiting {
		s.t.Fatalf("the run ended as %s: %s", run.State, run.Error)
	}

	return run
}

func (s *evidenceStage) decideOn(run api.ImproveRun, n int, how string, body any, status int) {
	s.t.Helper()

	send[any](s, http.MethodPost, "/v1/improve/runs/"+run.ID+"/proposals/"+strconv.Itoa(n)+"/"+how, body, status)
}

func (s *evidenceStage) text() string {
	s.t.Helper()

	raw, err := os.ReadFile(filepath.Join(s.repo, "docs", "specs", "SHP-22-tea-by-the-window.md"))
	if err != nil {
		s.t.Fatal(err)
	}

	return string(raw)
}

var lastLogLine = regexp.MustCompile(`- \d{4}-\d\d-\d\d \d\d:\d\d — [^\n]+\n$`)

// wantText wants the file to be this text and one more line at the end of its log.
func (s *evidenceStage) wantText(want, why string) {
	s.t.Helper()

	got := s.text()
	if line := lastLogLine.FindString(got); line == "" || strings.TrimSuffix(got, line) != want {
		s.t.Fatalf("%s:\n%s\nwant this and a line in the log:\n%s", why, got, want)
	}
}

// send asks the panel's listener as the owner's browser does.
func send[T any](s *evidenceStage, method, path string, body any, status int) T {
	s.t.Helper()

	raw := []byte("{}")

	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			s.t.Fatal(err)
		}
	}

	var got T

	doJSONDecode(s.t, method, s.web+path, strings.NewReader(string(raw)), map[string]string{e2eHeaderContentType: e2eJSONType}, status, &got)

	return got
}
