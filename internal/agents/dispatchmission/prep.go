package dispatchmission

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
)

const maxInlinePrepIDs = 20

// PrepRunner runs bounded read-only pre-clarification for queued missions.
// Wired via internal/app/prepbridge so dispatchmission never imports sibling
// slice internal/agents/preclarify.
type PrepRunner interface {
	Start(ctx context.Context, order mission.QueuedData) error
	Cancel(missionID string)
	Close()
}

// PrepAskRequest is one schema-validated question submitted by pre-clarification.
type PrepAskRequest struct {
	Project  string
	Cwd      string
	Question json.RawMessage
}

// PrepQuestions inspects and withdraws pre-clarification Inbox questions
// without importing internal/inbox/domain.
type PrepQuestions interface {
	Ask(ctx context.Context, req PrepAskRequest) (string, error)
	OpenCount(missionID string) int
	ConfirmedIDs(missionID string) []string
	WithdrawRound(ctx context.Context, project, roundID string) error
}

func (h *Handler) startPrep(ctx context.Context, order mission.QueuedData) {
	if !order.PreClarify || h.prepRunner == nil {
		return
	}

	if err := h.prepRunner.Start(ctx, order); err != nil {
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postLaunchTimeout)
		defer cancel()

		_ = h.publish(pubCtx, mission.StreamProject(order.Project), order.MissionID, mission.EventMissionPrepFailed, mission.PrepFailedData{
			MissionID: order.MissionID,
			Reason:    err.Error(),
		})
	}
}

func (h *Handler) cancelPrep(missionID string) {
	if h.prepRunner != nil {
		h.prepRunner.Cancel(missionID)
	}
}

func (h *Handler) openPrepCount(missionID string) int {
	if h.prepQuestions == nil {
		return 0
	}

	return h.prepQuestions.OpenCount(missionID)
}

// formatPrepRefs appends compact Guardrail #13 references (question IDs and
// agentink-cli answer commands only, NEVER raw owner answer text) capped at
// maxInlineIDs with a mission resume pointer when more exist (ADR 0077).
func formatPrepRefs(missionID string, confirmedIDs []string, maxInline int) string {
	if len(confirmedIDs) == 0 {
		return ""
	}

	if maxInline <= 0 {
		return fmt.Sprintf("Pre-clarification answers (read via agentink-cli answer <id> --json): %d answered — run `agentink-cli mission resume %s`.", len(confirmedIDs), missionID)
	}

	if len(confirmedIDs) <= maxInline {
		return "Pre-clarification answers (read via agentink-cli answer <id> --json): " + strings.Join(confirmedIDs, ", ")
	}

	rem := len(confirmedIDs) - maxInline

	return fmt.Sprintf("Pre-clarification answers (read via agentink-cli answer <id> --json): %s (and %d more — run `agentink-cli mission resume %s`)",
		strings.Join(confirmedIDs[:maxInline], ", "), rem, missionID)
}
