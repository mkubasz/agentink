package claude

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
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

		got, next := newMessages(transcriptLines([]byte(buf)), last)
		assertRecs(t, s.name, got, s.want)

		if next != s.next {
			t.Fatalf("%s: next = %q, want %q", s.name, next, s.next)
		}

		last = next
	}

	// State from another tail (its line is gone): start at the last prompt.
	got, next := newMessages(transcriptLines([]byte(transcriptPrompt+transcriptMsg1Text+transcriptMsg1Tools)), "gone")
	assertRecs(t, "lost state", got, []wantRec{{api.ActivityAssistantMessage, "Checking the tree first."}})

	if next != "a4" {
		t.Fatalf("lost state: next = %q", next)
	}
}
