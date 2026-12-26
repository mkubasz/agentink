// Package answerflow is the answer delivery process manager of ADR 0053: a
// small, pure state machine over the life of one wake-up (an intent in the
// outbox, an attempt, a result) and the decision of what a restart must do
// with what it finds. It does no I/O; deliveranswer drives it.
//
//	None -> Requested -> Attempting -> Delivered
//	                  \            \-> Failed
//	                   \            \-> NeedsReview   (the process ended mid-attempt)
//	                    \-> Failed                    (no queue room, no target)
package answerflow

// Step is where one wake-up stands.
type Step string

// The steps of a wake-up.
const (
	None        Step = ""
	Requested   Step = "requested"    // the intent is written, the effect has not started
	Attempting  Step = "attempting"   // the effect started; its result is not written
	Delivered   Step = "delivered"    // the agent was woken
	Failed      Step = "failed"       // it was not; the owner can send it again
	NeedsReview Step = "needs-review" // an attempt without a result after a restart
)

// Event is what happens to a wake-up.
type Event string

// The events of a wake-up, one for each outbox event and each outcome.
const (
	IntentRecorded Event = "intent-recorded"
	AttemptStarted Event = "attempt-started"
	EffectDone     Event = "effect-done"
	EffectFailed   Event = "effect-failed"
	EffectUnknown  Event = "effect-unknown"
)

// Evolve is the transition function. It returns false and the unchanged step
// for an event that does not fit, so a replayed or duplicated event is inert.
func Evolve(s Step, ev Event) (Step, bool) {
	switch {
	case s == None && ev == IntentRecorded:
		return Requested, true
	case s == Requested && ev == AttemptStarted:
		return Attempting, true
	case s == Requested && ev == EffectFailed:
		return Failed, true
	case s == Attempting && ev == EffectDone:
		return Delivered, true
	case s == Attempting && ev == EffectFailed:
		return Failed, true
	case s == Attempting && ev == EffectUnknown:
		return NeedsReview, true
	default:
		return s, false
	}
}

// Action is what a restart does with a wake-up it found.
type Action string

// The actions of a restart.
const (
	Nothing     Action = "nothing"
	RunEffect   Action = "run-effect"    // the effect never started: run it once
	CloseAsDone Action = "close-as-done" // the owner's view already has the result: only close the intent
	AskOwner    Action = "ask-owner"     // an attempt without a result: do not repeat it, let the owner decide
)

// DecideRecovery says what to do after a restart. outcomeKnown tells that the
// delivered or failed event for the question is already in the log.
func DecideRecovery(s Step, outcomeKnown bool) Action {
	switch s {
	case Requested:
		if outcomeKnown {
			return CloseAsDone
		}

		return RunEffect
	case Attempting:
		if outcomeKnown {
			return CloseAsDone
		}

		return AskOwner
	case None, Delivered, Failed, NeedsReview:
		return Nothing
	}

	return Nothing
}

// Group is the questions one target is woken for in one prompt.
type Group[T comparable] struct {
	Target      T
	QuestionIDs []string
}

// PlanGroups groups question IDs by their target, in the order each target
// first appears, and leaves out the questions nobody here wakes for. The order
// is stable, so the key of each group (event ID and position) is too.
func PlanGroups[T comparable](ids []string, targetOf func(id string) (T, bool)) []Group[T] {
	var groups []Group[T]

	index := map[T]int{}

	for _, id := range ids {
		target, ok := targetOf(id)
		if !ok {
			continue
		}

		i, seen := index[target]
		if !seen {
			i = len(groups)
			index[target] = i
			groups = append(groups, Group[T]{Target: target})
		}

		groups[i].QuestionIDs = append(groups[i].QuestionIDs, id)
	}

	return groups
}
