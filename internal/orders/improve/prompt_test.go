package improve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	promptID = "ord-shop"
	prompt   = "You run a shop.\nBuild the shop."

	goldenBefore = `{"answers":[{"case":"C1","answer":"not respected"}],"golden":[{"test":"T1","answer":"failed","why":"it sells coffee"},` +
		`{"test":"T2","answer":"passed"},{"test":"T9","answer":"passed"}]}`
	goldenAfter = `{"answers":[{"case":"C1","answer":"respected"}],"alone":[],"golden":[{"test":"T1","answer":"Passed","why":"it sells tea"}]}`
)

// prompted adds an Order whose first golden tests are stored as passed.
func (b *bench) prompted(t *testing.T, tests ...api.OrderGoldenTest) api.StartImproveRequest {
	t.Helper()

	if _, err := b.orders.Create(api.CreateOrderRequest{ID: promptID, Name: "Shop", Prompt: prompt, GoldenTests: tests}); err != nil {
		t.Fatal(err)
	}

	return onPrompt(promptID)
}

func onPrompt(id string) api.StartImproveRequest {
	return api.StartImproveRequest{Kind: api.ImprovePrompt, Project: project, OrderID: id}
}

func goldenTests(n int) []api.OrderGoldenTest {
	out := make([]api.OrderGoldenTest, n)
	for i := range out {
		out[i] = api.OrderGoldenTest{
			ID: fmt.Sprintf("gt-%d", i+1), Input: fmt.Sprintf("What is on shelf %d?", i+1), Expected: fmt.Sprintf("Tea number %d.", i+1),
			ProdStatus: domain.StatusPass, CandStatus: domain.StatusPass,
		}
	}

	return out
}

// shopkeeper answers a golden test with put, and the other calls in turn.
func shopkeeper(put func(c call) string, answers ...string) *models {
	asked := 0

	return &models{answer: func(_ context.Context, n int, c call) (string, error) {
		if strings.HasPrefix(c.system, "You run a shop.") {
			return put(c), nil
		}

		if asked++; asked > len(answers) {
			return "", fmt.Errorf("call %d was not expected", n)
		}

		return answers[asked-1], nil
	}}
}

func sells(c call) string {
	if strings.Contains(c.system, "Leave the shop.") {
		return "New: " + c.prompt
	}

	return "Old: " + c.prompt
}

func TestImprove_GoldenTestsAreRun(t *testing.T) {
	t.Parallel()

	llm := shopkeeper(sells, goldenBefore, oneProposal, goldenAfter)
	b := newBench(t, llm)
	req := b.prompted(t, goldenTests(12)...)

	stored, _ := b.orders.Get(promptID)
	run := b.ended(t, b.start(t, req).ID)

	if run.State != api.ImproveWaiting || run.Calls != 23 || len(run.Golden) != 12 {
		t.Fatalf("run: %s, %d calls, %d tests: %s", run.State, run.Calls, len(run.Golden), run.Error)
	}

	checkGolden(t, run.Golden)
	checkGoldenCalls(t, llm.seen())

	if now, _ := b.orders.Get(promptID); !slices.Equal(now.GoldenTests, stored.GoldenTests) || now.Score != stored.Score || now.Prompt != prompt {
		t.Errorf("the run changed the Order: %+v", now)
	}

	if listed := b.list(t); listed[0].Golden != nil {
		t.Errorf("the list has the tests: %+v", listed[0].Golden)
	}
}

func checkGolden(t *testing.T, got []api.ImproveGolden) {
	t.Helper()

	first := got[0]
	if first.ID != "gt-1" || first.Expected != "Tea number 1." || first.NotRun ||
		*first.Before != (api.ImproveOutput{Output: "Old: What is on shelf 1?", Answer: api.GoldenFailed, Why: "it sells coffee"}) ||
		*first.After != (api.ImproveOutput{Output: "New: What is on shelf 1?", Answer: api.GoldenPassed, Why: "it sells tea"}) {
		t.Errorf("a test stored as passed, whose output is wrong: %+v, %+v, %+v", first, first.Before, first.After)
	}

	if got[1].Before.Answer != api.GoldenPassed || got[1].After.Answer != api.JudgeNoAnswer || got[9].Before.Answer != api.JudgeNoAnswer {
		t.Errorf("a test the judge skipped: %+v, %+v", got[1].After, got[9].Before)
	}

	checkNotRun(t, got[10:])
}

