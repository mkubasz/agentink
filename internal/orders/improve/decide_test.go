package improve_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	accept = "accept"
	reject = "reject"

	coffeeTitle = "# Coffee"
	leaveNow    = "You chose to leave it."
)

// proposals is a writer's answer with these changes, each with the case C1.
func proposals(t *testing.T, changes ...change) string {
	t.Helper()

	for i := range changes {
		changes[i].Cases = []string{"C1"}
	}

	raw, err := json.Marshal(map[string]any{"proposals": changes})
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

// waiting is a run with these changes that waits for the owner.
func waiting(t *testing.T, changes ...change) (*bench, api.ImproveRun) {
	t.Helper()

	b := newBench(t, script(judgedBefore, proposals(t, changes...), judgedAfter))

	return b, b.ended(t, b.start(t, onSpec()).ID)
}

// settle decides one change and returns the run after it.
func (b *bench) settle(t *testing.T, run api.ImproveRun, n int, how string, body any) api.ImproveRun {
	t.Helper()

	var got api.ImproveRunResponse
	if code, text := b.do(t, http.MethodPost, fmt.Sprintf("/v1/improve/runs/%s/proposals/%d/%s", run.ID, n, how), body, &got); code != http.StatusOK {
		t.Fatalf("%s %d: %d %s", how, n, code, text)
	}

	return got.Run
}

func (b *bench) refuse(t *testing.T, run api.ImproveRun, n any, how string, code int, want string) {
	t.Helper()

	got, text := b.do(t, http.MethodPost, fmt.Sprintf("/v1/improve/runs/%s/proposals/%v/%s", run.ID, n, how), nil, nil)
	if got != code || !strings.Contains(text, want) {
		t.Errorf("%s %v: got %d %s, want %d %s", how, n, got, text, code, want)
	}
}

func states(run api.ImproveRun) string {
	var out []string
	for _, p := range run.Proposals {
		out = append(out, p.State)
	}

	return run.State + ": " + strings.Join(out, " · ")
}

func TestImprove_DecideAndApply(t *testing.T) {
	t.Parallel()

	b, run := waiting(t,
		change{OldText: buildShop, NewText: leaveShop, Why: leaveNow},
		change{OldText: testShop, NewText: tryShop, Why: because}, change{OldText: teaTitle, NewText: coffeeTitle, Why: because})

	run = b.settle(t, run, 1, accept, nil)
	if want := strings.Replace(specText, buildShop, leaveShop, 1); b.src.text != want || states(run) != "waiting: accepted · open · open" {
		t.Fatalf("%s\n%s", states(run), b.src.text)
	}

	b.refuse(t, run, 1, accept, http.StatusConflict, "accepted already")
	b.refuse(t, run, 1, reject, http.StatusConflict, "accepted already")

	// The second goes into the text that the first one made.
	run = b.settle(t, run, 2, accept, nil)
	if !strings.Contains(b.src.text, "Leave the shop.\nTry the shop.") {
		t.Fatalf("the text:\n%s", b.src.text)
	}

	run = b.settle(t, run, 3, reject, api.RejectProposalRequest{Reason: " It is tea. "})
	if states(run) != "closed: accepted · accepted · rejected" || run.Proposals[2].Reason != "It is tea." || !strings.Contains(b.src.text, teaTitle) {
		t.Fatalf("%s, %+v", states(run), run.Proposals[2])
	}

	if stored := b.read(t, run.ID); states(stored) != states(run) || stored.Text != specText {
		t.Errorf("stored: %+v", stored)
	}

	b.checkDecided(t, run)
}

// checkDecided reads the owner's three decisions in the log.
func (b *bench) checkDecided(t *testing.T, run api.ImproveRun) {
	t.Helper()

	var got []domain.ProposalDecided

	for _, e := range b.src.events {
		if e.Type != domain.EventProposalDecided {
			continue
		}

		if e.Subject != "spec/"+specID || e.Project != project || e.Validate() != nil {
			t.Errorf("event: %+v, %v", e, e.Validate())
		}

		var d domain.ProposalDecided
		if err := json.Unmarshal(e.Data, &d); err != nil {
			t.Fatal(err)
		}

		got = append(got, d)
	}

	if len(got) != 3 || got[0].Decision != domain.DecisionAccepted || got[0].Reason != "" ||
		got[2] != (domain.ProposalDecided{
			RunID: run.ID, Proposal: 3, Decision: domain.DecisionRejected, Reason: "It is tea.", SpecID: specID,
			OldText: teaTitle, NewText: coffeeTitle, Why: because,
		}) {
		t.Errorf("decided: %+v", got)
	}

	book, err := b.src.Cases(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}

	rejected := func(c domain.Case) bool { return c.Kind == domain.CaseRejected }
	if chosen := book.Select("INK-8"); !slices.ContainsFunc(chosen.Cases, rejected) {
		t.Errorf("a rejected change is no case: %+v", chosen.Cases)
	}
}

// A long change is not written to the log whole: refused ones are read again by
// every later run, in the place of the owner's other decisions.
func TestImprove_DecideAndApply_LongTexts(t *testing.T) {
	t.Parallel()

	was := strings.Repeat("ż", 4000) + " The door is red." + strings.Repeat(" The cup is blue.", 400)
	now := strings.Replace(was, "door is red", "door is green", 1)

	b := newBench(t, script(judgedBefore, proposals(t, change{OldText: was, NewText: now, Why: strings.Repeat("because ", 400)}), judgedAfter))
	b.src.text = strings.Replace(specText, teaTitle, teaTitle+"\n\n"+was, 1)

	run := b.settle(t, b.ended(t, b.start(t, onSpec()).ID), 1, reject, nil)
	if run.Proposals[0].OldText != was || run.Proposals[0].NewText != now {
		t.Error("the run itself keeps the whole texts")
	}

	book, err := b.src.Cases(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}

	cases := book.Select("INK-8").Cases

	i := slices.IndexFunc(cases, func(c domain.Case) bool { return c.Kind == domain.CaseRejected })
	if i < 0 {
		t.Fatalf("no refused change: %+v", cases)
	}

	if why := cases[i].Why; len(why) > 700 || !strings.HasSuffix(why, "…") {
		t.Errorf("the reason has %d bytes: %s", len(why), why)
	}

	for text, want := range map[string]string{cases[i].OldText: "The door is red.", cases[i].NewText: "The door is green."} {
		if len(text) > domain.MaxDecidedBytes || !strings.Contains(text, want) || !strings.HasSuffix(text, "KB]") || strings.ContainsRune(text, '\uFFFD') {
			t.Errorf("%d bytes, want %q in it and a word on the cut: %s", len(text), want, text)
		}
	}
}

func TestImprove_DecideAndApply_TextChanged(t *testing.T) {
	t.Parallel()

	b, run := waiting(t, change{OldText: buildShop, NewText: leaveShop, Why: because}, change{OldText: testShop, NewText: tryShop, Why: because})

	b.settle(t, run, 1, accept, nil)

	b.src.text = strings.Replace(b.src.text, "online", "by post", 1)
	by := b.src.text

	b.refuse(t, run, 2, accept, http.StatusConflict, "the text has changed since this run")

	if b.src.text != by || states(b.read(t, run.ID)) != "waiting: accepted · open" {
		t.Fatalf("%s\n%s", states(b.read(t, run.ID)), b.src.text)
	}

	if run = b.settle(t, run, 2, reject, nil); states(run) != "closed: accepted · rejected" {
		t.Fatalf("a change can be rejected on any text: %s", states(run))
	}
}

func TestImprove_DecideAndApply_WhatCannotBeDecided(t *testing.T) {
	t.Parallel()

	b, run := waiting(t, change{OldText: testShop, NewText: tryShop, Why: because}, change{OldText: teaTitle, NewText: coffeeTitle, Why: because})

	b.refuse(t, run, 3, accept, http.StatusNotFound, "change 3")
	b.refuse(t, run, "x", accept, http.StatusBadRequest, "number")
	b.refuse(t, api.ImproveRun{ID: "imp-none"}, 1, accept, http.StatusNotFound, "imp-none")

	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs/"+run.ID+"/proposals/1/reject",
		api.RejectProposalRequest{Reason: strings.Repeat("ą", 2001)}, nil); code != http.StatusBadRequest || !strings.Contains(text, "at most 2000") {
		t.Errorf("a long reason: %d %s", code, text)
	}

	if code, text := b.do(t, http.MethodPost, "/v1/improve/runs/"+run.ID+"/stop", nil, nil); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, text)
	}

	b.refuse(t, run, 1, accept, http.StatusConflict, "the run is closed")

	if b.src.text != specText {
		t.Fatalf("the text:\n%s", b.src.text)
	}
}

