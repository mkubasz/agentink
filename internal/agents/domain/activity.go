package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ErrBadActivity marks an activity record a hook may not send.
var ErrBadActivity = errors.New("agents: bad activity record")

// Agents whose hooks feed a mission's timeline (ADR 0016).
const (
	AgentClaude = "claude"
	AgentAgy    = "agy"
	AgentPi     = "pi"
	// AgentHub writes the hub_stopped/hub_started markers; no hook sends it.
	AgentHub = "inkd"
)

// agentKinds are the kinds an agent hook may report; hub_stopped and
// hub_started come from agentink-service only.
var agentKinds = map[string]bool{
	api.ActivitySessionStart:      true,
	api.ActivityPrompt:            true,
	api.ActivityToolStart:         true,
	api.ActivityToolEnd:           true,
	api.ActivityToolFailed:        true,
	api.ActivityNotification:      true,
	api.ActivityPermissionRequest: true,
	api.ActivitySubagentStart:     true,
	api.ActivitySubagentStop:      true,
	api.ActivityTurnEnd:           true,
	api.ActivityAssistantMessage:  true,
	api.ActivityThinking:          true,
	api.ActivitySessionEnd:        true,
}

const maxActivityLabel = 200

// ValidateAgentActivity checks a record an agent hook sent: a known agent and
// kind, a time, and short labels without control characters.
func ValidateAgentActivity(rec api.MissionActivity) error {
	if rec.Agent != AgentClaude && rec.Agent != AgentAgy && rec.Agent != AgentPi {
		return fmt.Errorf("%w: agent %q", ErrBadActivity, rec.Agent)
	}

	if !agentKinds[rec.Kind] {
		return fmt.Errorf("%w: kind %q", ErrBadActivity, rec.Kind)
	}

	if rec.At.IsZero() {
		return fmt.Errorf("%w: no time", ErrBadActivity)
	}

	if rec.OriginSeq != nil {
		return fmt.Errorf("%w: origin_seq is of the link between machines", ErrBadActivity)
	}

	if rec.Seq != 0 {
		return fmt.Errorf("%w: seq is assigned by the hub", ErrBadActivity)
	}

	for name, v := range map[string]string{
		"project":       rec.Project,
		"tool":          rec.Tool,
		"tool_call_id":  rec.ToolCallID,
		"subagent_id":   rec.SubagentID,
		"subagent_type": rec.SubagentType,
	} {
		if len(v) > maxActivityLabel || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return fmt.Errorf("%w: %s", ErrBadActivity, name)
		}
	}

	return nil
}

// HubMarker is the record agentink-service adds to a live run's timeline when it stops
// or starts (AQ4 A), so the time it was not listening shows as a gap.
func HubMarker(id, kind string, at time.Time) api.MissionActivity {
	return api.MissionActivity{MissionID: id, Agent: AgentHub, Kind: kind, At: at.UTC()}
}