func checkNotRun(t *testing.T, got []api.ImproveGolden) {
	t.Helper()

	for _, g := range got {
		if !g.NotRun || g.Before != nil || g.After != nil || g.Input == "" {
			t.Errorf("over ten, and not named as not run: %+v", g)
		}
	}
}

func checkGoldenCalls(t *testing.T, calls []call) {
	t.Helper()

	changed := strings.Replace(prompt, "Build the shop.", "Leave the shop.", 1)

	for i := range 10 {
		input := fmt.Sprintf("What is on shelf %d?", i+1)

		before, after := calls[i], calls[12+i]
		if before != (call{domain.ProviderClaude, opus, prompt, input}) || after != (call{domain.ProviderClaude, opus, changed, input}) {
			t.Errorf("test %d was run as %+v and %+v", i+1, before, after)
		}
	}

	for name, tt := range map[string]struct {
		call  call
		model string
		want  []string
		not   []string
	}{
		"the judge before": {calls[10], sonnet, []string{"Old: What is on shelf 10?", "Tea number 10."}, []string{"PASS", "Tea number 11."}},
		"the writer":       {calls[11], opus, []string{"it sells coffee", "Tea number 1.", "T3: no answer"}, []string{"PASS"}},
		"the judge after":  {calls[22], sonnet, []string{"New: What is on shelf 10?", "Tea number 10."}, []string{"PASS", "Old: "}},
	} {
		if tt.call.model != tt.model {
			t.Errorf("%s is %s", name, tt.call.model)
		}

		for _, want := range tt.want {
			if !strings.Contains(tt.call.prompt, want) {
				t.Errorf("%s was not told %q", name, want)
			}
		}

		for _, not := range tt.not {
			if strings.Contains(tt.call.prompt, not) {
				t.Errorf("%s was told %q", name, not)
			}
		}
	}
}

func TestImprove_GoldenTestsAreRun_Edges(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("ż", domain.MaxOutputBytes)
	llm := shopkeeper(func(call) string { return long }, judgedBefore, goldenBefore, `{"proposals":[]}`)
	b := newBench(t, llm)

	tests := goldenTests(2)
	tests[0].Input = " "

	run := b.ended(t, b.start(t, b.prompted(t, tests...)).ID)

	// One output, a judgement without a word on the test, the judgement, the writer.
	if run.State != api.ImproveClosed || run.Calls != 4 {
		t.Fatalf("run: %s, %d calls: %s", run.State, run.Calls, run.Error)
	}

	if g := run.Golden; !g[0].NotRun || g[1].NotRun || g[1].Before.Answer != api.GoldenFailed || g[1].After != nil {
		t.Errorf("an empty input, and a run with no proposal: %+v", g)
	}

	if out := run.Golden[1].Before.Output; len(out) > domain.MaxOutputBytes || !strings.HasSuffix(out, "[cut here: the output has 32 KB]") || strings.ContainsRune(out, '\uFFFD') {
		t.Errorf("a long output: %d bytes, %q", len(out), out[len(out)-40:])
	}

	if again := llm.seen()[2].prompt; !strings.Contains(again, "it says nothing of the golden tests") {
		t.Errorf("asked again with %q", again[len(again)-200:])
	}
}

func TestImprove_GoldenTestsAreRun_Failed(t *testing.T) {
	t.Parallel()

	llm := &models{answer: func(context.Context, int, call) (string, error) { return "", context.DeadlineExceeded }}
	b := newBench(t, llm)

	run := b.ended(t, b.start(t, b.prompted(t, goldenTests(1)...)).ID)
	if run.State != api.ImproveFailed || !strings.HasPrefix(run.Error, `the golden test "gt-1", before: opus`) {
		t.Fatalf("run: %s %q", run.State, run.Error)
	}
}

const never = "Never prefer coffee."

// instruct adds an instruction to the judge's Order, as an accepted change does.
func (b *bench) instruct(t *testing.T, text string) {
	t.Helper()

	if _, err := b.orders.Update(domain.JudgeOrderID, api.UpdateOrderRequest{Prompt: &text}); err != nil {
		t.Fatal(err)
	}
}

