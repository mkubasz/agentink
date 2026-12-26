package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var questionULIDRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

func (a *App) handleMissionResume(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("app: missing mission id"))

		return
	}

	mission, ok := a.missions.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("app: unknown mission %q", id))

		return
	}

	rexBlock := ""
	if mission.Handle != nil {
		rexBlock = strings.TrimSpace(mission.Handle["block"])
		if rexBlock == "" {
			rexBlock = strings.TrimSpace(mission.Handle["rex_block"])
		}
	}

	allRecords, err := a.activity.All(id)
	if err != nil && !errors.Is(err, activitylog.ErrNotFound) {
		a.logger.Warn("session resume: read activity failed", "mission_id", id, "err", err)
	}

	whereLeftOff := summarizeMissionActivity(mission, allRecords)

	linkedQs, err := a.duck.QueryMissionQuestions(r.Context(), mission.Project, mission.MissionID, rexBlock, mission.SpecID)
	if err != nil {
		a.logger.Warn("session resume: query mission questions failed", "mission_id", id, "err", err)

		linkedQs = nil
	}

	pending, answered := splitByPending(linkedQs)
	for i := range answered {
		if answered[i].Status == inboxdomain.StatusConfirmed && answered[i].DeliveryError != "" {
			answered[i].CanRetryDelivery = a.canRetryDelivery(answered[i].QuestionID)
		}
	}

	if len(pending) > 0 && !whereLeftOff.WaitingForOwner {
		whereLeftOff.WaitingForOwner = true
		whereLeftOff.WaitingReason = fmt.Sprintf("%d open Inbox question(s) awaiting your answer", len(pending))
	}

	httpapi.WriteJSON(w, http.StatusOK, api.MissionResume{
		Mission:           mission,
		Spec:              a.missionSpecSummary(mission),
		WhereLeftOff:      whereLeftOff,
		PendingQuestions:  pending,
		AnsweredQuestions: answered,
	})
}

func (a *App) missionSpecSummary(m api.MissionView) *api.SpecSummary {
	if m.Project == "" || m.SpecID == "" {
		return nil
	}

	card, found := a.specstore.GetSpec(m.Project, m.SpecID)
	if !found {
		return nil
	}

	return &card.Summary
}

// splitByPending never returns nil slices: the panel reads both as JSON arrays.
func splitByPending(qs []api.MissionResumeQuestion) (pending, answered []api.MissionResumeQuestion) {
	pending = make([]api.MissionResumeQuestion, 0)
	answered = make([]api.MissionResumeQuestion, 0)

	for _, q := range qs {
		if inboxdomain.IsPendingStatus(q.Status) {
			pending = append(pending, q)
		} else {
			answered = append(answered, q)
		}
	}

	return pending, answered
}

func summarizeMissionActivity(m api.MissionView, recs []api.MissionActivity) api.MissionResumeState {
	st := api.MissionResumeState{
		TotalRecords: len(recs),
	}

	for _, r := range recs {
		addActivityToResume(&st, r)
	}

	st.WaitingForOwner, st.WaitingReason = waitingForOwner(m)
	st.ResumeHeadline = buildResumeHeadline(m, st)

	return st
}

func addActivityToResume(st *api.MissionResumeState, r api.MissionActivity) {
	at := r.At
	st.LastKind = r.Kind
	st.LastAt = &at

	if r.Tool != "" {
		st.LastTool = r.Tool
	}

	switch r.Kind {
	case api.ActivityToolStart:
		st.ToolCalls++
	case api.ActivityToolFailed:
		st.ToolFailures++
	case api.ActivityPrompt:
		keepResumeText(&st.LastPrompt, r.Text, 240)
	case api.ActivityTurnEnd:
		st.Turns++

		keepResumeText(&st.LastAgentReply, r.Text, 380)
	case api.ActivityNotification:
		keepResumeText(&st.LastNotification, r.Text, 220)
	}
}

// keepResumeText leaves dst alone when the record carries no words, so a later
// empty record does not hide the last real one.
func keepResumeText(dst *string, text *api.ClippedText, maxLen int) {
	if text != nil && strings.TrimSpace(text.Text) != "" {
		*dst = clipResumeText(text.Text, maxLen)
	}
}

