package domain_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/orders/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// The hash of an id decides which specs are held back: INK-12 is, the others are not.
const (
	specTarget = "INK-2"
	specOther  = "INK-9"
	specHeld   = "INK-12"

	optKey   = "key"
	optLabel = "label"
)

const fieldQuestionID = "question_id"

// history is an event log in the making.
type history struct {
	t      *testing.T
	events []eventlog.Envelope
}

func (h *history) add(kind, subject string, data any) string {
	h.t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		h.t.Fatal(err)
	}

	id := fmt.Sprintf("E%d", len(h.events)+1)
	h.events = append(h.events, eventlog.Envelope{
		ID: id, Type: kind, Project: "demo", Subject: subject, Rev: 1, Data: raw,
		At: time.Date(2026, 12, 1, 12, len(h.events), 0, 0, time.UTC),
	})

	return id
}

func (h *history) ask(id, spec, round string, options ...map[string]any) {
	h.t.Helper()

	q := map[string]any{"kind": "decision", "title": "Question " + id, "body": "Body " + id, "options": options}
	if spec != "" {
		q["spec_id"] = spec
	}

	if round != "" {
		q["round_id"] = round
	}

	h.add("QuestionAsked", "question/"+id, map[string]any{"question": q, "content_hash": id})
}

func (h *history) answer(id string, fields map[string]any, words string) {
	h.t.Helper()

	wrapped := map[string]any{}
	for k, v := range fields {
		wrapped[k] = map[string]any{"kind": k, "value": v, "confidence": 1}
	}

	h.add("AnswerConfirmed", "question/"+id, map[string]any{fieldQuestionID: id, "fields": wrapped, "words": words})
}

func (h *history) step(spec, step string) {
	h.t.Helper()
	h.add("SpecChanged", "spec/"+spec, map[string]any{"spec_id": spec, "step": step})
}

func (h *history) book() *domain.CaseBook {
	h.t.Helper()

	book := domain.NewCaseBook()
	for _, e := range h.events {
		if err := book.Apply(e); err != nil {
			h.t.Fatal(err)
		}
	}

	return book
}

func twoOptions() []map[string]any {
	return []map[string]any{{optKey: "A", optLabel: "First", "recommended": true}, {optKey: "B", optLabel: "Second"}}
}

func choice(key string) map[string]any { return map[string]any{"choice": key} }

func kinds(cases []domain.Case) map[string]string {
	out := map[string]string{}
	for _, c := range cases {
		out[c.ID] = c.Kind
	}

	return out
}

func TestCases_KindsAndHoldBack(t *testing.T) {
	t.Parallel()

	if !domain.HeldBack(specHeld) || domain.HeldBack(specOther) || domain.HeldBack(specTarget) || domain.HeldBack("") {
		t.Fatal("the specs of this test are not held back as it says")
	}

	t.Run("six kinds", casesSixKinds)
	t.Run("only what may be sent", casesOnlyWhatMayBeSent)
	t.Run("a new answer joins", casesNewAnswerJoins)
}

func casesSixKinds(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.ask("rec", specOther, "r1", twoOptions()...)
	h.answer("rec", choice("A"), "")
	h.ask("other", specOther, "r1", twoOptions()...)
	h.answer("other", choice("B"), "second, because of the cost")
	h.ask("norec", specOther, "r1", map[string]any{optKey: "A", optLabel: "One"}, map[string]any{optKey: "B", optLabel: "Two"})
	h.answer("norec", choice("B"), "")
	h.ask("nochoice", "", "", twoOptions()...)
	h.answer("nochoice", map[string]any{"clarify": "what do you mean?"}, "what do you mean?")
	h.ask("stamp", specOther, "")
	h.answer("stamp", map[string]any{"stamp": true}, "")
	h.ask("both", specOther, "", twoOptions()...)
	h.answer("both", map[string]any{"choice": "A", "stamp": true}, "")
	rejected := h.add("ProposalDecided", "spec/"+specOther, domain.ProposalDecided{
		SpecID: specOther, Decision: domain.DecisionRejected, Reason: "too long", OldText: "old", NewText: "new", Why: "shorter",
	})
	h.add("ProposalDecided", "spec/"+specOther, domain.ProposalDecided{SpecID: specOther, Decision: domain.DecisionAccepted})
	h.ask("open", specOther, "", twoOptions()...)

	got := h.book().Select(specTarget)
	want := map[string]string{
		"rec": domain.CaseRecommended, "other": domain.CaseOther, "norec": domain.CaseNoRecommendation,
		"nochoice": domain.CaseNoChoice, "stamp": domain.CaseStamp, "both": domain.CaseRecommended,
		rejected: domain.CaseRejected,
	}

	if fmt.Sprint(kinds(got.Cases)) != fmt.Sprint(want) {
		t.Fatalf("kinds = %v, want %v", kinds(got.Cases), want)
	}

	for _, c := range got.Cases {
		if c.ID == "other" && (!strings.Contains(c.Line(), "because of the cost") || !strings.Contains(c.Line(), `"chosen":"B"`)) {
			t.Errorf("the owner's words or choice are not in what the judge reads: %s", c.Line())
		}

		if c.ID == rejected && !strings.Contains(c.Line(), "too long") {
			t.Errorf("the reason of a rejection is not in what the judge reads: %s", c.Line())
		}
	}
}

