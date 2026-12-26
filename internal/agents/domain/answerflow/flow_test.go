package answerflow_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/answerflow"
)

func TestEvolve_Transitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		from answerflow.Step
		on   answerflow.Event
		want answerflow.Step
		ok   bool
	}{
		{"requested", answerflow.None, answerflow.IntentRecorded, answerflow.Requested, true},
		{"attempt", answerflow.Requested, answerflow.AttemptStarted, answerflow.Attempting, true},
		{"delivered", answerflow.Attempting, answerflow.EffectDone, answerflow.Delivered, true},
		{"failed", answerflow.Attempting, answerflow.EffectFailed, answerflow.Failed, true},
		{"queue full fails before an attempt", answerflow.Requested, answerflow.EffectFailed, answerflow.Failed, true},
		{"unknown after restart", answerflow.Attempting, answerflow.EffectUnknown, answerflow.NeedsReview, true},
		{"a second intent for the same step is refused", answerflow.Requested, answerflow.IntentRecorded, answerflow.Requested, false},
		{"no attempt after delivery", answerflow.Delivered, answerflow.AttemptStarted, answerflow.Delivered, false},
		{"no result without an intent", answerflow.None, answerflow.EffectDone, answerflow.None, false},
		{"terminal steps stay put", answerflow.Failed, answerflow.EffectDone, answerflow.Failed, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := answerflow.Evolve(tc.from, tc.on)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("Evolve(%s, %s) = %s, %v; want %s, %v", tc.from, tc.on, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestDecideRecovery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		step         answerflow.Step
		outcomeKnown bool
		want         answerflow.Action
	}{
		{"never started runs once", answerflow.Requested, false, answerflow.RunEffect},
		{"never started but already answered is only closed", answerflow.Requested, true, answerflow.CloseAsDone},
		{"attempted and answered is only closed", answerflow.Attempting, true, answerflow.CloseAsDone},
		{"attempted without an answer needs the owner", answerflow.Attempting, false, answerflow.AskOwner},
		{"finished is left alone", answerflow.Delivered, false, answerflow.Nothing},
		{"failed is left alone", answerflow.Failed, false, answerflow.Nothing},
		{"needs review is left alone", answerflow.NeedsReview, false, answerflow.Nothing},
		{"no flow is left alone", answerflow.None, false, answerflow.Nothing},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := answerflow.DecideRecovery(tc.step, tc.outcomeKnown); got != tc.want {
				t.Fatalf("DecideRecovery(%s, %v) = %s, want %s", tc.step, tc.outcomeKnown, got, tc.want)
			}
		})
	}
}

func TestPlanGroups_GroupsQuestionsByTargetInFirstSeenOrder(t *testing.T) {
	t.Parallel()

	type ref = string

	ids := []string{"q1", "q2", "q3", "q4"}
	target := map[string]ref{"q1": "rexA", "q2": "rexB", "q3": "rexA"} // q4 has nobody to wake

	groups := answerflow.PlanGroups(ids, func(id string) (string, bool) { r, ok := target[id]; return r, ok })

	if len(groups) != 2 {
		t.Fatalf("groups = %+v, want 2", groups)
	}

	if groups[0].Target != "rexA" || len(groups[0].QuestionIDs) != 2 || groups[1].Target != "rexB" {
		t.Fatalf("groups = %+v", groups)
	}

	if again := answerflow.PlanGroups(ids, func(id string) (string, bool) { r, ok := target[id]; return r, ok }); again[0].Target != groups[0].Target {
		t.Fatal("grouping is not deterministic")
	}
}
