// Package pi is the hook provider of the Pi Coding Agent: the events its
// extension (pi-agentink-hook.js) forwards become mission activity records.
package pi

import (
	"encoding/json"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// hookFields holds the Pi Coding Agent extension hook fields forwarded by
// pi-agentink-hook.js.
type hookFields struct {
	SessionID        string          `json:"session_id"`
	Cwd              string          `json:"cwd"`
	Model            string          `json:"model"`
	Event            string          `json:"event"`
	Reason           string          `json:"reason"`
	Prompt           string          `json:"prompt"`
	ToolName         string          `json:"tool_name"`
	ToolCallID       string          `json:"tool_call_id"`
	ParentToolCallID string          `json:"parent_tool_call_id"`
	ToolInput        json.RawMessage `json:"tool_input"`
	ToolOutput       json.RawMessage `json:"tool_output"`
	IsError          bool            `json:"is_error"`
	LastMessage      string          `json:"last_assistant_message"`
	Text             string          `json:"text"`
	PromptKind       string          `json:"prompt_kind"`
	Title            string          `json:"title"`
	Aborted          bool            `json:"aborted"`
}

func normalize(payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	var h hookFields
	if err := json.Unmarshal(payload, &h); err != nil {
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}

	meta := hookprovider.Meta{
		SessionID: strings.TrimSpace(h.SessionID),
		Cwd:       strings.TrimSpace(h.Cwd),
		Model:     strings.TrimSpace(h.Model),
		Prompt:    strings.TrimSpace(h.Prompt),
	}

	switch h.Event {
	case "session_start":
		return api.MissionActivity{Kind: api.ActivitySessionStart, Text: hookprovider.Field(h.Reason)}, meta, true
	case "user_prompt":
		return api.MissionActivity{Kind: api.ActivityPrompt, Text: hookprovider.Field(h.Prompt)}, meta, true
	case "tool_start":
		return api.MissionActivity{
			Kind:       api.ActivityToolStart,
			Tool:       h.ToolName,
			ToolCallID: h.ToolCallID,
			Input:      hookprovider.Field(hookprovider.RawText(h.ToolInput)),
		}, meta, true
	case "tool_end":
		kind := api.ActivityToolEnd
		if h.IsError {
			kind = api.ActivityToolFailed
		}

		return api.MissionActivity{
			Kind:       kind,
			Tool:       h.ToolName,
			ToolCallID: h.ToolCallID,
			Input:      hookprovider.Field(hookprovider.RawText(h.ToolInput)),
			Output:     hookprovider.Field(hookprovider.RawText(h.ToolOutput)),
		}, meta, true
	case "ui_prompt_start":
		return api.MissionActivity{
			Kind: api.ActivityPermissionRequest,
			Tool: strings.TrimSpace(h.PromptKind),
			Text: hookprovider.Field(h.Title),
		}, meta, true
	case "ui_prompt_end":
		return api.MissionActivity{
			Kind: api.ActivityNotification,
			Text: hookprovider.Field(h.Title),
		}, meta, true
	case "assistant_message":
		return textRecord(api.ActivityAssistantMessage, h.Text, meta)
	case "thinking":
		return textRecord(api.ActivityThinking, h.Text, meta)
	case "agent_settled":
		return api.MissionActivity{Kind: api.ActivityTurnEnd, Text: hookprovider.Field(h.LastMessage)}, meta, true
	case "session_shutdown":
		return api.MissionActivity{Kind: api.ActivitySessionEnd, Text: hookprovider.Field(h.Reason)}, meta, true
	default:
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}
}

// textRecord is a message or thinking record; an empty one is not sent.
func textRecord(kind, text string, meta hookprovider.Meta) (api.MissionActivity, hookprovider.Meta, bool) {
	if strings.TrimSpace(text) == "" {
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}

	return api.MissionActivity{Kind: kind, Text: hookprovider.Field(text)}, meta, true
}

// Provider is pi's hookprovider.Provider: pi's extension forwards the
// agent's words as events of their own.
type Provider struct{ hookprovider.NoWords }

var _ hookprovider.Provider = Provider{}

// Normalize maps a pi extension event to its activity record.
func (Provider) Normalize(payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	return normalize(payload)
}