func waitingForOwner(m api.MissionView) (bool, string) {
	switch m.ActivityState {
	case "awaiting_permission":
		if m.ActivityTool != "" {
			return true, "Needs permission for " + m.ActivityTool
		}

		return true, "Needs permission in terminal"
	case "awaiting_prompt":
		return true, "Agent is waiting for your next reply"
	default:
		return false, ""
	}
}

func buildResumeHeadline(m api.MissionView, st api.MissionResumeState) string {
	switch {
	case st.WaitingForOwner && st.WaitingReason != "":
		return st.WaitingReason
	case m.Status == "running" && st.LastTool != "":
		return fmt.Sprintf("Running — last tool %s (%d tool calls, %d turns)", st.LastTool, st.ToolCalls, st.Turns)
	case m.Status == "running":
		return fmt.Sprintf("Running (%d activity records)", st.TotalRecords)
	case m.Status == "finished":
		return fmt.Sprintf("Finished after %d turns and %d tool calls", st.Turns, st.ToolCalls)
	case m.Status == "failed":
		if m.Reason != "" {
			return "Failed: " + clipResumeText(m.Reason, 160)
		}

		return "Failed"
	case m.Status == "stopped":
		return fmt.Sprintf("Stopped (%d turns, %d tool calls)", st.Turns, st.ToolCalls)
	default:
		return fmt.Sprintf("Status: %s (%d activity records)", m.Status, st.TotalRecords)
	}
}

func clipResumeText(raw string, maxLen int) string {
	s := strings.TrimSpace(raw)
	if len(s) <= maxLen {
		return s
	}

	return strings.TrimSpace(s[:maxLen-1]) + "…"
}

// canRetryDelivery reports whether questionID has a target that the delivery
// worker wakes: a rex pane while Rex delivery is on (ADR 0023), or a registered
// machine (ADR 0022).
func (a *App) canRetryDelivery(questionID string) bool {
	return a.deliver.CanRetry(questionID)
}

// handleRetryDelivery handles POST /v1/questions/{id}/retry-delivery by
// enqueuing one async rex wake onto deliveranswer.Worker (ADR 0023).
func (a *App) handleRetryDelivery(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !questionULIDRe.MatchString(id) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("deliveranswer: question id must be a 26-character ULID"))

		return
	}

	q, ok := a.questions.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("deliveranswer: unknown question %q", id))

		return
	}

	if q.Status != inboxdomain.StatusConfirmed {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("deliveranswer: question %s is in status %q, want confirmed", id, q.Status))

		return
	}

	if strings.TrimSpace(q.DeliveryError) == "" {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("deliveranswer: question %s has no delivery failure to retry", id))

		return
	}

	if !a.canRetryDelivery(id) {
		httpapi.WriteError(w, http.StatusConflict, deliveranswer.ErrNoRexTarget)

		return
	}

	if err := a.deliver.RetryQuestion(r.Context(), q.Project, id); err != nil {
		httpapi.WriteError(w, mapRetryDeliveryErr(err), err)

		return
	}

	httpapi.WriteJSON(w, http.StatusAccepted, api.RetryDeliveryResponse{
		Queued:     true,
		QuestionID: id,
	})
}

func mapRetryDeliveryErr(err error) int {
	switch {
	case errors.Is(err, deliveranswer.ErrRetryAlreadyInFlight),
		errors.Is(err, deliveranswer.ErrNoRexTarget):
		return http.StatusConflict
	case errors.Is(err, deliveranswer.ErrQueueFull):
		return http.StatusTooManyRequests
	case errors.Is(err, deliveranswer.ErrWorkerClosed):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func extractDeliveryFailedReason(raw json.RawMessage) string {
	var d struct {
		Reason string `json:"reason"`
	}

	_ = json.Unmarshal(raw, &d)

	return deliveranswer.SanitizeReason(d.Reason)
}

// recoverDelivery acts on the wakes the last run left behind (ADR 0053): one
// whose effect never started runs once now; one that was attempted is not typed
// again, and the owner sees DeliveryFailed with the retry button instead.
func (a *App) recoverDelivery(ctx context.Context) {
	n, err := a.deliver.Recover(ctx)
	if err != nil {
		a.logger.Warn("delivery recovery incomplete", "err", err)
	}

	if n > 0 {
		a.logger.Info("delivery recovery", "intents", n)
	}
}