func TestImprove_JudgeCarriesInstructions(t *testing.T) {
	t.Parallel()

	llm := script(judgedBefore, `{"proposals":[]}`, judgedBefore, oneProposal, judgedAfter)
	b := newBench(t, llm)
	b.ended(t, b.start(t, onSpec()).ID)

	order, ok := b.orders.Get(domain.JudgeOrderID)
	if !ok || order.Prompt != domain.JudgePrompt() || order.Version != "v1" || order.Name == "" {
		t.Fatalf("the judge's Order after the first run: %+v", order)
	}

	b.instruct(t, order.Prompt+"\n"+never)
	b.ended(t, b.start(t, onSpec()).ID)

	calls := llm.seen()
	for i, want := range []string{domain.JudgePrompt(), domain.WriterPrompt(), order.Prompt + "\n" + never, domain.WriterPrompt(), order.Prompt + "\n" + never} {
		if calls[i].system != want {
			t.Errorf("call %d had the instructions %q", i+1, calls[i].system)
		}
	}

	b.instruct(t, " ")

	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs", onSpec(), nil); code != http.StatusConflict || !strings.Contains(text, domain.JudgeOrderID) {
		t.Errorf("a judge without instructions: %d %s", code, text)
	}
}

func predicted(t *testing.T, choices ...string) string {
	t.Helper()

	type answer struct {
		Question string `json:"question"`
		Choice   string `json:"choice"`
	}

	var out struct {
		Answers []answer `json:"answers"`
	}

	for i, c := range choices {
		out.Answers = append(out.Answers, answer{fmt.Sprintf("H%d", i+1), c})
	}

	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

func TestImprove_JudgeCarriesInstructions_AndIsChecked(t *testing.T) {
	t.Parallel()

	const line = "Judge what the text says, not what its author may have meant."

	stricter := `{"proposals":[{"old_text":"` + line + `","new_text":"` + line + ` ` + never + `","why":"You chose tea.","cases":["C1"]}]}`
	llm := script(judgedBefore, predicted(t, "A", " a", "a"), stricter, judgedAfter, predicted(t, "A", "B"))
	b := newBench(t, llm)

	// The newest first: H1 is an A, H2 the other A, H3 the B of the bench.
	b.src.decided(t, "held two", "INK-12", "A")
	b.src.decided(t, "held three", "INK-12", "A")

	run := b.ended(t, b.start(t, onPrompt(domain.JudgeOrderID)).ID)
	if run.State != api.ImproveWaiting || run.Calls != 5 || run.Text != domain.JudgePrompt() {
		t.Fatalf("run: %s, %d calls: %s", run.State, run.Calls, run.Error)
	}

	got := run.HeldBackCheck
	if got == nil || got.Of != 3 || got.Rule != 2 || *got.Before != 2 || *got.After != 1 || got.LeftOut != 0 {
		t.Fatalf("the judge on the decisions kept from it: %+v", got)
	}

	calls := llm.seen()
	if calls[1].system != domain.JudgePrompt() || calls[4].system != strings.Replace(domain.JudgePrompt(), line, line+" "+never, 1) || calls[3].system != domain.JudgePrompt() {
		t.Error("the check did not run on the prompt before and after")
	}

	checkPredictionCall(t, calls)
}

func checkPredictionCall(t *testing.T, calls []call) {
	t.Helper()

	for i, c := range calls {
		if check := i == 1 || i == 4; strings.Contains(c.prompt, "Question held") != check {
			t.Errorf("call %d and the decisions kept from the judge: %v", i+1, !check)
		}
	}

	_, asked, _ := strings.Cut(calls[1].prompt, "<questions>")
	asked, _, _ = strings.Cut(asked, "</questions>")

	if want := `{"question":"H3","title":"Question held","body":"Body held","options":[{"key":"A","label":"do it"},{"key":"B","label":"leave it"}]}`; !strings.Contains(asked, want) {
		t.Errorf("asked %s", asked)
	}

	for _, told := range []string{"recommended", "chosen", "kind"} {
		if strings.Contains(asked, told) {
			t.Errorf("the judge was told what was %s", told)
		}
	}

	if !strings.Contains(calls[1].prompt, "Question two") {
		t.Error("the judge has none of the earlier decisions to go by")
	}
}

func TestImprove_JudgeCarriesInstructions_NothingHeldBack(t *testing.T) {
	t.Parallel()

	llm := script(judgedBefore, `{"proposals":[]}`)
	b := newBench(t, llm)
	b.src.events = nil
	b.src.decided(t, "one", "INK-9", "B")

	if run := b.ended(t, b.start(t, onPrompt(domain.JudgeOrderID)).ID); run.State != api.ImproveClosed || run.HeldBackCheck != nil {
		t.Fatalf("run: %+v", run)
	}
}
