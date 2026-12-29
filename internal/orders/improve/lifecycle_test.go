package improve_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// The panel is closed right after the start: the run goes on.
func TestImprove_RunOutlivesItsRequest(t *testing.T) {
	t.Parallel()

	reqCtx, leave := context.WithCancel(t.Context())
	defer leave()

	llm := &models{answer: func(ctx context.Context, n int, _ call) (string, error) {
		leave()

		return []string{judgedBefore, `{"proposals":[]}`}[n-1], ctx.Err()
	}}
	b := newBench(t, llm)

	const body = `{"kind":"spec","project":"demo","spec_id":"INK-2"}`

	rec := httptest.NewRecorder()
	b.mux.ServeHTTP(rec, httptest.NewRequestWithContext(reqCtx, http.MethodPost, "/v1/improve/runs", strings.NewReader(body)))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	if run := b.ended(t, b.list(t)[0].ID); run.State != api.ImproveClosed || run.Calls != 2 {
		t.Fatalf("run: %s %s", run.State, run.Error)
	}
}

// A decision that has begun is written whole, also when the panel goes away.
func TestImprove_DecisionOutlivesItsRequest(t *testing.T) {
	t.Parallel()

	b, run := waiting(t, change{OldText: buildShop, NewText: leaveShop, Why: leaveNow})

	reqCtx, leave := context.WithCancel(t.Context())
	defer leave()

	var written error

	b.src.publishing = func(ctx context.Context) {
		leave()

		written = ctx.Err()
	}

	path := "/v1/improve/runs/" + run.ID + "/proposals/1/accept"
	b.mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(reqCtx, http.MethodPost, path, http.NoBody))

	if written != nil {
		t.Errorf("the log was given a request that is over: %v", written)
	}
}

// Two windows of the panel decide the same change: one of them does.
func TestImprove_OneDecisionAtATime(t *testing.T) {
	t.Parallel()

	b, run := waiting(t, change{OldText: buildShop, NewText: leaveShop, Why: leaveNow})

	var written atomic.Int32

	b.src.publishing = func(context.Context) {
		written.Add(1)

		for range 1000 {
			runtime.Gosched() // lets the others in, if anything does
		}
	}

	codes := make([]int, 8)

	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i], _ = b.do(t, http.MethodPost, "/v1/improve/runs/"+run.ID+"/proposals/1/reject", nil, nil)
		})
	}

	wg.Wait()

	slices.Sort(codes)

	if written.Load() != 1 || codes[0] != http.StatusOK || codes[1] != http.StatusConflict {
		t.Errorf("%d decisions written, answers %v", written.Load(), codes)
	}
}

func TestImprove_CloseWaitsForTheWork(t *testing.T) {
	t.Parallel()

	var over atomic.Bool

	asked := make(chan struct{})
	b := newBench(t, &models{answer: func(ctx context.Context, _ int, _ call) (string, error) {
		close(asked)
		<-ctx.Done()

		for range 1000 {
			runtime.Gosched() // Close would be back by now, if it did not wait
		}

		over.Store(true)

		return "", ctx.Err()
	}})
	b.start(t, onSpec())

	<-asked
	b.h.Close()

	if !over.Load() {
		t.Error("the hub closed over a call that was still going")
	}
}

func TestImprove_APairForOneRunHasNoStrategy(t *testing.T) {
	t.Parallel()

	b := newBench(t, script(judgedBefore, `{"proposals":[]}`))
	req := onSpec()
	req.Judge = &api.ImproveModel{Provider: domain.ProviderClaude, Model: opus}

	if run := b.ended(t, b.start(t, req).ID); run.Strategy != "" || run.Judge.Model != opus {
		t.Errorf("strategy %q, judge %+v", run.Strategy, run.Judge)
	}
}

// The panel has to hear of the new Order, and only once.
func TestImprove_TellsOfTheJudgesOrder(t *testing.T) {
	t.Parallel()

	none := `{"proposals":[]}`
	b := newBench(t, script(judgedBefore, none, judgedBefore, none))
	b.ended(t, b.start(t, onSpec()).ID)
	b.ended(t, b.start(t, onSpec()).ID)

	if !slices.Equal(b.made, []string{domain.JudgeOrderID}) {
		t.Errorf("made: %q", b.made)
	}
}
