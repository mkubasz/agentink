// Package agy is the hook provider of agy (Antigravity CLI): its workspace
// hook payloads become mission activity records.
package agy

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// hookFields holds the agy workspace hook fields the timeline uses (research
// 5a): agy has no UserPromptSubmit, Notification, PermissionRequest or
// SessionEnd, so the prompt comes from a turn's first PreInvocation.
type hookFields struct {
	ConversationID     string `json:"conversationId"`
	RootConversationID string `json:"rootConversationId"`
	Cwd                string `json:"cwd"`
	ModelName          string `json:"modelName"`
	Event              string `json:"hookEventName"`
	LastUserInput      string `json:"lastUserInput"`
	InvocationNum      *int   `json:"invocationNum"`
	InitialNumSteps    *int   `json:"initialNumSteps"`
	ToolCall           struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
	Result         json.RawMessage `json:"result"`
	Error          string          `json:"error"`
	FullyIdle      bool            `json:"fullyIdle"`
	TranscriptPath string          `json:"transcriptPath"`
}

func normalize(payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	var h hookFields
	if err := json.Unmarshal(payload, &h); err != nil {
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}

	meta, subagentID := identity(h)
	if subagentID != "" {
		return normalizeSubagent(h, subagentID, meta)
	}

	switch {
	case h.Event == eventSessionStart:
		return api.MissionActivity{Kind: api.ActivitySessionStart}, meta, true
	case isFirstInvocation(h) && isSystemWakeUp(h):
		return api.MissionActivity{}, hookprovider.Meta{}, false
	case isFirstInvocation(h):
		return api.MissionActivity{Kind: api.ActivityPrompt, Text: hookprovider.Field(h.LastUserInput)}, meta, true
	case h.Event == eventPreToolUse:
		return toolRecord(h, api.ActivityToolStart, ""), meta, true
	case h.Event == eventPermissionRequest:
		return toolRecord(h, api.ActivityPermissionRequest, ""), meta, true
	case h.Event == hookprovider.PostToolUse:
		return toolResultRecord(h, ""), meta, true
	case isFinalStop(h):
		return api.MissionActivity{Kind: api.ActivityTurnEnd, Text: hookprovider.Field(readLastReply(h.TranscriptPath))}, meta, true
	default:
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}
}

// identity names the session an agy hook belongs to (the root conversation,
// else the conversation) and, when the hook comes from a subagent's
// conversation, that conversation's id; subagentID is empty otherwise.
func identity(h hookFields) (meta hookprovider.Meta, subagentID string) {
	convID := strings.TrimSpace(h.ConversationID)
	rootID := strings.TrimSpace(h.RootConversationID)

	if convID != "" && rootID != "" && convID != rootID {
		subagentID = convID
	}

	sessID := rootID
	if sessID == "" {
		sessID = convID
	}

	meta = hookprovider.Meta{
		SessionID: sessID,
		Cwd:       strings.TrimSpace(h.Cwd),
		Model:     strings.TrimSpace(h.ModelName),
		Prompt:    strings.TrimSpace(h.LastUserInput),
	}

	return meta, subagentID
}

// isFirstInvocation reports a turn's first PreInvocation, the only place agy
// carries the user's prompt.
func isFirstInvocation(h hookFields) bool {
	return h.Event == "PreInvocation" && h.InvocationNum != nil && *h.InvocationNum == 0
}

// toolRecord is a tool-call activity of the given kind; a bypassed-sandbox
// shell command also carries its command line as text.
func toolRecord(h hookFields, kind, subagentID string) api.MissionActivity {
	call := h.ToolCall
	rec := api.MissionActivity{Kind: kind, Tool: call.Name, ToolCallID: call.ID, SubagentID: subagentID, Input: hookprovider.Field(hookprovider.RawText(call.Args))}

	if summary := commandPreview(call.Name, call.Args); summary != "" {
		rec.Text = hookprovider.Field(summary)
	}

	return rec
}

