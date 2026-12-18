package manage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/orders/manage"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

type blockingCompleter struct {
	started chan struct{}
	release chan struct{}
	output  string
	err     error
}

func (b *blockingCompleter) Complete(ctx context.Context, _, _, _, _ string) (string, string, string, error) {
	if b.started != nil {
		select {
		case b.started <- struct{}{}:
		default:
		}
	}

	select {
	case <-b.release:
		return b.output, "fake-prov", "fake-model", b.err
	case <-ctx.Done():
		return "", "fake-prov", "fake-model", ctx.Err()
	}
}

func newTestMux(t *testing.T, opts manage.Options) (*http.ServeMux, *manage.Handler, *domain.Store) {
	t.Helper()

	store := opts.Store
	if store == nil {
		var err error

		store, err = domain.OpenStore(filepath.Join(t.TempDir(), "orders.json"))
		if err != nil {
			t.Fatalf("OpenStore: %v", err)
		}

		opts.Store = store
	}

	h := manage.New(opts)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux, nil)

	return mux, h, store
}

func doReq(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	h.ServeHTTP(rec, req)

	return rec
}

func TestOrdersHandler_CRUDAndBodyLimit(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		changes []string
	)

	mux, _, _ := newTestMux(t, manage.Options{
		DefaultMode: domain.ModeHeuristic,
		OnChanged: func(action, orderID string) {
			mu.Lock()
			defer mu.Unlock()

			changes = append(changes, action+":"+orderID)
		},
	})

	rec := doReq(t, mux, http.MethodGet, "/v1/orders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/orders status = %d", rec.Code)
	}

	var listResp api.OrdersListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || listResp.Initialized || len(listResp.Orders) != 0 {
		t.Fatalf("fresh list = %+v err=%v", listResp, err)
	}

	body := `{"id":"ord-alpha","name":"Alpha Order","prompt":"Do {{task}}","tags":["core"]}`
	if rec = doReq(t, mux, http.MethodPost, "/v1/orders", body); rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/orders status = %d, body=%s", rec.Code, rec.Body.String())
	}

	if rec = doReq(t, mux, http.MethodPost, "/v1/orders", body); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate POST /v1/orders status = %d, want 409", rec.Code)
	}

	rec = doReq(t, mux, http.MethodPut, "/v1/orders/ord-alpha", `{"prompt":"Updated {{task}}"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body=%s", rec.Code, rec.Body.String())
	}

	var putResp api.OrderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &putResp); err != nil || putResp.Order.Name != "Alpha Order" || putResp.Order.Prompt != "Updated {{task}}" {
		t.Fatalf("PUT response mismatch: %+v err=%v", putResp.Order, err)
	}

	if rec = doReq(t, mux, http.MethodDelete, "/v1/orders/ord-alpha", ""); rec.Code != http.StatusOK {
		t.Fatalf("DELETE status = %d", rec.Code)
	}

	mu.Lock()

	gotChanges := append([]string(nil), changes...)

	mu.Unlock()

	if len(gotChanges) < 3 {
		t.Fatalf("expected OnChanged callbacks, got %v", gotChanges)
	}
}

func TestOrdersHandler_OversizedBodyReturns413(t *testing.T) {
	t.Parallel()

	mux, _, _ := newTestMux(t, manage.Options{DefaultMode: domain.ModeHeuristic})
	bigBody := `{"name":"Huge","prompt":"` + strings.Repeat("x", httpapi.MaxBody+128) + `"}`

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders", bigBody); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", rec.Code)
	}
}

func TestOrdersHandler_RunConcurrencyLocksAndGlobalCap(t *testing.T) {
	t.Parallel()

	bc := &blockingCompleter{
		started: make(chan struct{}, 4),
		release: make(chan struct{}),
		output:  `{"candidate_prompt":"Better prompt","rationale":"Sharper rules","candidate_score":95}`,
	}

	mux, _, store := newTestMux(t, manage.Options{
		Completer:   bc,
		DefaultMode: domain.ModeAuto,
		RunTimeout:  5 * time.Second,
	})

	for _, id := range []string{"ord-1", "ord-2", "ord-3"} {
		if _, err := store.Create(api.CreateOrderRequest{ID: id, Name: id, Prompt: "Prompt " + id}); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}

	var wg sync.WaitGroup

	run1Rec := httptest.NewRecorder()

	wg.Go(func() {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/orders/ord-1/run", strings.NewReader(`{"mode":"auto"}`))
		mux.ServeHTTP(run1Rec, req)
	})

	<-bc.started

	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/v1/orders/ord-1/run", `{}`},
		{http.MethodPost, "/v1/orders/ord-1/decision", `{"action":"reject","feedback":"wait"}`},
		{http.MethodDelete, "/v1/orders/ord-1", ``},
	} {
		if rec := doReq(t, mux, tc.method, tc.path, tc.body); rec.Code != http.StatusConflict {
			t.Fatalf("concurrent %s %s status = %d, want 409", tc.method, tc.path, rec.Code)
		}
	}

	if rec := doReq(t, mux, http.MethodPut, "/v1/orders/ord-1", `{"name":"Edited During Run"}`); rec.Code != http.StatusOK {
		t.Fatalf("concurrent PUT status = %d, want 200", rec.Code)
	}

	run2Rec := httptest.NewRecorder()

	wg.Go(func() {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/orders/ord-2/run", strings.NewReader(`{"mode":"auto"}`))
		mux.ServeHTTP(run2Rec, req)
	})

	<-bc.started

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders/ord-3/run", `{"mode":"auto"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd concurrent run status = %d, want 429", rec.Code)
	}

	close(bc.release)
	wg.Wait()

	if run1Rec.Code != http.StatusOK || run2Rec.Code != http.StatusOK {
		t.Fatalf("run1=%d run2=%d, want 200", run1Rec.Code, run2Rec.Code)
	}

	got, ok := store.Get("ord-1")
	if !ok || got.Name != "Edited During Run" || got.Pipeline.Stage != 4 || got.Pipeline.LastRunMode != domain.ModeAI {
		t.Fatalf("post-run ord-1 = %+v, want preserved PUT name and stage=4 ai", got)
	}
}

