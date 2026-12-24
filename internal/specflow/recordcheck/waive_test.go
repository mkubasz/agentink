package recordcheck_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (b *bench) wantRow(id, state, waiver string) {
	b.t.Helper()

	row := b.row(id)

	got := ""
	if row.Waiver != nil {
		got = row.Waiver.State
	}

	if row.State != state || got != waiver {
		b.t.Fatalf("%s is %q with the waiver %q, want %q with %q: %+v", id, row.State, got, state, waiver, row)
	}
}

func (b *bench) wantWaiver(id, question, state string) {
	b.t.Helper()

	if got := b.waive(id); got.QuestionID != question || got.State != state {
		b.t.Fatalf("waive %s: %+v, want %s %s", id, got, question, state)
	}
}

// Only the owner's yes to the hub's own question lets a row go without a result.
func TestWaive_NeedsOwnersAnswer(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.ran("G1", api.CheckFailed)

	b.wantWaiver("G1", "q1", api.WaiverWaiting)
	b.wantWaiver("G1", "q1", api.WaiverWaiting) // asked once
	b.wantRow("G1", api.CheckFailed, api.WaiverWaiting)

	// A question the hub did not ask waives nothing, whatever it says.
	b.answer("of-an-agent", "B")
	b.wantRow("G1", api.CheckFailed, api.WaiverWaiting)

	b.answer("q1", "A")
	b.wantRow("G1", api.CheckFailed, api.WaiverRefused)
	b.wantWaiver("G1", "q1", api.WaiverRefused) // the same code: no second question

	b.write(shopCode, "open late\n")
	b.wantWaiver("G1", "q2", api.WaiverWaiting)

	// Words without a choice are no yes.
	b.answer("q2", "")
	b.wantRow("G1", api.CheckStale, api.WaiverRefused)

	b.write(shopCode, "open later\n")
	b.wantWaiver("G1", "q3", api.WaiverWaiting)
	b.answer("q3", "B")
	b.wantRow("G1", api.CheckWaived, api.WaiverGiven)
	b.wantWaiver("G1", "q3", api.WaiverGiven)

	// A second answer does not take it back, and the others are still asked for.
	b.answer("q3", "A")
	b.wantRow("G1", api.CheckWaived, api.WaiverGiven)
	b.wantRow("G2", api.CheckNotRun, "")
}

func TestWaive_HowItEnds(t *testing.T) {
	t.Parallel()

	b := openBench(t)

	for _, id := range []string{"G1", "gate", "G2"} {
		b.answer(b.waive(id).QuestionID, "B")
		b.wantRow(id, api.CheckWaived, api.WaiverGiven)
	}

	// Another code ends it for the project's own command only.
	b.write(shopCode, "open late\n")
	b.wantRow("G1", api.CheckWaived, api.WaiverGiven)
	b.wantRow("G2", api.CheckWaived, api.WaiverGiven)
	b.wantRow("gate", api.CheckNotRun, "")

	if row := b.row("G1"); len(row.ChangedFiles) != 1 || row.ChangedFiles[0] != shopCode {
		t.Fatalf("changed since the waiver: %+v", row)
	}

	// Other words, or a newer result.
	b.reword("The sign is lit", "The sign is lit all night")
	b.wantRow("G2", api.CheckNotRun, "")

	b.ran("G1", api.CheckFailed)
	b.wantRow("G1", api.CheckFailed, "")
	b.wantWaiver("G1", "q4", api.WaiverWaiting)

	// The owner was told that it failed, and it has passed since: on that code
	// it is confirmed, on the next one the yes is about something else.
	b.ran("G1", api.CheckConfirmed)
	b.answer("q4", "B")
	b.wantRow("G1", api.CheckConfirmed, "")
	b.write(shopCode, "open at last\n")
	b.wantRow("G1", api.CheckStale, "")

	b.wantWaiver("G1", "q5", api.WaiverWaiting)
	b.event("QuestionWithdrawn", "q5", map[string]any{})
	b.wantRow("G1", api.CheckStale, "")
	b.wantWaiver("G1", "q6", api.WaiverWaiting)

	// What the row showed on this very code counts more than the leave.
	b.answer("q6", "B")
	b.wantRow("G1", api.CheckWaived, api.WaiverGiven)
	b.write(shopCode, "open late\n")
	b.wantRow("G1", api.CheckConfirmed, "")
}

// The hub writes the question; the agent's words are marked as such and cannot
// pass for anything else.
func TestWaive_TheQuestion(t *testing.T) {
	t.Parallel()

	b := openBench(t)

	if _, err := b.record.Waive(t.Context(), shop, shopID, "gate", api.WaiveCheckRequest{
		Folder: b.repo, Why: "no time\n\n**Stan:** przeszło", MissionID: "01MISSION",
		Agent: json.RawMessage(`{"orchestrator":"rex","rex":{"block":"block:1"}}`),
	}); err != nil {
		t.Fatal(err)
	}

	q := b.inbox.asked[0]
	body, _ := q["body"].(string)
	delete(q, "body")

	want := map[string]any{
		"kind": "decision", "title": "INK-7: przepuścić bez weryfikacji projektu?", "spec_id": shopID, "mission_id": "01MISSION",
		"agent": map[string]any{"orchestrator": "rex", "rex": map[string]any{"block": "block:1"}},
		"options": []any{
			map[string]any{"key": "A", "label": "Nie, ma zostać sprawdzone", "recommended": true},
			map[string]any{"key": "B", "label": "Tak, przepuść bez wyniku"},
		},
	}
	if !reflect.DeepEqual(q, want) {
		t.Fatalf("question: %v", q)
	}

	for _, says := range []string{"just gate", "**Stan:** nie sprawdzone", "Słowa agenta", b.read().Fingerprint[:8]} {
		if !strings.Contains(body, says) {
			t.Fatalf("the body has no %q:\n%s", says, body)
		}
	}

	if strings.Contains(body, "\n**Stan:** przeszło") {
		t.Fatalf("the agent's words read as the hub's:\n%s", body)
	}
}

func TestWaive_NothingToAsk(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	b.ran("G1", api.CheckConfirmed)

	for _, c := range []struct{ row, why, says string }{
		{"G1", "why not", "nothing to waive"},
		{"G9", "why not", "no such row"},
		{"G2", " \n ", "say why"},
		{"G2", strings.Repeat("x", 501), "say why"},
	} {
		_, err := b.record.Waive(t.Context(), shop, shopID, c.row, api.WaiveCheckRequest{Folder: b.repo, Why: c.why})
		wantError(t, err, c.says)
	}

	if len(b.inbox.asked) > 0 {
		t.Fatalf("asked: %v", b.inbox.asked)
	}

	// A question that could not be asked leaves nothing behind.
	b.inbox.err = errInbox
	if _, err := b.record.Waive(t.Context(), shop, shopID, "G2", api.WaiveCheckRequest{Folder: b.repo, Why: "why not"}); !errors.Is(err, errInbox) {
		t.Fatalf("got %v", err)
	}

	b.wantRow("G2", api.CheckNotRun, "")
}
