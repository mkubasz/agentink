package domain_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// history is what the hub heard about INK-7, a minute between two things.
type history struct {
	t      *testing.T
	checks *domain.Checks
	now    time.Time
	lines  []string
}

func newHistory(t *testing.T) *history {
	t.Helper()

	return &history{t: t, checks: domain.NewChecks(), now: time.Date(2026, 12, 24, 10, 0, 30, 0, time.UTC)}
}

func (h *history) apply(kind string, data any) {
	h.t.Helper()

	payload, err := json.Marshal(data)
	if err != nil {
		h.t.Fatal(err)
	}

	h.now = h.now.Add(time.Minute)

	if err := h.checks.Apply(eventlog.Envelope{ID: eventlog.NewID(h.now), Type: kind, At: h.now, Project: "shop", Data: payload}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *history) round(n int, findings ...api.ReviewFinding) time.Time {
	h.t.Helper()
	h.apply(domain.EventReviewRoundRecorded, domain.ReviewRoundRecordedData{
		SpecID: "INK-7", Round: n, Scope: api.ReviewFull, Model: "opus", Findings: findings,
	})

	return h.now
}

func (h *history) row(id, outcome string) {
	h.t.Helper()
	h.apply(domain.EventCheckRecorded, domain.CheckRecordedData{
		SpecID: "INK-7", Row: id, ResultID: eventlog.NewID(h.now), Outcome: outcome,
	})
}

// log writes a line into the spec, in the zone and to the minute flow.sh does.
func (h *history) log(line string) {
	h.now = h.now.Add(time.Minute)
	h.lines = append(h.lines, h.now.Local().Format("2006-01-02 15:04")+" — "+line)
}

func (h *history) report() api.ReviewReport { return h.checks.ReviewReport("shop", "INK-7", h.lines) }

func found(id, severity, outcome string) api.ReviewFinding {
	return api.ReviewFinding{ID: id, Severity: severity, Title: "about " + id, Outcome: outcome}
}

func TestReviewReport_CaughtAndMissed(t *testing.T) {
	t.Parallel()

	h := newHistory(t)
	h.row("G1", api.CheckFailed)
	h.log("gate red: G9")
	first := h.round(1,
		found("1", api.SeverityBlocks, api.FindingFixed), found("2", api.SeverityShould, api.FindingNotReal),
		found("3", api.SeverityShould, api.FindingOpen), found("4", api.SeverityNote, api.FindingSpecConflict))
	h.row("G2", api.CheckFailed)

	clean := h.round(2, found("1", api.SeverityNote, api.FindingOpen), found("2", api.SeverityShould, api.FindingAcceptedRisk),
		found("3", api.SeverityBlocks, api.FindingFollowUp))
	h.row("G5", api.CheckFailed)
	h.row("G5", api.CheckConfirmed)
	h.row("G5", api.CheckFailed)
	h.row("G4", api.CheckConfirmed)
	h.log("gate red: G5, G6")
	h.log("developer done: G7 passes")
	h.log("G8 reads otherwise")

	want := api.ReviewReport{
		Project: "shop", SpecID: "INK-7",
		Rounds: []api.ReviewRound{
			{Round: 1, Scope: api.ReviewFull, Model: "opus", At: first, Blocks: 1, Should: 2, Notes: 1},
			{Round: 2, Scope: api.ReviewFull, Model: "opus", At: clean, Blocks: 1, Should: 1, Notes: 1},
		},
		Blocks: 2, Should: 3, Notes: 2, Right: 3, Wrong: 2, Open: 2,
		CleanAt: &clean, Missed: []string{"G5", "G6"},
	}
	if got := h.report(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", got, want)
	}
}

// No round is not a round with nothing found, and rows that failed before any
// clean round were not missed by one.
func TestReviewReport_NothingToMeasureBy(t *testing.T) {
	t.Parallel()

	h := newHistory(t)
	h.row("G1", api.CheckFailed)

	if got := h.report(); len(got.Rounds) != 0 || got.CleanAt != nil || got.Missed != nil {
		t.Fatalf("with no round: %+v", got)
	}

	h.round(1, found("1", api.SeverityShould, api.FindingOpen))
	h.row("G1", api.CheckFailed)

	if got := h.report(); len(got.Rounds) != 1 || got.CleanAt != nil || got.Missed != nil {
		t.Fatalf("with a round left open: %+v", got)
	}
}

// A round sent again replaces the earlier one; it counts as clean from the first
// time nothing in it was open.
func TestReviewReport_RoundSentAgain(t *testing.T) {
	t.Parallel()

	h := newHistory(t)
	h.round(2, found("1", api.SeverityShould, api.FindingOpen))
	h.round(1, found("1", api.SeverityNote, api.FindingFixed), found("2", api.SeverityBlocks, api.FindingOpen))
	h.row("G1", api.CheckFailed)
	clean := h.round(2, found("1", api.SeverityShould, api.FindingFixed), found("2", api.SeverityNote, api.FindingOpen))
	h.row("G2", api.CheckFailed)
	h.round(2, found("1", api.SeverityShould, api.FindingFixed), found("2", api.SeverityNote, api.FindingFixed))

	got := h.report()
	if len(got.Rounds) != 2 || got.Rounds[0].Round != 1 || got.Blocks != 1 || got.Should != 1 || got.Notes != 2 || got.Right != 3 || got.Open != 1 {
		t.Fatalf("report: %+v", got)
	}

	if got.CleanAt == nil || !got.CleanAt.Equal(clean) || !reflect.DeepEqual(got.Missed, []string{"G2"}) {
		t.Fatalf("clean at %v, missed %v; want %v, G2", got.CleanAt, got.Missed, clean)
	}

	h.round(2, found("1", api.SeverityShould, api.FindingOpen))

	if got := h.report(); got.CleanAt != nil {
		t.Fatalf("opened again and still clean: %+v", got)
	}
}

func TestReviewReport_RedRowsOfTheLog(t *testing.T) {
	t.Parallel()

	for line, want := range map[string][]string{
		"gate red: G5":              {"G5"},
		"gate red: G5, G6 and G10.": {"G5", "G6", "G10"},
		"gate red: G5 G6":           {"G5", "G6"},
		"gate red: gate, S-2 — timed out twice, G9 is fine": {"gate", "S-2"},
		"gate red: the hub did not start":                   nil,
		"the last gate red: G5 is closed":                   nil,
	} {
		h := newHistory(t)
		h.round(1)
		h.log(line)

		if got := h.report().Missed; !reflect.DeepEqual(got, want) {
			t.Errorf("%q: missed %v, want %v", line, got, want)
		}
	}

	h := newHistory(t)
	h.round(1)
	h.lines = []string{"gate red: G5", "yesterday — gate red: G6"}

	if got := h.report().Missed; got != nil {
		t.Errorf("lines with no time: missed %v", got)
	}
}

// The first clean round counts, by the clock and not by its number, and a row
// that went red in that very minute came out after it.
func TestReviewReport_FirstCleanRound(t *testing.T) {
	t.Parallel()

	h := newHistory(t)
	first := h.round(1, found("1", api.SeverityShould, api.FindingOpen))
	clean := h.round(2)
	h.lines = append(h.lines, clean.Local().Format("2006-01-02 15:04")+" — gate red: G3")
	h.round(1, found("1", api.SeverityShould, api.FindingFixed))
	h.round(3)

	got := h.report()
	if got.CleanAt == nil || !got.CleanAt.Equal(clean) || !reflect.DeepEqual(got.Missed, []string{"G3"}) {
		t.Fatalf("clean at %v, want %v: %+v", got.CleanAt, clean, got)
	}

	if !got.Rounds[0].At.Equal(first) {
		t.Fatalf("round 1 was made at %v, not when it was filled in: %v", first, got.Rounds[0].At)
	}
}