func casesOnlyWhatMayBeSent(t *testing.T) {
	t.Parallel()

	h := &history{t: t}

	for i := range 5 {
		id := fmt.Sprintf("o%d", i)
		h.ask(id, specOther, "r1", twoOptions()...)
		h.answer(id, choice("B"), "")
	}

	h.ask("waiver", specOther, "", twoOptions()...)
	h.add("CheckWaiverAsked", "spec/"+specOther, map[string]any{"spec_id": specOther, fieldQuestionID: "waiver"})
	h.answer("waiver", choice("B"), "")
	h.ask("own", specTarget, "", twoOptions()...)
	h.answer("own", choice("B"), "")
	h.ask("held", specHeld, "", twoOptions()...)
	h.answer("held", choice("B"), "")
	h.add("ProposalDecided", "spec/"+specHeld, domain.ProposalDecided{SpecID: specHeld, Decision: domain.DecisionRejected})

	book := h.book()

	got := book.Select(specTarget)
	if len(got.Cases) != 5 || got.LeftOut != 0 || got.HeldBack != 2 {
		t.Fatalf("cases = %v, left out %d, held back %d; want the five others, 0 and 2", kinds(got.Cases), got.LeftOut, got.HeldBack)
	}

	if held := book.HeldBack().Cases; len(held) != 1 || held[0].ID != "held" || held[0].Ref != "H1" {
		t.Fatalf("held back for the judge's check = %v, want the one answer", kinds(held))
	}

	// A spec's own rejected changes are news to its next run, held back or not.
	if own := book.Select(specHeld); len(own.Cases) != 7 || own.Cases[0].Kind != domain.CaseRejected {
		t.Fatalf("a run on the held-back spec gets %v, want its rejection, the five and the target's", kinds(own.Cases))
	}
}

func casesNewAnswerJoins(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.ask("one", "", "", twoOptions()...)

	book := h.book()
	if got := book.Select(specTarget); len(got.Cases) != 0 {
		t.Fatalf("an unanswered question is a case: %v", kinds(got.Cases))
	}

	h.answer("one", choice("A"), "")

	if err := book.Apply(h.events[len(h.events)-1]); err != nil {
		t.Fatal(err)
	}

	if got := book.Select(specTarget); len(got.Cases) != 1 || got.Cases[0].Ref != "C1" {
		t.Fatalf("cases after the answer = %+v", got.Cases)
	}
}

func TestCases_LimitsSayWhatIsLeftOut(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.ask("first", specOther, "", twoOptions()...)
	h.answer("first", choice("B"), "")

	for i := range 70 {
		id := fmt.Sprintf("r%02d", i)
		h.ask(id, specOther, "", twoOptions()...)
		h.answer(id, choice("A"), "")
	}

	got := h.book().Select(specTarget)
	if len(got.Cases) != domain.MaxCases || got.LeftOut != 11 {
		t.Fatalf("%d cases, %d left out; want %d and 11", len(got.Cases), got.LeftOut, domain.MaxCases)
	}

	if got.Cases[0].ID != "first" || got.Cases[1].ID != "r69" || got.Cases[1].Ref != "C2" {
		t.Fatalf("order = %s, %s; want the one against the recommendation, then the newest", got.Cases[0].ID, got.Cases[1].ID)
	}

	h.ask("big", specOther, "", twoOptions()...)
	h.answer("big", choice("B"), strings.Repeat("ł", domain.MaxCaseBytes/2))

	got = h.book().Select(specTarget)
	if _, ok := kinds(got.Cases)["big"]; ok || got.LeftOut != 12 {
		t.Fatalf("a case over the budget was sent, or not counted: left out %d", got.LeftOut)
	}

	total := 0
	for _, c := range got.Cases {
		total += len(c.Line()) + 1
	}

	if total > domain.MaxCaseBytes {
		t.Fatalf("%d bytes of cases, limit %d", total, domain.MaxCaseBytes)
	}
}

