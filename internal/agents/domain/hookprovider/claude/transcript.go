package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// Claude Code's hooks carry no words of the agent mid-turn: only Stop has the
// turn's last reply. What it wrote before its tool calls (and its thinking,
// when the transcript keeps it unredacted) is read from the session
// transcript, so the Chat shows it the way pi's does (INK-15).
//
// Claude Code writes a message to the transcript late: after PreToolUse, and
// for a short tool after PostToolUse too. So every hook of a session sends
// the messages written since the last one it sent, remembered per session in
// a small state file; a message that has not reached the transcript yet goes
// with a later hook (at the latest with Stop).

const stateDir = "claude-transcript"

// transcriptLine is one line of a Claude Code transcript.
type transcriptLine struct {
	Type        string    `json:"type"`
	UUID        string    `json:"uuid"`
	Timestamp   time.Time `json:"timestamp"`
	IsSidechain bool      `json:"isSidechain"`
	Message     struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"` // a prompt's is a string
	} `json:"message"`
}

// blocks returns the line's content blocks; none for a string content.
func (l transcriptLine) blocks() []transcriptBlock {
	var b []transcriptBlock
	if err := json.Unmarshal(l.Message.Content, &b); err != nil {
		return nil
	}

	return b
}

// isPrompt reports a line the owner wrote: a user line that is no tool result.
func (l transcriptLine) isPrompt() bool {
	if l.Type != "user" || l.IsSidechain || l.UUID == "" {
		return false
	}

	for _, b := range l.blocks() {
		if b.Type == "tool_result" {
			return false
		}
	}

	return true
}

type transcriptBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
}

// transcriptMessage is one API message of the agent, gathered from its
// transcript lines (one content block a line).
type transcriptMessage struct {
	lines   []transcriptLine
	last    int // index of its last line in the transcript tail
	hasTool bool
}

// prelude returns the records to post before the hook's own record:
// the agent's words written to the transcript since the session's last hook
// (fail-open: any error sends nothing and keeps the state).
func prelude(payload []byte, dataDir, sessionID string) []api.MissionActivity {
	var h struct {
		TranscriptPath string `json:"transcript_path"`
	}
	if err := json.Unmarshal(payload, &h); err != nil || dataDir == "" || strings.TrimSpace(h.TranscriptPath) == "" {
		return nil
	}

	if _, err := os.Stat(h.TranscriptPath); err != nil {
		return nil
	}

	state := hookprovider.StatePath(dataDir, stateDir, sessionID)
	if state == "" {
		return nil
	}

	unlock, ok := hookprovider.LockFile(state + ".lock")
	if !ok {
		return nil
	}
	defer unlock()

	buf, ok := hookprovider.ReadFileTail(h.TranscriptPath, hookprovider.MaxTranscriptTailBytes)
	if !ok {
		return nil
	}

	prev, _ := os.ReadFile(state) //nolint:gosec // path built from the data dir and a sanitized session id
	last := strings.TrimSpace(string(prev))

	recs, next := newMessages(transcriptLines(buf), last)
	if next != "" && next != last {
		_ = os.WriteFile(state, []byte(next+"\n"), 0o600) //nolint:gosec // G703: state is under the data dir, named by a sanitized session id
	}

	return recs
}

// newMessages returns the thinking and text of the agent's tool-calling
// messages after the line last, and the uuid of the last line it covered.
// The turn's last reply (a message without a tool call) is left to turn_end;
// a message still being written, the last in the tail with no tool call yet,
// waits for a later hook. Without last, or with a last no longer in the tail,
// it starts at the owner's last prompt (the current turn), or sends nothing
// and starts at the tail's end if the tail holds no prompt.
func newMessages(lines []transcriptLine, last string) ([]api.MissionActivity, string) {
	start, end := turnStart(lines, last)
	if start < 0 {
		return nil, end
	}

	var out []api.MissionActivity

	next := lines[start].UUID

	for _, m := range messagesAfter(lines, start) {
		if !m.hasTool && m.last == len(lines)-1 {
			break
		}

		next = m.lines[len(m.lines)-1].UUID

		if m.hasTool {
			out = append(out, messageRecords(m)...)
		}
	}

	return out, next
}

// turnStart is the index of the line last, else of the owner's last prompt,
// else -1 with the uuid of the tail's last line.
func turnStart(lines []transcriptLine, last string) (start int, end string) {
	start, prompt := -1, -1

	for i, l := range lines {
		switch {
		case last != "" && l.UUID == last:
			start = i
		case l.isPrompt():
			prompt = i
		}

		if l.UUID != "" && !l.IsSidechain {
			end = l.UUID
		}
	}

	if start < 0 {
		start = prompt
	}

	return start, end
}

// messagesAfter groups the agent's lines after start by message, in the
// order they were written.
func messagesAfter(lines []transcriptLine, start int) []*transcriptMessage {
	var order []*transcriptMessage

	byID := map[string]*transcriptMessage{}

	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if l.Type != "assistant" || l.IsSidechain || l.Message.ID == "" || l.UUID == "" {
			continue
		}

		m, ok := byID[l.Message.ID]
		if !ok {
			m = &transcriptMessage{}
			byID[l.Message.ID] = m
			order = append(order, m)
		}

		m.lines = append(m.lines, l)
		m.last = i

		for _, b := range l.blocks() {
			m.hasTool = m.hasTool || b.Type == "tool_use"
		}
	}

	return order
}

// messageRecords turns a message's thinking and text into records, each
// stamped with the time its line was written: the same words sent twice are
// one record to the hub's dedupe.
func messageRecords(m *transcriptMessage) []api.MissionActivity {
	var out []api.MissionActivity

	for _, l := range m.lines {
		for _, b := range l.blocks() {
			kind, text := "", ""

			switch b.Type {
			case "thinking":
				kind, text = api.ActivityThinking, strings.TrimSpace(b.Thinking)
			case "text":
				kind, text = api.ActivityAssistantMessage, strings.TrimSpace(b.Text)
			}

			if text != "" {
				out = append(out, api.MissionActivity{At: l.Timestamp.UTC().Truncate(time.Millisecond), Kind: kind, Text: hookprovider.Field(text)})
			}
		}
	}

	return out
}

// transcriptLines parses a transcript tail; it keeps every line, so the
// caller sees whether something was written after a message.
func transcriptLines(buf []byte) []transcriptLine {
	var lines []transcriptLine

	for _, raw := range bytes.Split(buf, []byte{'\n'}) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}

		var l transcriptLine
		if err := json.Unmarshal(raw, &l); err == nil {
			lines = append(lines, l)
		}
	}

	return lines
}
