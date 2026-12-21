package agy

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

type wantRec struct{ kind, text string }

func assertRecs(t *testing.T, step string, got []api.MissionActivity, want []wantRec) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("%s: got %+v, want %+v", step, got, want)
	}

	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Text == nil || got[i].Text.Text != w.text || got[i].At.IsZero() {
			t.Fatalf("%s record %d: got %+v, want %+v", step, i, got[i], w)
		}
	}
}

// An agy root transcript the way INK-23's ran: the owner's prompt, a planner
// step that only calls tools, a reply written while a subagent still works
// (the Stop that follows is not fully idle), the subagent's SYSTEM_MESSAGE
// waking the agent up, and the turn's last reply.
const (
	agyTranscriptPrompt = `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-21T11:23:00Z","content":"/spec INK-23 subagents"}
`
	agyTranscriptTools = `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-21T11:23:01Z","content":null}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-21T11:23:02Z","content":"Created the following subagent"}
`
	agyTranscriptBusyReply = `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-21T11:27:33Z","content":"Architect started; I will run the critic after it."}
`
	agyTranscriptWakeUp = `{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-21T11:34:31Z","content":"<SYSTEM_MESSAGE> Phase A written </SYSTEM_MESSAGE>"}
`
	agyTranscriptStreaming = `{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"RUNNING","created_at":"2026-12-21T11:34:40Z","content":"Archi"}
`
	agyTranscriptFinal = `{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-21T11:34:48Z","content":"Architect wrote Work; the critic runs now."}
`
)

func TestAgyNewMessages(t *testing.T) {
	t.Parallel()

	steps := []struct {
		name, written string
		finalStop     bool
		want          []wantRec
		next          int
	}{
		// No state yet: start at the owner's prompt.
		{"prompt only", agyTranscriptPrompt, false, nil, 0},
		// A planner step without words sends nothing but is covered.
		{"tool calls", agyTranscriptTools, false, nil, 2},
		// A reply before a busy Stop is the agent's words, not turn_end's.
		{"busy reply", agyTranscriptBusyReply, false, []wantRec{{api.ActivityAssistantMessage, "Architect started; I will run the critic after it."}}, 3},
		{"wake-up", agyTranscriptWakeUp, false, nil, 4},
		// A planner step still being written waits for a later hook.
		{"streaming", agyTranscriptStreaming, false, nil, 4},
		// The turn's last reply at a fully idle Stop is turn_end's.
		{"final reply", agyTranscriptFinal, true, nil, 5},
	}

	var buf string

	last, hasLast := 0, false

	for _, s := range steps {
		buf += s.written

		got, next, ok := newMessages(transcriptLines([]byte(buf)), last, hasLast, s.finalStop)
		assertRecs(t, s.name, got, s.want)

		if !ok || next != s.next {
			t.Fatalf("%s: next = %d (%v), want %d", s.name, next, ok, s.next)
		}

		last, hasLast = next, true
	}

	// The same final reply at a busy Stop goes out as a message.
	got, _, _ := newMessages(transcriptLines([]byte(buf)), 4, true, false)
	assertRecs(t, "final at busy stop", got, []wantRec{{api.ActivityAssistantMessage, "Architect wrote Work; the critic runs now."}})

	// State past the tail's end (another transcript): start at the last prompt.
	got, next, _ := newMessages(transcriptLines([]byte(agyTranscriptPrompt+agyTranscriptTools+agyTranscriptBusyReply)), 99, true, false)
	assertRecs(t, "lost state", got, []wantRec{{api.ActivityAssistantMessage, "Architect started; I will run the critic after it."}})

	if next != 3 {
		t.Fatalf("lost state: next = %d", next)
	}
}

// A turn agy starts because a SYSTEM_MESSAGE (a subagent or a background task
// finished) woke it up carries the owner's old lastUserInput: it is no prompt.
func TestNormalizeAgySystemWakeUpIsNoPrompt(t *testing.T) {
	t.Parallel()

	transcript := filepath.Join(t.TempDir(), "transcript_full.jsonl")
	if err := os.WriteFile(transcript, []byte(agyTranscriptPrompt+agyTranscriptTools+agyTranscriptBusyReply+agyTranscriptWakeUp), 0o600); err != nil {
		t.Fatal(err)
	}

	invocation := func(initialNumSteps int) []byte {
		return fmt.Appendf(nil, `{"conversationId":"c1","rootConversationId":"c1","hookEventName":"PreInvocation","invocationNum":0,"initialNumSteps":%d,"lastUserInput":"/spec INK-23 subagents","transcriptPath":%q}`, initialNumSteps, transcript)
	}

	if rec, _, ok := normalize(invocation(5)); ok {
		t.Fatalf("wake-up became a record: %+v", rec)
	}

	if rec, _, ok := normalize(invocation(1)); !ok || rec.Kind != api.ActivityPrompt {
		t.Fatalf("owner's prompt: %+v %v", rec, ok)
	}

	// Fail open: a step the transcript does not hold yet is a prompt.
	if rec, _, ok := normalize(invocation(40)); !ok || rec.Kind != api.ActivityPrompt {
		t.Fatalf("unknown step: %+v %v", rec, ok)
	}
}