func TestRounds_ByActor(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.step(specOther, "analyst")
	h.ask("a1", specOther, "an-r1", twoOptions()...)
	h.ask("a2", specOther, "an-r1", twoOptions()...)
	h.step(specOther, "architect")
	h.ask("b1", specOther, "ar-r1", twoOptions()...)
	h.ask("waiver", specOther, "", twoOptions()...)
	h.add("CheckWaiverAsked", "spec/"+specOther, map[string]any{fieldQuestionID: "waiver"})
	h.ask("gone", specOther, "ar-r0", twoOptions()...)
	h.add("QuestionWithdrawn", "question/gone", map[string]any{})
	h.step(specOther, "developer")
	h.ask("b2", specOther, "ar-r1", twoOptions()...) // the round began with the architect
	h.step(specOther, "architect")
	h.ask("b3", specOther, "ar-r2", twoOptions()...)

	// Nobody knows who was at work on this one. Two questions asked together are
	// one round, and one after the answer is another.
	h.ask("c1", specHeld, "", twoOptions()...)
	h.ask("c2", specHeld, "", twoOptions()...)
	h.answer("c1", choice("A"), "")
	h.ask("c3", specHeld, "", twoOptions()...)
	h.ask("nospec", "", "", twoOptions()...)

	got := h.book().Rounds()
	want := api.QuestionRounds{Specs: 2, Extra: []api.ActorRounds{
		{Actor: "architect", Extra: 1}, {Actor: domain.ActorUnknown, Extra: 1}, {Actor: "analyst", Extra: 0},
	}}

	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rounds = %+v, want %+v", got, want)
	}
}

// Only an answer in the round that is open ends it.
func TestRounds_WhatEndsAnUnnamedRound(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		between func(h *history)
		extra   int
	}{
		"nothing": {func(*history) {}, 0},
		"the answer to a waiver": {func(h *history) {
			h.ask("waiver", specOther, "", twoOptions()...)
			h.add("CheckWaiverAsked", "spec/"+specOther, map[string]any{fieldQuestionID: "waiver"})
			h.answer("waiver", choice("A"), "")
		}, 0},
		"an answer in a round with a name": {func(h *history) {
			h.ask("named", specOther, "an-r1", twoOptions()...)
			h.answer("named", choice("A"), "")
		}, 1}, // that round itself
		"an answer in the round": {func(h *history) { h.answer("one", choice("A"), "") }, 1},
		"a second answer in a round that is over": {func(h *history) {
			h.answer("one", choice("A"), "")
			h.ask("two", specOther, "", twoOptions()...)
			h.answer("one", choice("B"), "")
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := &history{t: t}
			h.step(specOther, "analyst")

			h.ask("one", specOther, "", twoOptions()...)
			tt.between(h)
			h.ask("last", specOther, "", twoOptions()...)

			if got := h.book().Rounds(); len(got.Extra) != 1 || got.Extra[0].Extra != tt.extra {
				t.Fatalf("rounds = %+v, want %d more", got, tt.extra)
			}
		})
	}
}

// The answer to one actor does not end the round of another, nor the same actor's at another spec.
func TestRounds_UnnamedRoundIsOfOneActor(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.step(specOther, "analyst")
	h.ask("a1", specOther, "", twoOptions()...)
	h.step(specOther, "architect")
	h.ask("b1", specOther, "", twoOptions()...)
	h.answer("a1", choice("A"), "")
	h.ask("b2", specOther, "", twoOptions()...)
	h.step(specOther, "analyst")
	h.ask("a2", specOther, "", twoOptions()...)

	h.step(specTarget, "analyst")
	h.ask("t1", specTarget, "", twoOptions()...)
	h.step(specHeld, "analyst")
	h.ask("h1", specHeld, "", twoOptions()...)
	h.answer("h1", choice("A"), "")
	h.ask("t2", specTarget, "", twoOptions()...)

	got := h.book().Rounds()
	want := []api.ActorRounds{{Actor: "analyst", Extra: 1}, {Actor: "architect", Extra: 0}}

	if !slices.Equal(got.Extra, want) {
		t.Fatalf("rounds = %+v, want %+v", got.Extra, want)
	}
}

func TestCases_SpecFromItsPath(t *testing.T) {
	t.Parallel()

	h := &history{t: t}
	h.add("QuestionAsked", "question/p", map[string]any{"question": map[string]any{
		"title": "By path", "options": twoOptions(), "spec": map[string]any{"path": "docs/specs/INK-12-some-name.md"},
	}})
	h.answer("p", choice("A"), "")

	if got := h.book().Select(specTarget); len(got.Cases) != 0 || got.HeldBack != 1 {
		t.Fatalf("the spec of the path was not read: %+v", got)
	}
}
