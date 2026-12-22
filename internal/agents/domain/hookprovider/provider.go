// Package hookprovider holds what every coding agent's hook adapter shares
// (ADR 0016): the Provider each agent implements in its own package (agy,
// claude, pi), the session identity a hook carries, and the transcript
// tail, per-session state and lock the providers read their agent's words
// with. `agentink-cli hook <agent>` masks, registers and sends what a Provider
// returns; a Provider never talks to agentink-service.
package hookprovider

import (
	"encoding/json"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// PostToolUse is the hook event Claude Code and agy both name a finished
// tool call with.
const PostToolUse = "PostToolUse"

// MaxTranscriptTailBytes is how much of a transcript's end a provider reads.
const MaxTranscriptTailBytes = 512 << 10

// Provider turns one coding agent's hook payloads into mission activity.
type Provider interface {
	// Normalize maps a payload to its one activity record and the session
	// it belongs to; ok is false for an event the timeline does not show.
	Normalize(payload []byte) (rec api.MissionActivity, meta Meta, ok bool)
	// Prelude returns the agent's words written since the session's last
	// hook, to post before the hook's own record; dataDir keeps its state.
	Prelude(payload []byte, dataDir, sessionID string) []api.MissionActivity
	// WordsOnly reports a hook Normalize drops that may still carry the
	// agent's words (Prelude), and the session it belongs to.
	WordsOnly(payload []byte) (meta Meta, ok bool)
}

// NoWords is the Prelude and WordsOnly of a provider whose hooks carry the
// agent's words themselves (pi).
type NoWords struct{}

// Prelude sends nothing.
func (NoWords) Prelude([]byte, string, string) []api.MissionActivity { return nil }

// WordsOnly reports no hook.
func (NoWords) WordsOnly([]byte) (Meta, bool) { return Meta{}, false }

// Meta carries session identity extracted from the agent's hook payload
// so agentink-service can register manually opened sessions and re-attach resumed ones.
type Meta struct {
	SessionID string
	Cwd       string
	Model     string
	Prompt    string
}

// RawText renders a JSON value as text: a JSON string is unquoted, anything
// else stays compact JSON.
func RawText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}

	return string(raw)
}

// Field is a record text; nil for an empty one.
func Field(s string) *api.ClippedText {
	if s == "" {
		return nil
	}

	return &api.ClippedText{Text: s}
}
