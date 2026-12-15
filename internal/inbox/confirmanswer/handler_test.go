package confirmanswer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	qID         = "01JBQ4P9V7G3ZK8XW2M5N6C7D8"
	fieldStamp  = "stamp"
)

type fixture struct {
	store     *eventlog.Store
	bus       *bus.Bus
	inbox     *domain.Inbox
	questions *domain.Questions
	handler   *confirmanswer.Handler
	now       time.Time
}

func setup(t *testing.T, rawQuestion string, rev int) fixture {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	b := bus.New(store, slog.New(slog.DiscardHandler))
	in := domain.NewInbox()
	qs := domain.NewQuestions()

	b.Subscribe("inbox", func(_ context.Context, e eventlog.Envelope) error { return in.Apply(e) })
	b.Subscribe("questions", func(_ context.Context, e eventlog.Envelope) error { return qs.Apply(e) })

	data, err := json.Marshal(domain.Asked{Question: json.RawMessage(rawQuestion), ContentHash: "h1"})
	if err != nil {
		t.Fatal(err)
	}

	env := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: domain.EventAsked, At: now,
		Project: testProject, Subject: "question/" + qID, Rev: rev, Data: data,
	}
	if err := b.Publish(context.Background(), env); err != nil {
		t.Fatal(err)
	}

	h := confirmanswer.New(b, qs, func() time.Time { return now.Add(time.Minute) })

	return fixture{store: store, bus: b, inbox: in, questions: qs, handler: h, now: now}
}

func TestConfirmAnswer_ConfirmsAndPreventsDuplicate(t *testing.T) {
	t.Parallel()

	f := setup(t, `{"kind":"decision","title":"Pick port","options":[{"key":"A","label":"8090"},{"key":"B","label":"8081"}]}`, 1)

	req := api.ConfirmAnswerRequest{
		QuestionRev: 1,
		Fields: map[string]api.AnswerField{
			"choice": {Kind: "choice", Value: "A", Confidence: 1, Confirmed: true},
		},
		Words: "A — 8090",
	}

	q, err := f.handler.Handle(context.Background(), qID, req)
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if q.Status != domain.StatusConfirmed || q.Words != "A — 8090" || q.ConfirmedAt == nil {
		t.Fatalf("unexpected confirmed question: %+v", q)
	}

	if err := contracts.Validate(contracts.Answer, q.Answer); err != nil {
		t.Fatalf("emitted answer violates contract: %v", err)
	}

	if f.inbox.Open() != 0 {
		t.Fatalf("inbox.Open = %d, want 0", f.inbox.Open())
	}

	// Second confirmation must return ErrAlreadyAnswered and not emit a second event.
	if _, err := f.handler.Handle(context.Background(), qID, req); !errors.Is(err, confirmanswer.ErrAlreadyAnswered) {
		t.Fatalf("second confirm err = %v, want ErrAlreadyAnswered", err)
	}

	confirmedEvents := 0
	_ = f.store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == domain.EventConfirmed {
			confirmedEvents++
		}

		return nil
	})

	if confirmedEvents != 1 {
		t.Fatalf("AnswerConfirmed count = %d, want 1", confirmedEvents)
	}
}

func TestConfirmAnswer_StaleRevisionEmitsAnswerRejected(t *testing.T) {
	t.Parallel()

	f := setup(t, `{"kind":"stamp","title":"Deploy?"}`, 2)

	_, err := f.handler.Handle(context.Background(), qID, api.ConfirmAnswerRequest{
		QuestionRev: 1,
		Fields:      map[string]api.AnswerField{},
		Words:       "yes",
	})
	if !errors.Is(err, confirmanswer.ErrStaleRevision) {
		t.Fatalf("err = %v, want ErrStaleRevision", err)
	}

	rejected := 0
	_ = f.store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == domain.EventRejected {
			rejected++

			if err := contracts.Validate(contracts.Answer, e.Data); err != nil {
				t.Errorf("rejected payload invalid: %v", err)
			}
		}

		return nil
	})

	if rejected != 1 {
		t.Fatalf("AnswerRejected count = %d, want 1", rejected)
	}
}

func TestConfirmAnswer_CriticalRequiresBooleanStampAcceptsApproveAndDeny(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		fields  map[string]api.AnswerField
		wantErr error
	}{
		{"missing stamp", map[string]api.AnswerField{"note": {Kind: "text", Value: "ok", Confidence: 1}}, confirmanswer.ErrCriticalStampRequired},
		{"non-bool stamp", map[string]api.AnswerField{fieldStamp: {Kind: fieldStamp, Value: "yes", Confidence: 1}}, confirmanswer.ErrCriticalStampRequired},
		{"approve true", map[string]api.AnswerField{fieldStamp: {Kind: fieldStamp, Value: true, Confidence: 1, Confirmed: true}}, nil},
		{"deny false", map[string]api.AnswerField{fieldStamp: {Kind: fieldStamp, Value: false, Confidence: 1, Confirmed: true}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := setup(t, `{"kind":"stamp","title":"Deploy prod?","critical":true}`, 1)
			_, err := f.handler.Handle(context.Background(), qID, api.ConfirmAnswerRequest{
				QuestionRev: 1, Fields: tc.fields, Words: tc.name,
			})

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}
}

func TestConfirmAnswer_ConcurrentConfirmAllowsExactlyOne(t *testing.T) {
	t.Parallel()

	f := setup(t, `{"kind":"stamp","title":"Race test"}`, 1)
	req := api.ConfirmAnswerRequest{QuestionRev: 1, Fields: map[string]api.AnswerField{}, Words: "ok"}

	const workers = 8

	var wg sync.WaitGroup

	errs := make(chan error, workers)

	for range workers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_, err := f.handler.Handle(context.Background(), qID, req)
			errs <- err
		}()
	}

	wg.Wait()
	close(errs)

	okCount, conflictCount := 0, 0

	for err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, confirmanswer.ErrAlreadyAnswered):
			conflictCount++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}

	if okCount != 1 || conflictCount != workers-1 {
		t.Fatalf("ok=%d conflict=%d, want 1 and %d", okCount, conflictCount, workers-1)
	}
}

func TestConfirmAnswer_HTTPStatusCodes(t *testing.T) {
	t.Parallel()

	f := setup(t, `{"kind":"stamp","title":"Deploy?","critical":true}`, 1)
	mux := http.NewServeMux()
	mux.Handle("POST /v1/questions/{id}/answer", f.handler)

	// Missing stamp -> 400.
	body := bytes.NewBufferString(`{"question_rev":1,"fields":{},"words":"yes"}`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/"+qID+"/answer", body))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing stamp status = %d, want 400", rec.Code)
	}

	// Valid stamp -> 200.
	body = bytes.NewBufferString(`{"question_rev":1,"fields":{"stamp":{"kind":"stamp","value":true,"confidence":1,"confirmed":true}},"words":"Approved"}`)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/"+qID+"/answer", body))

	if rec.Code != http.StatusOK {
		t.Fatalf("valid confirm status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	// Replay -> 409.
	body = bytes.NewBufferString(`{"question_rev":1,"fields":{"stamp":{"kind":"stamp","value":true,"confidence":1,"confirmed":true}},"words":"Approved"}`)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/questions/"+qID+"/answer", body))

	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want 409", rec.Code)
	}
}
