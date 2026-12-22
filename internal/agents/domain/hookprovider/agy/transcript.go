package agy

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// agy's hooks carry no words of the agent either: only a fully idle Stop
// gives the turn's last reply. A turn that hands work to a subagent stops
// while the subagent runs (fullyIdle false) and agy starts a new turn when
// the subagent's SYSTEM_MESSAGE arrives, so its replies never reached the
// Chat, and the wake-up looked like the owner's prompt sent twice (INK-23,
// 2026-12-21). Every root hook therefore sends the replies written to the
// transcript since the session's last one, remembered per session like
// Claude's (hook_claude_transcript.go).

const stateDir = "agy-transcript"

// transcriptLine is one step of an agy transcript.
type transcriptLine struct {
	StepIndex *int            `json:"step_index"`
	Source    string          `json:"source"`
	Type      string          `json:"type"`
	Status    string          `json:"status"`
	CreatedAt time.Time       `json:"created_at"`
	Content   json.RawMessage `json:"content"`
	Response  string          `json:"response"`
}

const (
	stepUserInput       = "USER_INPUT"
	stepSystemMessage   = "SYSTEM_MESSAGE"
	stepPlannerResponse = "PLANNER_RESPONSE"
	stepDone            = "DONE"
)

// text is the step's words: its content when that is a string, else its
// response.
func (l transcriptLine) text() string {
	var s string
	if err := json.Unmarshal(l.Content, &s); err == nil && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}

	return strings.TrimSpace(l.Response)
}

// isReply reports a planner step of the model with words in it.
func (l transcriptLine) isReply() bool {
	return l.Source == "MODEL" && l.Type == stepPlannerResponse && l.text() != ""
}

// prelude returns the records to post before the hook's own record: the
// replies of the root conversation written since the session's last hook
// (fail-open: any error sends nothing and keeps the state). A subagent's
// hooks carry its own transcript and send nothing here.
func prelude(payload []byte, dataDir, sessionID string) []api.MissionActivity {
	var h hookFields
	if err := json.Unmarshal(payload, &h); err != nil || dataDir == "" || strings.TrimSpace(h.TranscriptPath) == "" {
		return nil
	}

	if _, subagentID := identity(h); subagentID != "" {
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

	prev, err := os.ReadFile(state) //nolint:gosec // path built from the data dir and a sanitized session id
	last, convErr := strconv.Atoi(strings.TrimSpace(string(prev)))
	hasLast := err == nil && convErr == nil

	recs, next, ok := newMessages(transcriptLines(buf), last, hasLast, isFinalStop(h))
	if ok && (!hasLast || next != last) {
		_ = os.WriteFile(state, []byte(strconv.Itoa(next)+"\n"), 0o600)
	}

	return recs
}

// isFinalStop reports the Stop whose turn_end carries the turn's last reply.
func isFinalStop(h hookFields) bool {
	return h.Event == eventStop && h.FullyIdle
}

// newMessages returns the replies written after step last and the last
// step it covered (ok false when the tail holds no step at all). A reply
// still being written waits for a later hook; at a fully idle Stop the
// turn's last reply is left to turn_end. Without last, or with a last past
// the tail's end, it starts at the owner's last prompt, or sends nothing and
// starts at the tail's end if the tail holds no prompt.
func newMessages(lines []transcriptLine, last int, hasLast, finalStop bool) ([]api.MissionActivity, int, bool) {
	start, end := startStep(lines, last, hasLast)
	if end < 0 {
		return nil, 0, false
	}

	if start < 0 {
		return nil, end, true
	}

	turnReply := -1
	if finalStop {
		turnReply = turnReplyStep(lines)
	}

	var out []api.MissionActivity

	next := start

	for _, l := range lines {
		if l.StepIndex == nil || *l.StepIndex <= start {
			continue
		}

		if l.Type == stepPlannerResponse && l.Status != stepDone {
			break
		}

		next = max(next, *l.StepIndex)

		if l.isReply() && *l.StepIndex != turnReply {
			out = append(out, api.MissionActivity{
				At: l.CreatedAt.UTC().Truncate(time.Millisecond), Kind: api.ActivityAssistantMessage, Text: hookprovider.Field(l.text()),
			})
		}
	}

	return out, next, true
}

// startStep is the step newMessages starts after: last when the tail still
// reaches it, else the owner's last prompt, else -1; end is the tail's last
// step, -1 for a tail with none.
func startStep(lines []transcriptLine, last int, hasLast bool) (start, end int) {
	end, prompt := -1, -1

	for _, l := range lines {
		if l.StepIndex == nil {
			continue
		}

		end = max(end, *l.StepIndex)

		if l.Type == stepUserInput {
			prompt = *l.StepIndex
		}
	}

	switch {
	case end < 0:
		return -1, -1
	case hasLast && last <= end:
		return last, end
	default:
		return prompt, end
	}
}

// turnReplyStep is the step of the reply readLastReply gives turn_end:
// the last reply after the owner's last prompt, -1 if there is none.
func turnReplyStep(lines []transcriptLine) int {
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if l.Type == stepUserInput {
			return -1
		}

		if l.StepIndex != nil && l.isReply() {
			return *l.StepIndex
		}
	}

	return -1
}

// isSystemWakeUp reports a turn agy started because a SYSTEM_MESSAGE (a
// subagent or a background task finished) arrived while it was idle: the step
// just before the turn's first model call is that message. Fail-open: a step
// the transcript does not hold is no wake-up.
func isSystemWakeUp(h hookFields) bool {
	if h.InitialNumSteps == nil || *h.InitialNumSteps < 1 {
		return false
	}

	buf, ok := hookprovider.ReadFileTail(h.TranscriptPath, hookprovider.MaxTranscriptTailBytes)
	if !ok {
		return false
	}

	trigger := *h.InitialNumSteps - 1

	for _, l := range transcriptLines(buf) {
		if l.StepIndex != nil && *l.StepIndex == trigger {
			return l.Type == stepSystemMessage
		}
	}

	return false
}

// transcriptLines parses a transcript tail, skipping lines that are not
// whole JSON (one still being written); a step written again replaces its
// earlier line, in place.
func transcriptLines(buf []byte) []transcriptLine {
	var lines []transcriptLine

	at := map[int]int{}

	for _, raw := range bytes.Split(buf, []byte{'\n'}) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}

		var l transcriptLine
		if err := json.Unmarshal(raw, &l); err != nil {
			continue
		}

		if l.StepIndex != nil {
			if i, ok := at[*l.StepIndex]; ok {
				lines[i] = l

				continue
			}

			at[*l.StepIndex] = len(lines)
		}

		lines = append(lines, l)
	}

	return lines
}
