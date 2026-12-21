package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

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

const (
	claudeStateDir     = "claude-transcript"
	claudeLockWait     = 300 * time.Millisecond
	claudeLockStaleAge = 10 * time.Second
	claudeLockPoll     = 10 * time.Millisecond
)

// claudeTranscriptLine is one line of a Claude Code transcript.
type claudeTranscriptLine struct {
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
func (l claudeTranscriptLine) blocks() []claudeTranscriptBlock {
	var b []claudeTranscriptBlock
	if err := json.Unmarshal(l.Message.Content, &b); err != nil {
		return nil
	}

	return b
}

// isPrompt reports a line the owner wrote: a user line that is no tool result.
func (l claudeTranscriptLine) isPrompt() bool {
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

type claudeTranscriptBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
}

// claudeTranscriptMessage is one API message of the agent, gathered from its
// transcript lines (one content block a line).
type claudeTranscriptMessage struct {
	lines   []claudeTranscriptLine
	last    int // index of its last line in the transcript tail
	hasTool bool
}

// claudePrelude returns the records to post before the hook's own record:
// the agent's words written to the transcript since the session's last hook
// (fail-open: any error sends nothing and keeps the state).
func claudePrelude(payload []byte, dataDir, sessionID string) []api.MissionActivity {
	var h struct {
		TranscriptPath string `json:"transcript_path"`
	}
	if err := json.Unmarshal(payload, &h); err != nil || dataDir == "" || strings.TrimSpace(h.TranscriptPath) == "" {
		return nil
	}

	if _, err := os.Stat(h.TranscriptPath); err != nil {
		return nil
	}

	state := claudeStatePath(dataDir, sessionID)
	if state == "" {
		return nil
	}

	unlock, ok := lockFile(state + ".lock")
	if !ok {
		return nil
	}
	defer unlock()

	buf, ok := readFileTail(h.TranscriptPath, maxTranscriptTailBytes)
	if !ok {
		return nil
	}

	prev, _ := os.ReadFile(state) //nolint:gosec // path built from the data dir and a sanitized session id
	last := strings.TrimSpace(string(prev))

	recs, next := claudeNewMessages(claudeTranscriptLines(buf), last)
	if next != "" && next != last {
		_ = os.WriteFile(state, []byte(next+"\n"), 0o600) //nolint:gosec // G703: state is under the data dir, named by a sanitized session id
	}

	return recs
}

// claudeNewMessages returns the thinking and text of the agent's tool-calling
// messages after the line last, and the uuid of the last line it covered.
// The turn's last reply (a message without a tool call) is left to turn_end;
// a message still being written, the last in the tail with no tool call yet,
// waits for a later hook. Without last, or with a last no longer in the tail,
// it starts at the owner's last prompt (the current turn), or sends nothing
// and starts at the tail's end if the tail holds no prompt.
func claudeNewMessages(lines []claudeTranscriptLine, last string) ([]api.MissionActivity, string) {
	start, end := claudeStart(lines, last)
	if start < 0 {
		return nil, end
	}

	var out []api.MissionActivity

	next := lines[start].UUID

	for _, m := range claudeMessagesAfter(lines, start) {
		if !m.hasTool && m.last == len(lines)-1 {
			break
		}

		next = m.lines[len(m.lines)-1].UUID

		if m.hasTool {
			out = append(out, claudeMessageRecords(m)...)
		}
	}

	return out, next
}

// claudeStart is the index of the line last, else of the owner's last prompt,
// else -1 with the uuid of the tail's last line.
func claudeStart(lines []claudeTranscriptLine, last string) (start int, end string) {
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

// claudeMessagesAfter groups the agent's lines after start by message, in the
// order they were written.
func claudeMessagesAfter(lines []claudeTranscriptLine, start int) []*claudeTranscriptMessage {
	var order []*claudeTranscriptMessage

	byID := map[string]*claudeTranscriptMessage{}

	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if l.Type != "assistant" || l.IsSidechain || l.Message.ID == "" || l.UUID == "" {
			continue
		}

		m, ok := byID[l.Message.ID]
		if !ok {
			m = &claudeTranscriptMessage{}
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

// claudeMessageRecords turns a message's thinking and text into records, each
// stamped with the time its line was written: the same words sent twice are
// one record to the hub's dedupe.
func claudeMessageRecords(m *claudeTranscriptMessage) []api.MissionActivity {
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
				out = append(out, api.MissionActivity{At: l.Timestamp.UTC().Truncate(time.Millisecond), Kind: kind, Text: field(text)})
			}
		}
	}

	return out
}

// claudeTranscriptLines parses a transcript tail; it keeps every line, so the
// caller sees whether something was written after a message.
func claudeTranscriptLines(buf []byte) []claudeTranscriptLine {
	var lines []claudeTranscriptLine

	for _, raw := range bytes.Split(buf, []byte{'\n'}) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}

		var l claudeTranscriptLine
		if err := json.Unmarshal(raw, &l); err == nil {
			lines = append(lines, l)
		}
	}

	return lines
}

// claudeStatePath is the session's state file, its directory created; "" for
// a session id that is not a plain identifier.
func claudeStatePath(dataDir, sessionID string) string {
	if sessionID == "" || strings.ContainsFunc(sessionID, func(r rune) bool {
		return r != '-' && r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	}) {
		return ""
	}

	dir := filepath.Join(dataDir, "hooks", claudeStateDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}

	return filepath.Join(dir, sessionID)
}

// lockFile takes an exclusive lock file within claudeLockWait, so the hooks of
// parallel tool calls do not send the same words twice; a lock older than
// claudeLockStaleAge belonged to a hook that died and is taken over.
func lockFile(path string) (unlock func(), ok bool) {
	deadline := time.Now().Add(claudeLockWait)

	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // path from claudeStatePath
		if err == nil {
			_ = f.Close()

			return func() { _ = os.Remove(path) }, true
		}

		if !errors.Is(err, os.ErrExist) {
			return nil, false
		}

		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) > claudeLockStaleAge {
			_ = os.Remove(path)

			continue
		}

		if time.Now().After(deadline) {
			return nil, false
		}

		time.Sleep(claudeLockPoll)
	}
}
