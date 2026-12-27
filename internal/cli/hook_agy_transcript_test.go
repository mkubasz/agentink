package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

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

// The Chat of an agy mission shows what the terminal shows: the replies agy
// writes while a subagent works (its Stop is not fully idle) and no second
// prompt when the subagent's message wakes the agent up (INK-23, 2026-12-21).
const agyStop = "Stop"

func TestHookAgyPostsRepliesOfBusyTurns(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)
	env["AGENTINK_DATA"] = t.TempDir()

	transcript := filepath.Join(t.TempDir(), "transcript_full.jsonl")
	write := func(s string) {
		f, err := os.OpenFile(transcript, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // test temp file
		if err != nil {
			t.Fatal(err)
		}

		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}

		_ = f.Close()
	}

	hook := func(event string, fields map[string]any) {
		payload := map[string]any{
			"hookEventName":  event,
			"conversationId": "c1", "rootConversationId": "c1", "cwd": "/",
			"lastUserInput": "/spec INK-23 subagents", "transcriptPath": transcript,
		}
		for k, v := range fields {
			payload[k] = v
		}

		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}

		if r := ink(socket, env, "/", string(raw), "hook", "agy"); r.code != clikit.ExitOK || r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	stop := func(fullyIdle bool) { hook(agyStop, map[string]any{"fullyIdle": fullyIdle}) }

	write(agyTranscriptPrompt)
	hook("PreInvocation", map[string]any{"invocationNum": 0, "initialNumSteps": 1})
	write(agyTranscriptTools)
	hook("PreToolUse", map[string]any{"toolCall": map[string]any{"id": "t1", "name": "invoke_subagent", "args": map[string]any{}}})
	write(agyTranscriptBusyReply)
	stop(false)
	write(agyTranscriptWakeUp)
	hook("PreInvocation", map[string]any{"invocationNum": 0, "initialNumSteps": 5})
	write(agyTranscriptFinal)
	stop(true)

	page := showActivity(t, socket, missionID)
	assertTimeline(t, page, missionID, "agy", []string{
		api.ActivityPrompt, api.ActivityToolStart, api.ActivityAssistantMessage, api.ActivityTurnEnd,
	})

	if got := page.Records[2]; got.Text == nil || got.Text.Text != "Architect started; I will run the critic after it." ||
		!got.At.Equal(time.Date(2026, 12, 21, 11, 27, 33, 0, time.UTC)) {
		t.Fatalf("assistant message: %+v", got)
	}

	if got := page.Records[3]; got.Text == nil || got.Text.Text != "Architect wrote Work; the critic runs now." {
		t.Fatalf("turn end: %+v", got)
	}
}
