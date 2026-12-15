package listinbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/inbox/listinbox"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	qOpen       = "01JBQ4P9V7G3ZK8XW2M5N6C7D1"
	qConfirmed  = "01JBQ4P9V7G3ZK8XW2M5N6C7D2"
	qDelivered  = "01JBQ4P9V7G3ZK8XW2M5N6C7D3"
)

func seed(t *testing.T) (*domain.Inbox, *domain.Questions) {
	t.Helper()

	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	in := domain.NewInbox()
	qs := domain.NewQuestions()

	apply := func(e eventlog.Envelope) {
		t.Helper()

		if err := in.Apply(e); err != nil {
			t.Fatal(err)
		}

		if err := qs.Apply(e); err != nil {
			t.Fatal(err)
		}
	}

	ask := func(id, raw string, ts time.Time) {
		data, err := json.Marshal(domain.Asked{Question: json.RawMessage(raw), ContentHash: id})
		if err != nil {
			t.Fatal(err)
		}

		apply(eventlog.Envelope{ID: eventlog.NewID(ts), Type: domain.EventAsked, At: ts, Project: testProject, Subject: "question/" + id, Rev: 1, Data: data})
	}

	ask(qOpen, `{"kind":"decision","title":"Open Q","spec":{"path":"docs/specs/INK-3-hub.md"},"area":"security","tags":["browser"],"options":[{"key":"A","label":"a"},{"key":"B","label":"b"}]}`, at)
	ask(qConfirmed, `{"kind":"stamp","title":"Confirmed Q","spec_id":"INK-3","area":"ui"}`, at.Add(time.Minute))
	ask(qDelivered, `{"kind":"stamp","title":"Delivered Q","spec_id":"INK-4","area":"cli"}`, at.Add(2*time.Minute))

	confirm := func(id string, ts time.Time) {
		data := json.RawMessage(`{"question_id":"` + id + `","question_rev":1,"status":"confirmed","source":{"kind":"browser"},"fields":{},"words":"ok","confirmed_at":"` + ts.Format("2006-01-02T15:04:05.000Z") + `"}`)
		apply(eventlog.Envelope{ID: eventlog.NewID(ts), Type: domain.EventConfirmed, At: ts, Project: testProject, Subject: "question/" + id, Rev: 1, Data: data})
	}

	confirm(qConfirmed, at.Add(3*time.Minute))
	confirm(qDelivered, at.Add(4*time.Minute))
	apply(eventlog.Envelope{ID: eventlog.NewID(at.Add(5 * time.Minute)), Type: domain.EventDelivered, At: at.Add(5 * time.Minute), Project: testProject, Subject: "question/" + qDelivered, Rev: 1})

	return in, qs
}

func getRows(t *testing.T, h http.Handler, target string) (int, []api.InboxRow) {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil))

	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}

	var rows []api.InboxRow
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decode %s: %v", target, err)
	}

	return rec.Code, rows
}

func TestListInbox_StatusContextAndDerivedPlan(t *testing.T) {
	t.Parallel()

	in, qs := seed(t)
	h := listinbox.New(in,
		listinbox.WithQuestions(qs),
		listinbox.WithPlanLookup(func(project, specID string) string {
			if project == testProject && specID == "INK-3" {
				return "dogfooding-hub"
			}

			return ""
		}),
	)

	assertStatusBuckets(t, h)
	assertContextFilters(t, h)
}

func assertStatusBuckets(t *testing.T, h http.Handler) {
	t.Helper()

	code, rows := getRows(t, h, "/v1/inbox")
	if code != http.StatusOK || len(rows) != 2 {
		t.Fatalf("default: code=%d len=%d rows=%+v", code, len(rows), rows)
	}

	code, rows = getRows(t, h, "/v1/inbox?status=pending")
	if code != http.StatusOK || len(rows) != 1 || rows[0].QuestionID != qOpen {
		t.Fatalf("pending: code=%d rows=%+v", code, rows)
	}

	if rows[0].SpecID != "INK-3" || rows[0].PlanID != "dogfooding-hub" {
		t.Fatalf("derived context missing: %+v", rows[0])
	}

	code, rows = getRows(t, h, "/v1/inbox?status=answered")
	if code != http.StatusOK || len(rows) != 2 || rows[0].QuestionID != qDelivered || rows[1].QuestionID != qConfirmed {
		t.Fatalf("answered: code=%d rows=%+v", code, rows)
	}
}

func assertContextFilters(t *testing.T, h http.Handler) {
	t.Helper()

	code, rows := getRows(t, h, "/v1/inbox?status=all&plan_id=dogfooding-hub")
	if code != http.StatusOK || len(rows) != 2 {
		t.Fatalf("plan_id filter: code=%d rows=%+v", code, rows)
	}

	code, rows = getRows(t, h, "/v1/inbox?status=all&area=security&tag=browser")
	if code != http.StatusOK || len(rows) != 1 || rows[0].QuestionID != qOpen {
		t.Fatalf("area+tag filter: code=%d rows=%+v", code, rows)
	}

	code, _ = getRows(t, h, "/v1/inbox?status=bogus")
	if code != http.StatusBadRequest {
		t.Fatalf("invalid status: code=%d, want 400", code)
	}
}

func TestListInbox_FallsBackToMemoryOnQueryError(t *testing.T) {
	t.Parallel()

	in, qs := seed(t)
	called := false
	h := listinbox.New(in,
		listinbox.WithQuestions(qs),
		listinbox.WithQuery(func(context.Context, domain.InboxFilter) ([]api.InboxRow, error) {
			called = true

			return nil, errors.New("duckdb temporarily unavailable")
		}),
	)

	code, rows := getRows(t, h, "/v1/inbox?status=pending")
	if !called || code != http.StatusOK || len(rows) != 1 || rows[0].QuestionID != qOpen {
		t.Fatalf("fallback failed: called=%v code=%d rows=%+v", called, code, rows)
	}
}
