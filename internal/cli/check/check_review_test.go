package check_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func reviewReport(t *testing.T, r result) api.ReviewReport {
	t.Helper()

	var got api.ReviewReport
	if err := json.Unmarshal([]byte(r.stdout), &got); r.code != clikit.ExitOK || err != nil {
		t.Fatalf("check review: %+v, %v", r, err)
	}

	return got
}

func wantRounds(t *testing.T, got, want api.ReviewReport, scopes ...string) {
	t.Helper()

	var have []string
	for _, r := range got.Rounds {
		have = append(have, r.Scope)
	}

	if !slices.Equal(have, scopes) || got.Should != want.Should || got.Right != want.Right || got.Open != want.Open {
		t.Fatalf("got %+v, want %v with %+v", got, scopes, want)
	}
}

// The agent hands over what each round said, and may fill in later what became of it.
func TestCheckReview_HandsRoundsOver(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)

	hand := func(round, text string) result {
		writeAt(t, repo, "round.json", text)

		return runCLI(socket, nil, repo, "check", "review", "INK-7", "--round", round, "--findings", "round.json", "--json")
	}

	const open = `{"scope":"full","model":"opus","findings":[{"id":"1","severity":"should","title":"the door","where":"app.txt:1","outcome":"open"}]}`

	got := reviewReport(t, hand("1", open))
	wantRounds(t, got, api.ReviewReport{Should: 1, Open: 1}, api.ReviewFull)

	if got.CleanAt != nil {
		t.Fatalf("a finding is still open: %+v", got)
	}

	got = reviewReport(t, hand("1", strings.Replace(open, `"open"`, `"fixed"`, 1)))
	wantRounds(t, got, api.ReviewReport{Should: 1, Right: 1}, api.ReviewFull)

	if got.CleanAt == nil {
		t.Fatalf("nothing is open any more: %+v", got)
	}

	got = reviewReport(t, hand("2", `{"scope":"delta","model":"opus","findings":[]}`))
	wantRounds(t, got, api.ReviewReport{Should: 1, Right: 1}, api.ReviewFull, api.ReviewDelta)

	writeAt(t, repo, checkCode, "closed\n")
	runCLI(socket, nil, repo, "check", clikit.SubRun, "INK-7", "G1")

	if r := runCLI(socket, nil, repo, "check", "review", "INK-7", "--round", "2", "--findings", filepath.Join(repo, "round.json")); r.code != clikit.ExitOK ||
		!strings.Contains(r.stdout, "failed after a clean round: G1") || !strings.Contains(r.stdout, "round 2 delta 0 blocks, 0 should, 0 notes") {
		t.Fatalf("in words: %+v", r)
	}
}

func TestCheckReview_RefusesWhatItCannotCount(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	repo := checkRepo(t, socket)
	finding := func(severity, outcome string) string {
		return `{"id":"1","severity":"` + severity + `","title":"t","outcome":"` + outcome + `"}`
	}
	round := func(findings string) string { return `{"scope":"full","model":"opus","findings":[` + findings + `]}` }

	for want, text := range map[string]string{
		"is neither full nor delta":   `{"scope":"all","model":"opus","findings":[]}`,
		"model names who reviewed":    `{"scope":"full","findings":[]}`,
		"findings is missing":         `{"scope":"full","model":"opus"}`,
		`unknown field "finding"`:     `{"scope":"full","model":"opus","finding":[]}`,
		"more than one round":         round("") + round(""),
		"it is one of blocks":         round(finding("must", api.FindingOpen)),
		"it is one of fixed":          round(finding(api.SeverityNote, "done")),
		"finding 1 is there twice":    round(finding(api.SeverityNote, api.FindingOpen) + "," + finding(api.SeverityNote, api.FindingOpen)),
		"finding 1 needs an id":       round(`{"id":"1","severity":"note","outcome":"open"}`),
		"201 findings, and at most 2": round(strings.Repeat("{},", 200) + "{}"),
	} {
		writeAt(t, repo, "round.json", text)

		if r := runCLI(socket, nil, repo, "check", "review", "INK-7", "--round", "1", "--findings", "round.json"); r.code != clikit.ExitError || !strings.Contains(r.stderr, want) {
			t.Errorf("want %q, got %+v", want, r)
		}
	}

	writeAt(t, repo, "round.json", round(""))

	if r := runCLI(socket, nil, repo, "check", "review", "INK-7", "--findings", "round.json"); r.code != clikit.ExitUsage {
		t.Errorf("no round: %+v", r)
	}

	if r := runCLI(socket, nil, repo, "check", "review", "INK-8", "--round", "1", "--findings", "round.json"); r.code != clikit.ExitError {
		t.Errorf("no such spec: %+v", r)
	}
}
