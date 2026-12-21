// Package claude is the hook provider of Claude Code: its hook payloads
// become mission activity records.
package claude

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/hookprovider"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// hookFields holds the Claude Code hook fields the timeline uses.
type hookFields struct {
	SessionID             string          `json:"session_id"`
	Cwd                   string          `json:"cwd"`
	Model                 string          `json:"model"`
	Event                 string          `json:"hook_event_name"`
	Source                string          `json:"source"`
	AgentID               string          `json:"agent_id"`
	AgentType             string          `json:"agent_type"`
	Prompt                string          `json:"prompt"`
	ToolName              string          `json:"tool_name"`
	ToolInput             json.RawMessage `json:"tool_input"`
	ToolResponse          json.RawMessage `json:"tool_response"`
	ToolUseID             string          `json:"tool_use_id"`
	Error                 json.RawMessage `json:"error"`
	LastMessage           string          `json:"last_assistant_message"`
	Message               string          `json:"message"`
	NotificationType      string          `json:"notification_type"`
	Reason                string          `json:"reason"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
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

	rec, ok := record(h)
	if !ok {
		return api.MissionActivity{}, hookprovider.Meta{}, false
	}

	if rec.SubagentID == "" {
		rec.SubagentID = strings.TrimSpace(h.AgentID)
	}

	if rec.SubagentType == "" {
		rec.SubagentType = strings.TrimSpace(h.AgentType)
	}

	return rec, meta, true
}

// record maps a Claude Code hook event to its activity; ok is false for
// an event the adapter does not report.
func record(h hookFields) (api.MissionActivity, bool) {
	var rec api.MissionActivity

	switch h.Event {
	case "SessionStart":
		rec = api.MissionActivity{Kind: api.ActivitySessionStart, Text: hookprovider.Field(h.Source)}
	case "UserPromptSubmit":
		rec = api.MissionActivity{Kind: api.ActivityPrompt, Text: hookprovider.Field(h.Prompt)}
	case "PreToolUse":
		rec = api.MissionActivity{Kind: api.ActivityToolStart, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: hookprovider.Field(hookprovider.RawText(h.ToolInput))}
	case hookprovider.PostToolUse:
		rec = api.MissionActivity{Kind: api.ActivityToolEnd, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: hookprovider.Field(hookprovider.RawText(h.ToolInput)), Output: hookprovider.Field(hookprovider.RawText(h.ToolResponse))}
	case "PostToolUseFailure":
		rec = api.MissionActivity{Kind: api.ActivityToolFailed, Tool: h.ToolName, ToolCallID: h.ToolUseID, Input: hookprovider.Field(hookprovider.RawText(h.ToolInput)), Output: hookprovider.Field(hookprovider.RawText(h.Error))}
	case "PermissionRequest":
		rec = api.MissionActivity{
			Kind:  api.ActivityPermissionRequest,
			Tool:  h.ToolName,
			Input: hookprovider.Field(hookprovider.RawText(h.ToolInput)),
			Text:  hookprovider.Field(permissionSuggestions(h.PermissionSuggestions)),
		}
	case "Notification":
		rec = notification(h)
	case "SubagentStart":
		rec = api.MissionActivity{
			Kind:         api.ActivitySubagentStart,
			SubagentID:   strings.TrimSpace(h.AgentID),
			SubagentType: strings.TrimSpace(h.AgentType),
			Text:         hookprovider.Field(strings.TrimSpace(h.AgentType)),
		}
	case "SubagentStop":
		rec = api.MissionActivity{
			Kind:         api.ActivitySubagentStop,
			SubagentID:   strings.TrimSpace(h.AgentID),
			SubagentType: strings.TrimSpace(h.AgentType),
			Text:         hookprovider.Field(h.LastMessage),
		}
	case "Stop":
		rec = api.MissionActivity{Kind: api.ActivityTurnEnd, Text: hookprovider.Field(h.LastMessage)}
	case "SessionEnd":
		rec = api.MissionActivity{Kind: api.ActivitySessionEnd, Text: hookprovider.Field(h.Reason)}
	default:
		return api.MissionActivity{}, false
	}

	return rec, true
}

// notification: idle_prompt is the 60 s "waiting for your input"
// reminder; permission_prompt asks the owner for a permission.
func notification(h hookFields) api.MissionActivity {
	switch h.NotificationType {
	case "idle_prompt":
		return api.MissionActivity{Kind: api.ActivityNotification, Idle: true, Text: hookprovider.Field(h.Message)}
	case "permission_prompt":
		return api.MissionActivity{Kind: api.ActivityPermissionRequest, Text: hookprovider.Field(h.Message)}
	default:
		return api.MissionActivity{Kind: api.ActivityNotification, Text: hookprovider.Field(h.Message)}
	}
}

// permissionSuggestions summarizes Claude Code's permission_suggestions
// array (shown as option 2 "Always allow ..." in the TUI) into one readable line.
func permissionSuggestions(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}

	var suggestions []struct {
		Type        string `json:"type"`
		Destination string `json:"destination"`
		Rules       []struct {
			ToolName    string `json:"toolName"`
			RuleContent string `json:"ruleContent"`
		} `json:"rules"`
	}

	if err := json.Unmarshal(raw, &suggestions); err != nil || len(suggestions) == 0 {
		return ""
	}

	var parts []string

	for _, s := range suggestions {
		for _, r := range s.Rules {
			label := strings.TrimSpace(r.ToolName)
			if content := strings.TrimSpace(r.RuleContent); content != "" {
				label = fmt.Sprintf("%s(%s)", label, content)
			}

			if label != "" {
				parts = append(parts, label)
			}
		}
	}

	if len(parts) == 0 {
		return ""
	}

	return "Always allow: " + strings.Join(parts, ", ")
}

// Provider is Claude Code's hookprovider.Provider.
type Provider struct{}

var _ hookprovider.Provider = Provider{}

// Normalize maps a Claude Code hook payload to its activity record.
func (Provider) Normalize(payload []byte) (api.MissionActivity, hookprovider.Meta, bool) {
	return normalize(payload)
}

// Prelude returns the agent's words written to the transcript since the
// session's last hook.
func (Provider) Prelude(payload []byte, dataDir, sessionID string) []api.MissionActivity {
	return prelude(payload, dataDir, sessionID)
}

// WordsOnly reports no hook: every Claude Code hook that carries words is a
// record of its own.
func (Provider) WordsOnly([]byte) (hookprovider.Meta, bool) { return hookprovider.Meta{}, false }
