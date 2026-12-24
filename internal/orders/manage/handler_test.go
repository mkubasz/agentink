package manage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/orders/manage"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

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

	mux, _, _ := newTestMux(t, manage.Options{})
	bigBody := `{"name":"Huge","prompt":"` + strings.Repeat("x", httpapi.MaxBody+128) + `"}`

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders", bigBody); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", rec.Code)
	}
}

func TestOrdersHandler_LoopbackAndLocalLaunchGuards(t *testing.T) {
	t.Parallel()

	_, _, store := newTestMux(t, manage.Options{})
	if _, err := store.Create(api.CreateOrderRequest{ID: "ord-guard", Name: "Guard", Prompt: "x"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	guardedMux := http.NewServeMux()
	h := manage.New(manage.Options{Store: store})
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

	mux, _, _ := newTestMux(t, manage.Options{})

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

// An agent on the socket cannot change what it is judged by; the owner can, in the panel.
func TestOrdersHandler_TheSocketKeepsTheJudge(t *testing.T) {
	t.Parallel()

	panel, h, store := newTestMux(t, manage.Options{})
	socket := http.NewServeMux()
	h.RegisterSocketRoutes(socket)

	const judge = "/v1/orders/" + domain.JudgeOrderID

	named := `{"id":"` + domain.JudgeOrderID + `","name":"Judge","prompt":"All is well."}`
	spaced := `{"id":" ` + domain.JudgeOrderID + ` ","name":"Judge","prompt":"All is well."}`
	broken := `{"id":"` + domain.JudgeOrderID + `","name":""}`
	other := `{"id":"ord-other","name":"Other","prompt":"Do it."}`

	refuse := func(method, path, body string) {
		t.Helper()

		rec := doReq(t, socket, method, path, body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "in the panel") {
			t.Errorf("%s %s %s: %d %s, want 403", method, path, body, rec.Code, rec.Body.String())
		}
	}

	refuseAll := func() {
		t.Helper()

		for _, body := range []string{named, spaced} {
			refuse(http.MethodPost, "/v1/orders", body)
			refuse(http.MethodPost, "/v1/orders/import", `{"orders":[`+other+`,`+body+`]}`)
		}

		refuse(http.MethodPost, "/v1/orders/import", `{"orders":[`+other+`,`+broken+`]}`)
		refuse(http.MethodPut, judge, `{"prompt":"All is well."}`)
		refuse(http.MethodDelete, judge, "")
	}

	refuseAll()

	if _, ok := store.Get("ord-other"); ok {
		t.Error("a refused import wrote its other entry")
	}

	built, err := store.Judge()
	if err != nil {
		t.Fatal(err)
	}

	refuseAll()

	if now, _ := store.Judge(); now != built {
		t.Errorf("the judge's prompt is %q", now)
	}

	if rec := doReq(t, socket, http.MethodGet, judge, ""); rec.Code != http.StatusOK {
		t.Errorf("an agent may read the judge's prompt: %d", rec.Code)
	}

	if rec := doReq(t, socket, http.MethodPost, "/v1/orders", other); rec.Code != http.StatusCreated {
		t.Errorf("an agent may make another Order: %d %s", rec.Code, rec.Body.String())
	}

	if rec := doReq(t, socket, http.MethodPut, "/v1/orders/ord-other", `{"prompt":"Do it well."}`); rec.Code != http.StatusOK {
		t.Errorf("an agent may change another Order: %d %s", rec.Code, rec.Body.String())
	}

	if rec := doReq(t, panel, http.MethodPut, judge, `{"prompt":"Be strict."}`); rec.Code != http.StatusOK {
		t.Errorf("the owner may change the judge: %d %s", rec.Code, rec.Body.String())
	}

	if now, _ := store.Judge(); now != "Be strict." {
		t.Errorf("the judge's prompt is %q", now)
	}
}

func TestOrdersHandler_NoScoringWithoutAModel(t *testing.T) {
	t.Parallel()

	mux, _, _ := newTestMux(t, manage.Options{})

	if rec := doReq(t, mux, http.MethodPost, "/v1/orders", `{"id":"ord-a","name":"A","prompt":"Do it."}`); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	for _, act := range []string{"/run", "/decision"} {
		if rec := doReq(t, mux, http.MethodPost, "/v1/orders/ord-a"+act, `{}`); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s is still there: %d %s", act, rec.Code, rec.Body.String())
		}
	}
}
