package api

import (
	"time"
)

// Mission activity kinds (ADR 0016): what an agent hook reported, normalized.
// hub_stopped and hub_started are written by agentinkd only.
const (
	ActivitySessionStart      = "session_start"
	ActivityPrompt            = "prompt"
	ActivityToolStart         = "tool_start"
	ActivityToolEnd           = "tool_end"
	ActivityToolFailed        = "tool_failed"
	ActivityNotification      = "notification"
	ActivityPermissionRequest = "permission_request"
	ActivitySubagentStart     = "subagent_start"
	ActivitySubagentStop      = "subagent_stop"
	ActivityTurnEnd           = "turn_end"
	// ActivityAssistantMessage is an agent's message mid-turn (before its
	// tool calls); the turn's last reply stays on turn_end (INK-15).
	ActivityAssistantMessage = "assistant_message"
	// ActivityThinking is the visible reasoning of an agent's message.
	ActivityThinking   = "thinking"
	ActivitySessionEnd = "session_end"
	ActivityHubStopped = "hub_stopped"
	ActivityHubStarted = "hub_started"
)

// ClippedText is a masked text field of an activity record; over the clip
// budget it holds the head and the tail and says how long the original was.
type ClippedText struct {
	Text          string `json:"text"`
	Clipped       bool   `json:"clipped,omitempty"`
	OriginalBytes int    `json:"original_bytes,omitempty"`
}

// MissionActivity is one line of <data>/activity/<id>/activity.jsonl and the
// body of POST /v1/missions/{id}/activity (without seq, which agentinkd assigns).
type MissionActivity struct {
	Seq            int64        `json:"seq,omitempty"`
	OriginSeq      *OriginSeq   `json:"origin_seq,omitempty"` // of a record from a registered machine
	At             time.Time    `json:"at"`
	MissionID      string       `json:"mission_id"`
	Project        string       `json:"project,omitempty"`
	Agent          string       `json:"agent"`
	AgentSessionID string       `json:"agent_session_id,omitempty"`
	Kind           string       `json:"kind"`
	Tool           string       `json:"tool,omitempty"`
	ToolCallID     string       `json:"tool_call_id,omitempty"`
	SubagentID     string       `json:"subagent_id,omitempty"`
	SubagentType   string       `json:"subagent_type,omitempty"`
	Input          *ClippedText `json:"input,omitempty"`
	Output         *ClippedText `json:"output,omitempty"`
	Text           *ClippedText `json:"text,omitempty"`
	Idle           bool         `json:"idle,omitempty"`
}

// OriginSeq is the number that a machine gave to a record: it stays the same when
// the record comes again.
type OriginSeq struct {
	Epoch string `json:"epoch"`
	N     uint64 `json:"n"`
}

// MissionActivityPage is GET /v1/missions/{id}/activity.
type MissionActivityPage struct {
	Records       []MissionActivity `json:"records"`
	State         string            `json:"state,omitempty"`
	Since         *time.Time        `json:"since,omitempty"`
	NextAfter     int64             `json:"next_after"`
	HasMoreBefore *bool             `json:"has_more_before,omitempty"`
	TotalRecords  int               `json:"total_records,omitempty"`
	TotalMatched  int               `json:"total_matched,omitempty"`
	Filtered      bool              `json:"filtered,omitempty"`
}
