package domain_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const testProject = "shop"

const (
	qID = "01JBQ4P9V7G3ZK8XW2M5N6C7D8"
	pID = "01JBQ4PB2D6G0J3K4M5N6P7Q8R"
)

func asked(t *testing.T, at time.Time) eventlog.Envelope {
	t.Helper()

	data, err := json.Marshal(domain.Asked{
		Question:    json.RawMessage(`{"kind":"decision","title":"Which printer?","critical":false,"options":[{"key":"A","label":"a"},{"key":"B","label":"b"}]}`),
		ContentHash: "abc",
	})
	if err != nil {
		t.Fatal(err)
	}

	return eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventAsked, At: at, Project: testProject, Subject: "question/" + qID, Rev: 1, Data: data}
}

// confirmedExample is the confirmed answer from the contracts' examples, so
// the projection is tested against the real document shape.
func confirmedExample(t *testing.T, at time.Time) eventlog.Envelope {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "examples", "answer", "confirmed.json"))
	if err != nil {
		t.Fatal(err)
	}

	if err := contracts.Validate(contracts.Answer, data); err != nil {
		t.Fatal(err)
	}

	return eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventConfirmed, At: at, Project: testProject, Subject: "question/" + qID, Rev: 1, Data: data}
}

func TestQuestions_PendingThenConfirmed(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	qs := domain.NewQuestions()

	if _, ok := qs.Get(qID); ok {
		t.Fatal("unknown id must not be found")
	}

	if err := qs.Apply(asked(t, at)); err != nil {
		t.Fatal(err)
	}

	q, ok := qs.Get(qID)
	if !ok || q.Status != domain.StatusAsked || q.Words != "" || q.Answer != nil {
		t.Fatalf("after asked: %+v", q)
	}

	if err := qs.Apply(eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventPublished, At: at, Project: testProject, Subject: "page/" + pID, Rev: 1}); err != nil {
		t.Fatal(err)
	}

	if err := qs.Apply(confirmedExample(t, at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}

	assertConfirmed(t, qs)
}

func assertConfirmed(t *testing.T, qs *domain.Questions) {
	t.Helper()

	q, _ := qs.Get(qID)
	if q.Status != domain.StatusConfirmed || q.Words != "A, tylko przy kasie" || q.ConfirmedAt == nil || len(q.Answer) == 0 {
		t.Fatalf("after confirmed: %+v", q)
	}

	if !q.ConfirmedAt.Equal(time.Date(2026, 11, 1, 9, 41, 0, 0, time.UTC)) {
		t.Fatalf("confirmed_at from the answer document, got %s", q.ConfirmedAt)
	}

	at := time.Now()
	if err := qs.Apply(eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventDelivered, At: at, Project: testProject, Subject: "question/" + qID, Rev: 1}); err != nil {
		t.Fatal(err)
	}

	if q, _ = qs.Get(qID); q.Status != domain.StatusDelivered || q.Words == "" {
		t.Fatalf("delivered keeps the answer: %+v", q)
	}
}

func TestQuestions_ConfirmedForUnknownQuestionIsAnError(t *testing.T) {
	t.Parallel()

	qs := domain.NewQuestions()
	if err := qs.Apply(confirmedExample(t, time.Now())); err == nil {
		t.Fatal("expected an error")
	}
}

func TestQuestions_PreservesQuestionRevContextAndDerivedSpecID(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	rawQ := json.RawMessage(`{"kind":"decision","title":"Bind port?","body":"Pick default port","spec":{"path":"docs/specs/INK-3-browser-hub.md","anchor":"Q4"},"area":"security","tags":["browser","loopback"],"options":[{"key":"A","label":"8090"},{"key":"B","label":"8081"}]}`)

	data, err := json.Marshal(domain.Asked{Question: rawQ, ContentHash: "h1"})
	if err != nil {
		t.Fatal(err)
	}

	env := eventlog.Envelope{ID: eventlog.NewID(at), Type: domain.EventAsked, At: at, Project: testProject, Subject: "question/" + qID, Rev: 2, Data: data}

	qs := domain.NewQuestions()
	if err := qs.Apply(env); err != nil {
		t.Fatal(err)
	}

	q, ok := qs.Get(qID)
	if !ok {
		t.Fatal("question missing")
	}

	if q.Rev != 2 || q.SpecID != "INK-3" || q.Area != "security" || len(q.Tags) != 2 || len(q.Question) == 0 {
		t.Fatalf("question missing rich fields: %+v", q)
	}
}

