package withdrawquestion_test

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

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/withdrawquestion"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	qID         = "01JBQ4P9V7G3ZK8XW2M5N6C7D8"
)

type fixture struct {
	store     *eventlog.Store
	bus       *bus.Bus
	inbox     *domain.Inbox
	questions *domain.Questions
	handler   *withdrawquestion.Handler
	now       time.Time
}

func setup(t *testing.T) fixture {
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

	data, err := json.Marshal(domain.Asked{Question: json.RawMessage(`{"kind":"decision","title":"Stale?"}`), ContentHash: "h1"})
	if err != nil {
		t.Fatal(err)
	}

	env := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: domain.EventAsked, At: now,
		Project: testProject, Subject: "question/" + qID, Rev: 2, Data: data,
	}
	if err := b.Publish(context.Background(), env); err != nil {
		t.Fatal(err)
	}

	h := withdrawquestion.New(b, qs, func() time.Time { return now.Add(time.Minute) })

	return fixture{store: store, bus: b, inbox: in, questions: qs, handler: h, now: now}
}

func TestWithdraw_RemovesFromInboxAndRecordsEvent(t *testing.T) {
	t.Parallel()

	f := setup(t)

	q, err := f.handler.Handle(context.Background(), qID, api.WithdrawQuestionRequest{Reason: "  spec closed  "})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if q.Status != domain.StatusWithdrawn {
		t.Fatalf("status = %q, want %q", q.Status, domain.StatusWithdrawn)
	}

	if rows := f.inbox.Rows(""); len(rows) != 0 {
		t.Fatalf("inbox rows = %d, want 0", len(rows))
	}

	if rows := f.questions.Rows(domain.InboxFilter{Status: "all"}, nil); len(rows) != 0 {
		t.Fatalf("all rows = %d, want 0 (withdrawn is hidden)", len(rows))
	}

	last := lastEvent(t, f.store)
	if last.Type != domain.EventWithdrawn || last.Subject != "question/"+qID || last.Rev != 2 || last.CorrelationID != qID {
		t.Fatalf("last event = %+v", last)
	}

	var d withdrawquestion.Withdrawn
	if err := json.Unmarshal(last.Data, &d); err != nil {
		t.Fatal(err)
	}

	if d.Reason != "spec closed" || d.Actor != "owner" || d.WithdrawnAt != "2026-12-15T12:01:00.000Z" {
		t.Fatalf("data = %+v", d)
	}
}

func lastEvent(t *testing.T, store *eventlog.Store) eventlog.Envelope {
	t.Helper()

	var events []eventlog.Envelope

	err := store.ReplayAll(func(e eventlog.Envelope) error {
		events = append(events, e)

		return nil
	})
	if err != nil || len(events) == 0 {
		t.Fatalf("replay: %d events, err %v", len(events), err)
	}

	return events[len(events)-1]
}

func TestWithdraw_Errors(t *testing.T) {
	t.Parallel()

	f := setup(t)

	if _, err := f.handler.Handle(context.Background(), "01JBQ4P9V7G3ZK8XW2M5N6C7D9", api.WithdrawQuestionRequest{}); !errors.Is(err, withdrawquestion.ErrNotFound) {
		t.Fatalf("unknown id err = %v, want ErrNotFound", err)
	}

	if _, err := f.handler.Handle(context.Background(), qID, api.WithdrawQuestionRequest{}); err != nil {
		t.Fatalf("first withdraw: %v", err)
	}

	if _, err := f.handler.Handle(context.Background(), qID, api.WithdrawQuestionRequest{}); !errors.Is(err, withdrawquestion.ErrNotPending) {
		t.Fatalf("second withdraw err = %v, want ErrNotPending", err)
	}
}

func TestWithdraw_RefusesAnsweredQuestion(t *testing.T) {
	t.Parallel()

	f := setup(t)

	env := eventlog.Envelope{
		ID: eventlog.NewID(f.now.Add(time.Second)), Type: domain.EventConfirmed, At: f.now.Add(time.Second),
		Project: testProject, Subject: "question/" + qID, Rev: 2, Data: json.RawMessage(`{"words":"yes"}`),
	}
	if err := f.bus.Publish(context.Background(), env); err != nil {
		t.Fatal(err)
	}

	if _, err := f.handler.Handle(context.Background(), qID, api.WithdrawQuestionRequest{}); !errors.Is(err, withdrawquestion.ErrNotPending) {
		t.Fatalf("err = %v, want ErrNotPending", err)
	}
}

func TestWithdraw_HTTP(t *testing.T) {
	t.Parallel()

	f := setup(t)
	mux := http.NewServeMux()
	mux.Handle("POST /v1/questions/{id}/withdraw", f.handler)

	post := func(id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/questions/"+id+"/withdraw", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")

		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		return rec
	}

	cases := []struct {
		name, id, body string
		want           int
	}{
		{"bad id", "nope", `{}`, http.StatusBadRequest},
		{"bad body", qID, `not json`, http.StatusBadRequest},
		{"unknown", "01JBQ4P9V7G3ZK8XW2M5N6C7D9", `{}`, http.StatusNotFound},
		{"ok without body", qID, ``, http.StatusOK},
		{"again", qID, `{}`, http.StatusConflict},
	}

	for _, tc := range cases {
		if rec := post(tc.id, tc.body); rec.Code != tc.want {
			t.Fatalf("%s: code = %d, want %d (%s)", tc.name, rec.Code, tc.want, rec.Body)
		}
	}
}
