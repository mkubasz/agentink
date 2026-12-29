package domain

import (
	"cmp"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// EventReviewRoundRecorded is one review round of a spec's code, or a newer word on it.
const EventReviewRoundRecorded = "ReviewRoundRecorded"

// logTime is how flow.sh and the hub stamp a line of a spec's log, in local time.
const logTime = "2006-01-02 15:04"

// ReviewRoundRecordedData is the payload of ReviewRoundRecorded.
type ReviewRoundRecordedData struct {
	SpecID   string              `json:"spec_id"`
	Round    int                 `json:"round"`
	Scope    string              `json:"scope"`
	Model    string              `json:"model"`
	Findings []api.ReviewFinding `json:"findings"`
}

// reviewRound is the newest word on a round.
type reviewRound struct {
	ReviewRoundRecordedData

	at    time.Time // when it was first handed over
	clean time.Time // since when it leaves nothing open; zero while it does
}

// aRow is a gate row's id as a log line names it.
var aRow = regexp.MustCompile(`^(?:gate|[A-Za-z][\w.-]*\d[\w.-]*)$`)

func (r *specRecord) review(data ReviewRoundRecordedData, at time.Time) {
	next := reviewRound{ReviewRoundRecordedData: data, at: at}
	if !slices.ContainsFunc(data.Findings, holdsUp) {
		next.clean = at
	}

	i, sent := slices.BinarySearchFunc(r.rounds, data.Round, func(have reviewRound, n int) int { return cmp.Compare(have.Round, n) })
	if !sent {
		r.rounds = slices.Insert(r.rounds, i, next)

		return
	}

	next.at = r.rounds[i].at

	if !next.clean.IsZero() && !r.rounds[i].clean.IsZero() {
		next.clean = r.rounds[i].clean
	}

	r.rounds[i] = next
}

// holdsUp reports whether a finding keeps its round from being clean.
func holdsUp(f api.ReviewFinding) bool {
	return f.Outcome == api.FindingOpen && f.Severity != api.SeverityNote
}

// HasRound reports whether the round is already known with the same words.
func (c *Checks) HasRound(project string, data ReviewRoundRecordedData) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	rec := c.specs[checksKey(project, data.SpecID)]

	return rec != nil && slices.ContainsFunc(rec.rounds, func(have reviewRound) bool {
		return reflect.DeepEqual(have.ReviewRoundRecordedData, data)
	})
}

// ReviewReport says what the reviews of a spec's code found, how much of it was
// right, and what failed after a round that found it good. log are the lines of
// the spec's own log: a move made in a worktree leaves its red gate only there.
func (c *Checks) ReviewReport(project, specID string, log []string) api.ReviewReport {
	c.mu.RLock()
	defer c.mu.RUnlock()

	out := api.ReviewReport{Project: project, SpecID: specID, Rounds: []api.ReviewRound{}}

	rec := c.specs[checksKey(project, specID)]
	if rec == nil {
		return out
	}

	for _, r := range rec.rounds {
		n := map[string]int{} // by severity and by outcome
		for _, f := range r.Findings {
			n[f.Severity]++
			n[f.Outcome]++
		}

		out.Rounds = append(out.Rounds, api.ReviewRound{
			Round: r.Round, Scope: r.Scope, Model: r.Model, At: r.at,
			Blocks: n[api.SeverityBlocks], Should: n[api.SeverityShould], Notes: n[api.SeverityNote],
		})
		out.Blocks += n[api.SeverityBlocks]
		out.Should += n[api.SeverityShould]
		out.Notes += n[api.SeverityNote]
		out.Right += n[api.FindingFixed] + n[api.FindingAcceptedRisk] + n[api.FindingFollowUp]
		out.Wrong += n[api.FindingNotReal] + n[api.FindingSpecConflict]
		out.Open += n[api.FindingOpen]

		if !r.clean.IsZero() && (out.CleanAt == nil || r.clean.Before(*out.CleanAt)) {
			out.CleanAt = &r.clean
		}
	}

	if out.CleanAt != nil {
		out.Missed = rec.redAfter(*out.CleanAt, log)
	}

	return out
}

// redAfter are the rows that failed after a moment, each once, in the order they did.
func (r *specRecord) redAfter(moment time.Time, log []string) []string {
	var red []string

	add := func(row string) {
		if !slices.Contains(red, row) {
			red = append(red, row)
		}
	}

	for _, res := range r.results {
		if res.Outcome == api.CheckFailed && res.at.After(moment) {
			add(res.Row)
		}
	}

	for _, line := range log {
		stamp, words, _ := strings.Cut(line, " — ")

		// The log keeps minutes, so the minute of the round itself counts.
		at, err := time.ParseInLocation(logTime, stamp, time.Local) //nolint:gosmopolitan // the log is written in local time
		if err != nil || at.Before(moment.Truncate(time.Minute)) {
			continue
		}

		for _, row := range redRows(words) {
			add(row)
		}
	}

	return red
}

// redRows are the rows a log line of a red gate names: the ids in front, not
// the words after them.
func redRows(words string) []string {
	named, red := strings.CutPrefix(words, "gate red: ")
	if !red {
		return nil
	}

	var rows []string

	for word := range strings.FieldsSeq(named) {
		id := strings.TrimRight(word, ",.;")
		if id == "and" {
			continue
		}

		if !aRow.MatchString(id) {
			break
		}

		rows = append(rows, id)
	}

	return rows
}
