package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// A Claude Code session transcript the way it is written: one content block a
// line, the blocks of one API message sharing message.id; redacted thinking
// carries an empty text and a signature. Each part is what the transcript
// holds by a later hook.
const (
	transcriptPrompt = `{"type":"user","uuid":"u1","timestamp":"2026-12-21T09:00:00Z","message":{"role":"user","content":"check the tree"}}
`
	transcriptMsg1Text = `{"type":"assistant","uuid":"a1","timestamp":"2026-12-21T09:00:01Z","message":{"id":"msg_1","content":[{"type":"thinking","thinking":"","signature":"sig"}]}}
{"type":"assistant","uuid":"a2","timestamp":"2026-12-21T09:00:02Z","message":{"id":"msg_1","content":[{"type":"text","text":"Checking the tree first."}]}}
`
	transcriptMsg1Tools = `{"type":"assistant","uuid":"a3","timestamp":"2026-12-21T09:00:03Z","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}]}}
{"type":"assistant","uuid":"a4","timestamp":"2026-12-21T09:00:03Z","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_2","name":"Bash","input":{}}]}}
{"type":"user","uuid":"r1","timestamp":"2026-12-21T09:00:04Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"clean"}]}}
`
	transcriptMsg2 = `{"type":"call-started","toolUseId":"toolu_3"}
{"type":"assistant","uuid":"b1","timestamp":"2026-12-21T09:00:05Z","message":{"id":"msg_2","content":[{"type":"thinking","thinking":"The tree is clean, now the log.","signature":"sig"},{"type":"text","text":"Clean. Reading the log."},{"type":"tool_use","id":"toolu_3","name":"Bash","input":{}}]}}
{"type":"assistant","uuid":"s1","isSidechain":true,"timestamp":"2026-12-21T09:00:06Z","message":{"id":"msg_s","content":[{"type":"text","text":"a subagent's words"},{"type":"tool_use","id":"toolu_s","name":"Read","input":{}}]}}
{"type":"user","uuid":"r3","timestamp":"2026-12-21T09:00:07Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_3","content":"log"}]}}
`
	transcriptFinal = `{"type":"assistant","uuid":"c1","timestamp":"2026-12-21T09:00:08Z","message":{"id":"msg_3","content":[{"type":"text","text":"Repo is clean."}]}}
`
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

func TestClaudeNewMessages(t *testing.T) {
	t.Parallel()

	steps := []struct {
		name, written string
		want          []wantRec
		next          string
	}{
		// No state yet: start at the owner's prompt.
		{"prompt only", transcriptPrompt, nil, "u1"},
		// A message without its tool call yet, last in the tail: it waits.
		{"text without tool", transcriptMsg1Text, nil, "u1"},
		{"tool calls", transcriptMsg1Tools, []wantRec{{api.ActivityAssistantMessage, "Checking the tree first."}}, "a4"},
		// A subagent's lines (sidechain) are not the agent's words.
		{"second message", transcriptMsg2, []wantRec{
			{api.ActivityThinking, "The tree is clean, now the log."},
			{api.ActivityAssistantMessage, "Clean. Reading the log."},
		}, "b1"},
		// The turn's last reply is turn_end's, never sent here.
		{"final reply", transcriptFinal, nil, "b1"},
		{"next prompt", `{"type":"user","uuid":"u2","message":{"role":"user","content":"thanks"}}` + "\n", nil, "c1"},
	}

	var buf, last string

	for _, s := range steps {
		buf += s.written

		got, next := claudeNewMessages(claudeTranscriptLines([]byte(buf)), last)
		assertRecs(t, s.name, got, s.want)

		if next != s.next {
			t.Fatalf("%s: next = %q, want %q", s.name, next, s.next)
		}

		last = next
	}

	// State from another tail (its line is gone): start at the last prompt.
	got, next := claudeNewMessages(claudeTranscriptLines([]byte(transcriptPrompt+transcriptMsg1Text+transcriptMsg1Tools)), "gone")
	assertRecs(t, "lost state", got, []wantRec{{api.ActivityAssistantMessage, "Checking the tree first."}})

	if next != "a4" {
		t.Fatalf("lost state: next = %q", next)
	}
}

// The Chat of a Claude Code mission shows the agent's words between tool
// calls, not only the turn's last reply. Claude Code writes a message to the
// transcript after PreToolUse, sometimes after PostToolUse too, so each hook
// posts the words written since the last one, once.
func TestHookClaudePostsMessagesOnce(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	missionID := eventlog.NewID(time.Now())
	env := hookEnv(socket, missionID)
	env["AGENTINK_DATA"] = t.TempDir()

	transcript := filepath.Join(t.TempDir(), "session.jsonl")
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

	hook := func(event, id string) {
		payload := fmt.Sprintf(`{"session_id":"s1","cwd":"/","hook_event_name":%q,"transcript_path":%q,"tool_name":"Bash","tool_use_id":%q,"tool_input":{},"tool_response":"ok","error":"exit 1","last_assistant_message":"Repo is clean."}`, event, transcript, id)
		if r := ink(socket, env, "/", payload, "hook", "claude"); r.code != exitOK || r.stdout != hookAnswer {
			t.Fatalf("hook: %+v", r)
		}
	}

	write(transcriptPrompt)
	hook("PreToolUse", "toolu_1") // the message is not in the transcript yet
	write(transcriptMsg1Text + transcriptMsg1Tools)
	hook("PostToolUse", "toolu_1")
	hook("PostToolUse", "toolu_2")
	hook("PreToolUse", "toolu_3")
	write(transcriptMsg2)
	hook("PostToolUseFailure", "toolu_3")
	write(transcriptFinal)
	hook("Stop", "")

	page := showActivity(t, socket, missionID)
	assertTimeline(t, page, missionID, "claude", []string{
		api.ActivityToolStart, api.ActivityAssistantMessage, api.ActivityToolEnd, api.ActivityToolEnd,
		api.ActivityToolStart, api.ActivityThinking, api.ActivityAssistantMessage, api.ActivityToolFailed,
		api.ActivityTurnEnd,
	})

	if got := page.Records[1]; got.Text == nil || !strings.Contains(got.Text.Text, "Checking the tree first.") ||
		!got.At.Equal(time.Date(2026, 12, 21, 9, 0, 2, 0, time.UTC)) {
		t.Fatalf("assistant message: %+v", got)
	}
}