// The log fails after the text is written: the run must not offer the change again.
func TestImprove_DecideAndApply_LogFails(t *testing.T) {
	t.Parallel()

	b, run := waiting(t, change{OldText: testShop, NewText: tryShop, Why: because}, change{OldText: teaTitle, NewText: coffeeTitle, Why: because})
	b.src.down = errors.New("the disk is full")

	b.refuse(t, run, 2, reject, http.StatusInternalServerError, "the disk is full")
	b.refuse(t, run, 1, accept, http.StatusInternalServerError, "the change is written, but")

	if got := b.read(t, run.ID); states(got) != "waiting: accepted · open" || !strings.Contains(b.src.text, tryShop) {
		t.Fatalf("%s\n%s", states(got), b.src.text)
	}
}

func TestAccept_WhatCannotApplyAnyMore(t *testing.T) {
	t.Parallel()

	run := api.ImproveRun{Kind: api.ImproveSpec, State: api.ImproveWaiting, Proposals: []api.ImproveProposal{
		{N: 1, State: api.ProposalOpen, OldText: testShop, NewText: tryShop},
		{N: 2, State: api.ProposalOpen, OldText: "Test", NewText: "Prove"},
		{N: 4, State: api.ProposalOpen, OldText: "Sell", NewText: "Give"},
	}}

	domain.Accept(&run, 1, domain.Target{Text: "Sell tea.\nTry the shop.\n", Hash: "now"})

	if states(run) != "waiting: accepted · cannot apply · open" || run.Hash != "now" || !strings.Contains(run.Proposals[1].Reason, "exactly once") {
		t.Fatalf("%s, %+v", states(run), run)
	}

	domain.Accept(&run, 4, domain.Target{Text: "Give tea.\n"})

	if states(run) != "closed: accepted · cannot apply · accepted" {
		t.Fatal(states(run))
	}
}