func TestInbox_OpenCountsOnlyPreConfirmedQuestions(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	in := domain.NewInbox()

	if err := in.Apply(asked(t, at)); err != nil {
		t.Fatal(err)
	}

	if in.Open() != 1 {
		t.Fatalf("open before confirm = %d, want 1", in.Open())
	}

	if err := in.Apply(confirmedExample(t, at.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}

	if in.Open() != 0 {
		t.Fatalf("open after confirm = %d, want 0", in.Open())
	}
}

func TestDeriveSpecID_WidenedPrefixPreservesShortAndRejectsPlainWords(t *testing.T) {
	t.Parallel()

	cases := []struct {
		explicit string
		specPath string
		want     string
	}{
		{"", "docs/specs/INK-3-browser-hub.md", "INK-3"},
		{"", "docs/specs/RESEARCH-1-notes.md", "RESEARCH-1"},
		{"", "docs/specs/bug-12-fix.md", "bug-12"},
		{"v2.1-ops", "docs/specs/anything.md", "v2.1-ops"},
		{"", "docs/specs/README.md", ""},
	}

	for _, tc := range cases {
		if got := domain.DeriveSpecID(tc.explicit, tc.specPath); got != tc.want {
			t.Errorf("DeriveSpecID(%q, %q) = %q, want %q", tc.explicit, tc.specPath, got, tc.want)
		}
	}
}

func TestQuestions_WithdrawnIsTerminal(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	qs := domain.NewQuestions()
	in := domain.NewInbox()
	late := eventlog.Envelope{ID: eventlog.NewID(at.Add(2 * time.Minute)), Type: domain.EventReceived, At: at.Add(2 * time.Minute), Project: testProject, Subject: "question/" + qID, Rev: 1}

	for _, e := range []eventlog.Envelope{
		asked(t, at),
		{ID: eventlog.NewID(at.Add(time.Minute)), Type: domain.EventWithdrawn, At: at.Add(time.Minute), Project: testProject, Subject: "question/" + qID, Rev: 1, Data: json.RawMessage(`{"actor":"owner"}`)},
		late,
	} {
		if err := qs.Apply(e); err != nil {
			t.Fatal(err)
		}

		if err := in.Apply(e); err != nil {
			t.Fatal(err)
		}
	}

	q, ok := qs.Get(qID)
	if !ok || q.Status != domain.StatusWithdrawn {
		t.Fatalf("status = %q, want withdrawn (late ink must not revive it)", q.Status)
	}

	if rows := qs.Rows(domain.InboxFilter{Status: "pending"}, nil); len(rows) != 0 {
		t.Fatalf("pending rows = %d, want 0", len(rows))
	}

	if in.Open() != 0 || len(in.Rows("")) != 0 {
		t.Fatal("inbox must drop a withdrawn question")
	}
}

func TestQuestions_DeliveryFailedOnlyOnConfirmedAndClearedOnDelivered(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	qs := domain.NewQuestions()
	in := domain.NewInbox()

	applyBoth := func(e eventlog.Envelope) {
		t.Helper()

		if err := qs.Apply(e); err != nil {
			t.Fatal(err)
		}

		if err := in.Apply(e); err != nil {
			t.Fatal(err)
		}
	}

	failEnv := func(ts time.Time, reason string) eventlog.Envelope {
		return eventlog.Envelope{
			ID: eventlog.NewID(ts), Type: domain.EventDeliveryFailed, At: ts,
			Project: testProject, Subject: "question/" + qID, Rev: 1,
			Data: json.RawMessage(`{"orchestrator":"rex","question_id":"` + qID + `","reason":"` + reason + `"}`),
		}
	}

	// 1. Pending question must IGNORE DeliveryFailed.
	applyBoth(asked(t, at))
	applyBoth(failEnv(at.Add(time.Second), "premature"))

	if q, _ := qs.Get(qID); q.DeliveryError != "" || q.DeliveryFailedAt != nil || q.Status != domain.StatusAsked {
		t.Fatalf("pending question polluted by DeliveryFailed: %+v", q)
	}

	// 2. Confirmed question records DeliveryError + DeliveryFailedAt without entering Open/pending.
	applyBoth(confirmedExample(t, at.Add(time.Minute)))
	applyBoth(failEnv(at.Add(2*time.Minute), "rex block not found"))

	assertConfirmedDeliveryFailure(t, qs, in, "rex block not found")

	// 3. AnswerDelivered clears DeliveryError and DeliveryFailedAt.
	applyBoth(eventlog.Envelope{
		ID: eventlog.NewID(at.Add(3 * time.Minute)), Type: domain.EventDelivered, At: at.Add(3 * time.Minute),
		Project: testProject, Subject: "question/" + qID, Rev: 1,
	})
	assertDeliveredClearedError(t, qs, "after AnswerDelivered")

	// 4. Late DeliveryFailed after delivered MUST be ignored.
	applyBoth(failEnv(at.Add(4*time.Minute), "late failure"))
	assertDeliveredClearedError(t, qs, "after late DeliveryFailed")
}

func assertConfirmedDeliveryFailure(t *testing.T, qs *domain.Questions, in *domain.Inbox, wantErr string) {
	t.Helper()

	q, _ := qs.Get(qID)
	if q.Status != domain.StatusConfirmed || q.DeliveryError != wantErr || q.DeliveryFailedAt == nil {
		t.Fatalf("confirmed question missing DeliveryFailed fields: %+v", q)
	}

	if in.Open() != 0 {
		t.Fatalf("DeliveryFailed inflated Inbox.Open() to %d, want 0", in.Open())
	}

	if pending := qs.Rows(domain.InboxFilter{Status: "pending"}, nil); len(pending) != 0 {
		t.Fatalf("DeliveryFailed moved question into pending: %+v", pending)
	}

	answered := qs.Rows(domain.InboxFilter{Status: "answered"}, nil)
	if len(answered) != 1 || answered[0].DeliveryError != wantErr || answered[0].DeliveryFailedAt == nil {
		t.Fatalf("answered row missing DeliveryError: %+v", answered)
	}
}

func assertDeliveredClearedError(t *testing.T, qs *domain.Questions, label string) {
	t.Helper()

	q, _ := qs.Get(qID)
	if q.Status != domain.StatusDelivered || q.DeliveryError != "" || q.DeliveryFailedAt != nil {
		t.Fatalf("%s: unexpected delivery error state: %+v", label, q)
	}
}
