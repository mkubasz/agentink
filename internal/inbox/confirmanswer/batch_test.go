package confirmanswer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	batchQ1 = "01JBQ4P9V7G3ZK8XW2M5N6C7D1"
	batchQ2 = "01JBQ4P9V7G3ZK8XW2M5N6C7D2"
	batchQ3 = "01JBQ4P9V7G3ZK8XW2M5N6C7D3"
	batchQ4 = "01JBQ4P9V7G3ZK8XW2M5N6C7D4"
)

func seedQuestion(t *testing.T, qs *domain.Questions, project, id string, rev int, critical bool, roundID string) {
	t.Helper()

	qDoc, err := json.Marshal(map[string]any{
		"kind":     "decision",
		"title":    "Question " + id,
		"critical": critical,
		"round_id": roundID,
		"options": []map[string]any{
			{"key": "A", "label": "Alpha"},
			{"key": "B", "label": "Beta"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	askedData, _ := json.Marshal(domain.Asked{Question: qDoc, ContentHash: "h1"})
	at := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)

	if err := qs.Apply(eventlog.Envelope{
		ID: eventlog.NewID(at), Type: domain.EventAsked, At: at, Project: project,
		Subject: "question/" + id, Rev: rev, Data: askedData,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmBatch_StrictPrecedenceAtomicityAndMidBatchIOError(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	b := bus.New(store, slog.New(slog.DiscardHandler))
	qs := domain.NewQuestions()

	b.Subscribe("inbox.questions", func(_ context.Context, e eventlog.Envelope) error { return qs.Apply(e) })

	var emitted []eventlog.Envelope

	b.Subscribe("capture", func(_ context.Context, e eventlog.Envelope) error {
		emitted = append(emitted, e)

		return nil
	})

	seedQuestion(t, qs, "proj-a", batchQ1, 1, false, "r1")
	seedQuestion(t, qs, "proj-a", batchQ2, 2, true, "r1")
	seedQuestion(t, qs, "proj-b", batchQ3, 1, false, "r1")

	h := confirmanswer.New(b, qs, func() time.Time { return time.Date(2026, 12, 15, 19, 10, 0, 0, time.UTC) })
	post := func(req api.ConfirmBatchRequest) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		h.HandleBatch(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/confirm-batch", bytes.NewReader(raw)))

		return rec
	}

	assertBatchValidationPrecedence(t, post, &emitted)
	assertBatchConflictAndCommit(t, post, qs, &emitted)
}

func assertBatchValidationPrecedence(
	t *testing.T,
	post func(api.ConfirmBatchRequest) *httptest.ResponseRecorder,
	emitted *[]eventlog.Envelope,
) {
	t.Helper()

	// 1. Structural 400: empty, duplicate, malformed ULID, rev < 1 (wins over unknown ID & stale rev).
	if rec := post(api.ConfirmBatchRequest{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty batch = %d, want 400", rec.Code)
	}

	if rec := post(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
	}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate id = %d, want 400", rec.Code)
	}

	if rec := post(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: "not-a-ulid", QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ4, QuestionRev: 1, Words: "A"},
	}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed ULID should beat 404: got %d, want 400", rec.Code)
	}

	// 2. Existence 404 (beats domain/conflict errors, zero events).
	if rec := post(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ2, QuestionRev: 1, Words: ""},
		{QuestionID: batchQ4, QuestionRev: 1, Words: "A"},
	}}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id should beat domain/conflict: got %d, want 404", rec.Code)
	}

	// 3. Domain 400: mixed-project & missing critical stamp (beats stale rev 409, zero events!).
	if rec := post(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ3, QuestionRev: 1, Words: "A"},
	}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("mixed project = %d, want 400", rec.Code)
	}

	if rec := post(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ2, QuestionRev: 1, Words: "A"}, // missing stamp AND stale rev -> 400, 0 events!
	}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing critical stamp should beat stale rev: got %d, want 400", rec.Code)
	}

	if len(*emitted) != 0 {
		t.Fatalf("expected 0 emitted events through steps 1-3, got %d", len(*emitted))
	}
}

func assertBatchConflictAndCommit(
	t *testing.T,
	post func(api.ConfirmBatchRequest) *httptest.ResponseRecorder,
	qs *domain.Questions,
	emitted *[]eventlog.Envelope,
) {
	t.Helper()

	// 4. Conflict 409: stale rev on Q2 -> emits AnswerRejected for Q2 ONLY, 0 AnswerConfirmed for Q1/Q2!
	stampFields := map[string]api.AnswerField{"stamp": {Kind: "stamp", Value: true, Confidence: 1, Confirmed: true}}
	if rec := post(api.ConfirmBatchRequest{RoundID: "r1", Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ2, QuestionRev: 1, Words: "A", Fields: stampFields},
	}}); rec.Code != http.StatusConflict {
		t.Fatalf("stale rev conflict = %d, want 409", rec.Code)
	}

	if len(*emitted) != 1 || (*emitted)[0].Type != domain.EventRejected || (*emitted)[0].Subject != "question/"+batchQ2 {
		t.Fatalf("expected 1 AnswerRejected for Q2 only, got %+v", *emitted)
	}

	if q1, _ := qs.Get(batchQ1); q1.Status != domain.StatusAsked {
		t.Fatalf("Q1 must stay pending after atomic conflict, got %s", q1.Status)
	}

	// 5. Valid atomic commit -> 200 OK, 2 x AnswerConfirmed + 1 x AnswerBatchConfirmed.
	*emitted = nil

	rec := post(api.ConfirmBatchRequest{RoundID: "r1", Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ2, QuestionRev: 2, Words: "B", Fields: stampFields},
	}})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid batch = %d body=%s", rec.Code, rec.Body.String())
	}

	if len(*emitted) != 3 || (*emitted)[0].Type != domain.EventConfirmed || (*emitted)[1].Type != domain.EventConfirmed || (*emitted)[2].Type != domain.EventBatchConfirmed {
		t.Fatalf("unexpected emitted sequence: %+v", *emitted)
	}
}

type failingPub struct {
	failAt int
	calls  int
	qs     *domain.Questions
}

func (f *failingPub) Publish(_ context.Context, e eventlog.Envelope) error {
	f.calls++
	if f.calls == f.failAt {
		return errors.New("disk full")
	}

	return f.qs.Apply(e)
}

func TestConfirmBatch_MidBatchIOErrorReportsCommittedAndUncommitted(t *testing.T) {
	t.Parallel()

	qs := domain.NewQuestions()
	seedQuestion(t, qs, "proj-a", batchQ1, 1, false, "r1")
	seedQuestion(t, qs, "proj-a", batchQ2, 1, false, "r1")

	h := confirmanswer.New(&failingPub{failAt: 2, qs: qs}, qs, nil)

	raw, _ := json.Marshal(api.ConfirmBatchRequest{Answers: []api.ConfirmBatchItem{
		{QuestionID: batchQ1, QuestionRev: 1, Words: "A"},
		{QuestionID: batchQ2, QuestionRev: 1, Words: "B"},
	}})
	rec := httptest.NewRecorder()
	h.HandleBatch(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/confirm-batch", bytes.NewReader(raw)))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("mid-batch IO error = %d, want 500", rec.Code)
	}

	var errResp api.ConfirmBatchErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}

	if len(errResp.CommittedIDs) != 1 || errResp.CommittedIDs[0] != batchQ1 || len(errResp.UncommittedIDs) != 1 || errResp.UncommittedIDs[0] != batchQ2 {
		t.Fatalf("mid-batch error payload = %+v", errResp)
	}
}
