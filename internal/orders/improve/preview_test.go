package improve_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func (b *bench) preview(t *testing.T, code int, query url.Values) (got api.ImprovePreview, text string) {
	t.Helper()

	status, text := b.do(t, http.MethodGet, "/v1/improve/preview?"+query.Encode(), nil, &got)
	if status != code {
		t.Fatalf("preview of %v: %d %s", query, status, text)
	}

	return got, text
}

// numbers are what a preview counts.
type numbers struct{ cases, leftOut, heldBack, golden, goldenOut, calls, most int }

func numbersOf(p api.ImprovePreview) numbers {
	return numbers{p.Cases, p.LeftOut, p.HeldBack, p.Golden, p.GoldenOut, p.Calls, p.MaxCalls}
}

func ofSpec(folder string) url.Values {
	return url.Values{"kind": {api.ImproveSpec}, "project": {project}, "spec_id": {specID}, "folder": {folder}}
}

func ofPrompt(order string) url.Values {
	return url.Values{"kind": {api.ImprovePrompt}, "project": {project}, "order_id": {order}}
}

// newQuietBench has models that nobody may ask.
func newQuietBench(t *testing.T) *bench {
	t.Helper()

	b := newBench(t, script())
	b.src.folders = []api.ImproveFolder{{Folder: "/work/tree", Branch: "tea"}, {Folder: otherFolder, Branch: "main"}}

	return b
}

func TestImprovePreview_Spec(t *testing.T) {
	t.Parallel()

	b := newQuietBench(t)

	got, _ := b.preview(t, http.StatusOK, ofSpec(""))
	if got.Folder != "/work/tree" || len(got.Folders) != 2 || got.Title != "INK-2 Tea" || got.File != "docs/specs/INK-2-tea.md" {
		t.Errorf("what: %+v", got)
	}

	if numbersOf(got) != (numbers{cases: 3, heldBack: 1, calls: 3, most: 6}) || got.Rounds.Specs == 0 || got.Problem != "" {
		t.Errorf("how much: %+v", got)
	}

	if got, _ := b.preview(t, http.StatusOK, ofSpec(otherFolder)); got.Folder != otherFolder || len(got.Folders) != 2 {
		t.Errorf("another folder: %+v", got)
	}

	if len(b.list(t)) != 0 {
		t.Error("a look made a run")
	}

	if _, ok := b.orders.Get(domain.JudgeOrderID); ok {
		t.Error("a look made the judge's Order")
	}
}

func TestImprovePreview_SaysWhatTheRunDoes(t *testing.T) {
	t.Parallel()

	b := newQuietBench(t)
	got, _ := b.preview(t, http.StatusOK, ofSpec(""))
	b.open(t, script(judgedBefore, `{"proposals":[]}`), 0)

	run := b.ended(t, b.start(t, onSpec()).ID)
	if len(run.Cases) != got.Cases || run.HeldBack != got.HeldBack || run.Title != got.Title || run.File != got.File {
		t.Errorf("the run: %+v, the preview: %+v", run, got)
	}
}

func TestImprovePreview_WhyNot(t *testing.T) {
	t.Parallel()

	b := newQuietBench(t)
	b.src.text = strings.Repeat("a", domain.MaxSpecBytes+1)

	// The folders stay, so that another one can be chosen.
	if got, _ := b.preview(t, http.StatusOK, ofSpec("")); !strings.HasPrefix(got.Problem, "a spec in a run is at most 128 KB") || len(got.Folders) != 2 {
		t.Errorf("too big: %+v", got)
	}

	b.src.text, b.src.events = specText, nil
	if got, _ := b.preview(t, http.StatusOK, ofSpec("")); !strings.Contains(got.Problem, "no decision of yours") {
		t.Errorf("no cases: %+v", got)
	}

	b.src.folders = nil
	if got, _ := b.preview(t, http.StatusOK, ofSpec("")); got.Folders == nil {
		t.Error("the folders are null")
	}

	unknown := ofSpec("")
	unknown.Set("spec_id", "INK-99")
	b.preview(t, http.StatusNotFound, unknown)

	unknown = ofSpec("")
	unknown.Del("project")
	b.preview(t, http.StatusBadRequest, unknown)

	unknown = ofSpec("")
	unknown.Set("kind", "poem")
	b.preview(t, http.StatusBadRequest, unknown)
	b.preview(t, http.StatusNotFound, ofPrompt("ord-nobody"))
}

func TestImprovePreview_Prompt(t *testing.T) {
	t.Parallel()

	b := newQuietBench(t)

	var tests []api.OrderGoldenTest
	for i := range domain.MaxRunTests + 2 {
		tests = append(tests, api.OrderGoldenTest{ID: "g" + strconv.Itoa(i), Input: "Tea?", Expected: "Yes."})
	}

	if _, err := b.orders.Create(api.CreateOrderRequest{ID: "ord-tea", Name: "Tea", Prompt: "Make tea.", GoldenTests: tests[:5]}); err != nil {
		t.Fatal(err)
	}

	got, _ := b.preview(t, http.StatusOK, ofPrompt("ord-tea"))
	if want := (numbers{cases: got.Cases, heldBack: got.HeldBack, golden: 5, calls: 13, most: 16}); numbersOf(got) != want || got.Title != "Tea" || got.Folders == nil {
		t.Errorf("five tests: %+v", got)
	}

	if _, err := b.orders.Create(api.CreateOrderRequest{ID: "ord-more", Name: "More", Prompt: "Make tea.", GoldenTests: tests}); err != nil {
		t.Fatal(err)
	}

	if got, _ := b.preview(t, http.StatusOK, ofPrompt("ord-more")); numbersOf(got) != (numbers{cases: got.Cases, heldBack: got.HeldBack, golden: 10, goldenOut: 2, calls: 23, most: got.MaxCalls}) {
		t.Errorf("twelve tests: %+v", got)
	}

	// The judge's own prompt is also held against the decisions kept from it.
	if _, err := b.orders.Judge(); err != nil {
		t.Fatal(err)
	}

	if got, _ := b.preview(t, http.StatusOK, ofPrompt(domain.JudgeOrderID)); got.Calls != 5 || got.MaxCalls != 10 {
		t.Errorf("the judge: %+v", got)
	}
}