func TestOrdersHandler_RunErrorsAndGuards(t *testing.T) {
	t.Parallel()

	mux, _, store := newTestMux(t, manage.Options{DefaultMode: domain.ModeAuto})
	if _, err := store.Create(api.CreateOrderRequest{ID: "ord-ai", Name: "AI", Prompt: "hello"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders/ord-ai/run", `{"mode":"ai"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("explicit ai without completer status = %d, want 503", rec.Code)
	}

	slow := &blockingCompleter{release: make(chan struct{})}
	timeoutMux, _, tStore := newTestMux(t, manage.Options{
		Completer:   slow,
		DefaultMode: domain.ModeAuto,
		RunTimeout:  30 * time.Millisecond,
	})

	if _, err := tStore.Create(api.CreateOrderRequest{ID: "ord-slow", Name: "Slow", Prompt: "hello"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if rec := doReq(t, timeoutMux, http.MethodPost, "/v1/orders/ord-slow/run", `{"mode":"auto"}`); rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("timed-out run status = %d, want 504", rec.Code)
	}

	failComp := &blockingCompleter{release: make(chan struct{}), err: errors.New("upstream 500")}
	close(failComp.release)

	failMux, _, fStore := newTestMux(t, manage.Options{Completer: failComp, DefaultMode: domain.ModeAuto})
	if _, err := fStore.Create(api.CreateOrderRequest{ID: "ord-fail", Name: "Fail", Prompt: "x"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if rec := doReq(t, failMux, http.MethodPost, "/v1/orders/ord-fail/run", `{"mode":"ai"}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("explicit ai provider failure status = %d, want 502", rec.Code)
	}
}

func TestOrdersHandler_LoopbackAndLocalLaunchGuards(t *testing.T) {
	t.Parallel()

	_, _, store := newTestMux(t, manage.Options{DefaultMode: domain.ModeHeuristic})
	if _, err := store.Create(api.CreateOrderRequest{ID: "ord-guard", Name: "Guard", Prompt: "x"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	guardedMux := http.NewServeMux()
	h := manage.New(manage.Options{Store: store, DefaultMode: domain.ModeHeuristic})
	h.RegisterRoutes(guardedMux, func(next http.Handler) http.Handler {
		return httpapi.LocalLaunchGuard(true, next)
	})

	wrapped := httpapi.LoopbackGuard(guardedMux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/v1/orders/ord-guard", nil)
	req.Host = "127.0.0.1:8787"
	req.RemoteAddr = "127.0.0.1:54321"
	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("DELETE without Content-Type status = %d, want 415", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/orders", bytes.NewBufferString(`{"name":"Blocked","prompt":"x"}`))
	req.Host = "127.0.0.1:8787"
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST with HTTPAllowAny=true status = %d, want 403", rec.Code)
	}
}

func TestOrdersHandler_ImportAndGetRoutes(t *testing.T) {
	t.Parallel()

	mux, _, _ := newTestMux(t, manage.Options{DefaultMode: domain.ModeHeuristic})

	rec := doReq(t, mux, http.MethodPost, "/v1/orders/import", `{"orders":[],"seed_defaults":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/orders/import status = %d, body=%s", rec.Code, rec.Body.String())
	}

	var impResp api.ImportOrdersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &impResp); err != nil || !impResp.Seeded || len(impResp.Orders) != 3 {
		t.Fatalf("import seed mismatch: seeded=%v len=%d err=%v", impResp.Seeded, len(impResp.Orders), err)
	}

	if rec = doReq(t, mux, http.MethodGet, "/v1/orders/ord-spec-architect", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/orders/ord-spec-architect status = %d", rec.Code)
	}

	if rec = doReq(t, mux, http.MethodGet, "/v1/orders/ord-missing", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing order status = %d, want 404", rec.Code)
	}

	if rec = doReq(t, mux, http.MethodGet, "/v1/orders/import", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("GET reserved id status = %d, want 400", rec.Code)
	}
}

func TestOrdersHandler_BodylessRunDecisionAndSetCompleter(t *testing.T) {
	t.Parallel()

	mux, handler, _ := newTestMux(t, manage.Options{DefaultMode: domain.ModeHeuristic})

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders/import", `{"orders":[],"seed_defaults":true}`); rec.Code != http.StatusOK {
		t.Fatalf("seed status = %d", rec.Code)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/orders/ord-scout-synth/run", nil)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("bodyless POST /run status = %d, body=%s", rec.Code, rec.Body.String())
	}

	var runResp api.RunOrderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &runResp); err != nil || runResp.Run.Mode != domain.ModeHeuristic || runResp.Order.Pipeline.Stage != 4 {
		t.Fatalf("bodyless heuristic run mismatch: %+v err=%v", runResp, err)
	}

	if rec = doReq(t, mux, http.MethodPost, "/v1/orders/ord-scout-synth/decision", `{"action":"promote"}`); rec.Code != http.StatusOK {
		t.Fatalf("promote status = %d, body=%s", rec.Code, rec.Body.String())
	}

	if rec = doReq(t, mux, http.MethodPost, "/v1/orders/ord-scout-synth/decision", `{"action":"promote"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second promote at stage 1 status = %d, want 409", rec.Code)
	}

	fc := &blockingCompleter{
		release: make(chan struct{}),
		output:  `{"candidate_prompt":"Refined prompt for {{topic}} and {{project}}","rationale":"Sharpened comparison","candidate_score":93}`,
	}
	close(fc.release)
	handler.SetCompleter(fc)

	rec = doReq(t, mux, http.MethodPost, "/v1/orders/ord-scout-synth/run", `{"mode":"auto"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("post-SetCompleter run status = %d, body=%s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &runResp); err != nil || runResp.Run.Mode != domain.ModeAI || runResp.Order.Pipeline.LastRunMode != domain.ModeAI {
		t.Fatalf("post-SetCompleter run mode = %q, err=%v", runResp.Run.Mode, err)
	}
}

type countingCompleter struct {
	calls  atomic.Int32
	output string
}

func (c *countingCompleter) Complete(_ context.Context, _, _, _, _ string) (string, string, string, error) {
	c.calls.Add(1)

	return c.output, "fake-prov", "fake-model", nil
}

func TestOrdersHandler_RunLockBeforeGetReleasesAndPreventsTOCTOU(t *testing.T) {
	t.Parallel()

	comp := &countingCompleter{
		output: `{"candidate_prompt":"Better prompt","rationale":"Sharper rules","candidate_score":95}`,
	}

	mux, _, store := newTestMux(t, manage.Options{
		Completer:   comp,
		DefaultMode: domain.ModeAuto,
		RunTimeout:  5 * time.Second,
	})

	// Repeated 404s on a missing order must release both per-order lock and global semaphore.
	for i := range 4 {
		if rec := doReq(t, mux, http.MethodPost, "/v1/orders/ord-ghost/run", `{"mode":"auto"}`); rec.Code != http.StatusNotFound {
			t.Fatalf("missing run %d status = %d, want 404", i, rec.Code)
		}
	}

	if _, err := store.Create(api.CreateOrderRequest{ID: "ord-ghost", Name: "Ghost", Prompt: "Prompt"}); err != nil {
		t.Fatalf("Create ord-ghost: %v", err)
	}

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders/ord-ghost/run", `{"mode":"auto"}`); rec.Code != http.StatusOK {
		t.Fatalf("run after 404s status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	// Race POST /run against DELETE across fresh orders: lock-before-Get guarantees
	// an evaluation never runs on a deleted order or hits 404 at ApplyRunResult.
	for i := range 20 {
		id := fmt.Sprintf("ord-race-%d", i)
		if _, err := store.Create(api.CreateOrderRequest{ID: id, Name: id, Prompt: "Prompt " + id}); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}

		callsBefore := comp.calls.Load()
		start := make(chan struct{})

		var (
			wg     sync.WaitGroup
			runRec = httptest.NewRecorder()
			delRec = httptest.NewRecorder()
		)

		wg.Go(func() {
			<-start

			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/orders/"+id+"/run", strings.NewReader(`{"mode":"auto"}`))
			mux.ServeHTTP(runRec, req)
		})

		wg.Go(func() {
			<-start

			req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/v1/orders/"+id, nil)
			mux.ServeHTTP(delRec, req)
		})

		close(start)
		wg.Wait()

		switch runRec.Code {
		case http.StatusOK, http.StatusNotFound, http.StatusConflict:
		default:
			t.Fatalf("iter %d: unexpected run status %d: %s", i, runRec.Code, runRec.Body.String())
		}

		switch delRec.Code {
		case http.StatusOK, http.StatusConflict:
		default:
			t.Fatalf("iter %d: unexpected delete status %d: %s", i, delRec.Code, delRec.Body.String())
		}

		if comp.calls.Load() > callsBefore && runRec.Code != http.StatusOK {
			t.Fatalf("iter %d: completer ran for %s but run returned %d (TOCTOU with DELETE)", i, id, runRec.Code)
		}
	}
}

func TestOrdersHandler_RunSemaphorePrecedesGet(t *testing.T) {
	t.Parallel()

	block := &blockingCompleter{
		started: make(chan struct{}, 2),
		release: make(chan struct{}),
		output:  `{"candidate_prompt":"P","rationale":"R","candidate_score":90}`,
	}

	bmux, _, bstore := newTestMux(t, manage.Options{
		Completer:   block,
		DefaultMode: domain.ModeAuto,
		RunTimeout:  5 * time.Second,
	})

	for _, id := range []string{"ord-sat-1", "ord-sat-2"} {
		if _, err := bstore.Create(api.CreateOrderRequest{ID: id, Name: id, Prompt: "Prompt " + id}); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}

	var satWG sync.WaitGroup

	for _, id := range []string{"ord-sat-1", "ord-sat-2"} {
		orderID := id

		satWG.Go(func() {
			_ = doReq(t, bmux, http.MethodPost, "/v1/orders/"+orderID+"/run", `{"mode":"auto"}`)
		})
	}

	<-block.started
	<-block.started

	if rec := doReq(t, bmux, http.MethodPost, "/v1/orders/ord-never-existed/run", `{"mode":"auto"}`); rec.Code != http.StatusTooManyRequests {
		close(block.release)
		satWG.Wait()
		t.Fatalf("saturated run on missing order status = %d, want 429; body=%s", rec.Code, rec.Body.String())
	}

	close(block.release)
	satWG.Wait()
}