func TestImprove_DecideAndApply_Prompt(t *testing.T) {
	t.Parallel()

	b := newBench(t, shopkeeper(sells, goldenBefore, proposals(t,
		change{OldText: buildShop, NewText: leaveShop, Why: leaveNow},
		change{OldText: "You run a shop.", NewText: "You run a tea shop.", Why: because},
		change{OldText: "You run", NewText: "We run", Why: because}), goldenAfter))
	req := b.prompted(t)

	first, _ := b.orders.Get(promptID)
	run := b.ended(t, b.start(t, req).ID)

	run = b.settle(t, run, 1, accept, nil)

	made, _ := b.orders.Get(promptID)
	if made.Prompt != "You run a shop.\nLeave the shop." || made.Version == first.Version || run.Version != made.Version || made.Score != 0 {
		t.Fatalf("after the first: %+v", made)
	}

	if len(made.History) != len(first.History)+1 || made.History[0].Note != "Improvement, change 1: You chose to leave it." {
		t.Fatalf("history: %+v", made.History)
	}

	run = b.settle(t, run, 3, accept, nil)

	b.checkSameVersion(t, made)

	if states(run) != "closed: accepted · cannot apply · accepted" {
		t.Fatal(states(run))
	}

	if e := b.src.events[len(b.src.events)-1]; e.Subject != "project/"+project || !strings.Contains(string(e.Data), `"order_id":"`+promptID) || e.Validate() != nil {
		t.Errorf("event: %+v", e)
	}
}

// checkSameVersion expects both accepted changes in the version of the first one.
func (b *bench) checkSameVersion(t *testing.T, made api.Order) {
	t.Helper()

	now, _ := b.orders.Get(promptID)
	if now.Version != made.Version || now.Prompt != "We run a shop.\nLeave the shop." || len(now.History) != len(made.History) ||
		now.History[0].Note != "Improvement, change 1: You chose to leave it.; change 3: why" {
		t.Fatalf("after the second: %+v", now)
	}
}

func TestImprove_DecideAndApply_PromptChanged(t *testing.T) {
	t.Parallel()

	b := newBench(t, shopkeeper(sells, goldenBefore, oneProposal, goldenAfter))
	req := b.prompted(t)
	run := b.ended(t, b.start(t, req).ID)

	kind := prompt + "\nBe kind."

	if _, err := b.orders.Update(promptID, api.UpdateOrderRequest{Prompt: &kind}); err != nil {
		t.Fatal(err)
	}

	b.refuse(t, run, 1, accept, http.StatusConflict, "the text has changed since this run")

	if now, _ := b.orders.Get(promptID); now.Prompt != kind {
		t.Fatalf("the prompt: %q", now.Prompt)
	}

	if err := b.orders.Delete(promptID); err != nil {
		t.Fatal(err)
	}

	b.refuse(t, run, 1, accept, http.StatusNotFound, promptID)
}

func TestImprove_DecideAndApply_JudgeOfTheNextRun(t *testing.T) {
	t.Parallel()

	const (
		was = "respected"
		now = "Never guess what the owner meant."
	)

	predicted := `{"answers":[{"question":"H1","choice":"A"}]}`
	old := strings.SplitN(domain.JudgePrompt(), "\n", 2)[0]
	llm := script(judgedBefore, predicted, proposals(t, change{OldText: old, NewText: old + " " + now, Why: because}), judgedAfter, predicted,
		judgedBefore, `{"proposals":[]}`)
	b := newBench(t, llm)

	if _, err := b.orders.Judge(); err != nil {
		t.Fatal(err)
	}

	run := b.ended(t, b.start(t, onPrompt(domain.JudgeOrderID)).ID)
	if run.State != api.ImproveWaiting {
		t.Fatalf("run: %s %s", run.State, run.Error)
	}

	b.settle(t, run, 1, accept, nil)
	b.ended(t, b.start(t, onSpec()).ID)

	calls := llm.seen()
	if strings.Contains(calls[0].system, now) || !strings.Contains(calls[5].system, now) || !strings.Contains(calls[5].system, was) {
		t.Errorf("the judge of the next run: %q", calls[5].system)
	}
}
