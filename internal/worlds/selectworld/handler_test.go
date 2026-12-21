package selectworld_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/worlds/domain"
	"github.com/mkubasz/agentink/internal/worlds/selectworld"
)

func setup(t *testing.T) (*selectworld.Handler, *eventlog.Store) {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	sel := domain.NewSelection()
	b := bus.New(store, slog.New(slog.DiscardHandler))
	b.Subscribe("worlds", sel.Apply, domain.EventWorldSelected)

	clock := func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }

	return selectworld.New(b, sel, clock), store
}

func do(h http.Handler, method, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, "/v1/world", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func TestGet_ReportsRomeAndTheDefinedWorlds(t *testing.T) {
	t.Parallel()

	h, _ := setup(t)
	rec := do(http.HandlerFunc(h.HandleGet), http.MethodGet, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	body := rec.Body.String()
	for _, want := range []string{`"world":"rome"`, `"forest"`, `"edo"`, `"rome"`} {
		if !strings.Contains(body, want) {
			t.Errorf("response lacks %s: %s", want, body)
		}
	}
}

func TestPut_SelectsOnceAndPersistsAsAnEvent(t *testing.T) {
	t.Parallel()

	h, store := setup(t)

	if rec := do(http.HandlerFunc(h.HandlePut), http.MethodPut, `{"world":"forest"}`); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"world":"forest"`) {
		t.Fatalf("PUT rome: %d %s", rec.Code, rec.Body)
	}

	// Choosing the same world again emits nothing new.
	do(http.HandlerFunc(h.HandlePut), http.MethodPut, `{"world":"forest"}`)

	count := 0
	_ = store.ReplayAll(func(e eventlog.Envelope) error {
		if e.Type == domain.EventWorldSelected {
			count++
		}

		return nil
	})

	if count != 1 {
		t.Fatalf("WorldSelected events = %d, want 1", count)
	}

	if rec := do(http.HandlerFunc(h.HandleGet), http.MethodGet, ""); !strings.Contains(rec.Body.String(), `"world":"forest"`) {
		t.Fatalf("GET after PUT: %s", rec.Body)
	}
}

func TestPut_RefusesUnknownWorldAndBadBody(t *testing.T) {
	t.Parallel()

	h, _ := setup(t)

	for _, body := range []string{`{"world":"atlantis"}`, `{"world":""}`, `{not json`, `{}`} {
		if rec := do(http.HandlerFunc(h.HandlePut), http.MethodPut, body); rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: status %d, want 400", body, rec.Code)
		}
	}
}

func TestSelectionSurvivesReplay(t *testing.T) {
	t.Parallel()

	h, store := setup(t)
	do(http.HandlerFunc(h.HandlePut), http.MethodPut, `{"world":"edo"}`)

	fresh := domain.NewSelection()
	_ = store.ReplayAll(func(e eventlog.Envelope) error { return fresh.Apply(context.Background(), e) })

	if fresh.Current().World != "edo" {
		t.Fatalf("after replay world = %q, want edo", fresh.Current().World)
	}
}