// toolResultRecord is the PostToolUse activity: tool_failed carrying the
// error when there is one, tool_end carrying the result otherwise.
func toolResultRecord(h hookFields, subagentID string) api.MissionActivity {
	call := h.ToolCall
	rec := api.MissionActivity{Tool: call.Name, ToolCallID: call.ID, SubagentID: subagentID, Input: hookprovider.Field(hookprovider.RawText(call.Args))}

	if h.Error != "" {
		rec.Kind = api.ActivityToolFailed
		rec.Output = hookprovider.Field(h.Error)

		return rec
	}

	rec.Kind = api.ActivityToolEnd
	rec.Output = hookprovider.Field(hookprovider.RawText(h.Result))

	return rec
}

func normalizeSubagent(h hookFields, subagentID string, meta hookprovider.Meta) (api.MissionActivity, hookprovider.Meta, bool) {
	switch {
	case h.Event == eventSessionStart:
		return api.MissionActivity{Kind: api.ActivitySubagentStart, SubagentID: subagentID, SubagentType: "subagent"}, meta, true
	case isFirstInvocation(h):
		return api.MissionActivity{Kind: api.ActivitySubagentStart, SubagentID: subagentID, SubagentType: "subagent", Text: hookprovider.Field(h.LastUserInput)}, meta, true
	case h.Event == eventPreToolUse:
		return toolRecord(h, api.ActivityToolStart, subagentID), meta, true
	case h.Event == eventPermissionRequest:
		return toolRecord(h, api.ActivityPermissionRequest, subagentID), meta, true
	case h.Event == hookprovider.PostToolUse:
		return toolResultRecord(h, subagentID), meta, true
	case isFinalStop(h):
		return api.MissionActivity{Kind: api.ActivitySubagentStop, SubagentID: subagentID, Text: hookprovider.Field(readLastReply(h.TranscriptPath))}, meta, true
	default:
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}
}

func commandPreview(toolName string, rawArgs json.RawMessage) string {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "run_command", "bash", "shell":
	default:
		return ""
	}

	var args struct {
		BypassSandbox bool   `json:"BypassSandbox"`
		CommandLine   string `json:"CommandLine"`
		Command       string `json:"command"`
	}
	if json.Unmarshal(rawArgs, &args) != nil || !args.BypassSandbox {
		return ""
	}

	cmd := strings.TrimSpace(args.CommandLine)
	if cmd == "" {
		cmd = strings.TrimSpace(args.Command)
	}

	return cmd
}

// readLastReply extracts the final assistant reply from agy's transcript
// JSONL tail (fail-open: missing/unreadable files return "").
func readLastReply(transcriptPath string) string {
	buf, ok := hookprovider.ReadFileTail(transcriptPath, hookprovider.MaxTranscriptTailBytes)
	if !ok {
		return ""
	}

	return lastReply(buf)
}

func lastReply(buf []byte) string {
	type entry struct {
		Source   string `json:"source"`
		Type     string `json:"type"`
		Content  string `json:"content"`
		Response string `json:"response"`
	}

	lines := bytes.Split(buf, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}

		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}

		if e.Type == "USER_INPUT" {
			return ""
		}

		if e.Source != "MODEL" || e.Type != "PLANNER_RESPONSE" {
			continue
		}

		if msg := strings.TrimSpace(e.Content); msg != "" {
			return msg
		}

		if msg := strings.TrimSpace(e.Response); msg != "" {
			return msg
		}
	}

	return ""
}

// agy's hook events the timeline uses (PreInvocation is isFirstInvocation's).
const (
	eventSessionStart      = "SessionStart"
	eventPreToolUse        = "PreToolUse"
	eventPermissionRequest = "PermissionRequest"
	eventStop              = "Stop"
)

// Provider is agy's hookprovider.Provider.
type Provider struct{}

var _ hookprovider.Provider = Provider{}

// Normalize maps an agy hook payload to its activity record.
func (Provider) Normalize(payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	return normalize(payload)
}

// Prelude returns the replies of the root conversation written since the
// session's last hook.
func (Provider) Prelude(payload []byte, dataDir, sessionID string) []api.MissionActivity {
	return prelude(payload, dataDir, sessionID)
}

// WordsOnly reports agy's Stop while a subagent still works: no turn end, but
// its reply is what the terminal shows.
func (Provider) WordsOnly(payload []byte) (hookprovider.Meta, bool) {
	var h hookFields
	if err := json.Unmarshal(payload, &h); err != nil || h.Event != eventStop || h.FullyIdle {
		return hookprovider.Meta{}, false
	}

	meta, subagentID := identity(h)

	return meta, subagentID == ""
}
