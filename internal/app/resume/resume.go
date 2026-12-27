// Package resume builds the mission resume page: what a mission did, what it
// asked, and what it waits for. It was split out of internal/app (INK-53).
package resume

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// Deps are what the Service reads; internal/app owns them.
type Deps struct {
	Missions *mission.Missions
	Activity *activitylog.Store
	Duck     *duckindex.Index
	Specs    *specdomain.Store
	Logger   *slog.Logger
	// CanRetry says whether a question's failed delivery has a target to wake.
	CanRetry func(questionID string) bool
}

// Service answers GET /v1/missions/{id}/resume.
type Service struct {
	missions  *mission.Missions
	activity  *activitylog.Store
	duck      *duckindex.Index
	specstore *specdomain.Store
	logger    *slog.Logger
	canRetry  func(questionID string) bool
}

// New builds an empty Service so the route can be mounted before the activity
// store exists; Attach fills it in.
func New() *Service { return &Service{} }

// Attach gives the Service what it reads, before the first request.
func (svc *Service) Attach(d Deps) {
	svc.missions, svc.activity, svc.duck, svc.specstore, svc.logger = d.Missions, d.Activity, d.Duck, d.Specs, d.Logger
	svc.canRetry = d.CanRetry
}

// HandleMissionResume serves GET /v1/missions/{id}/resume.
func (svc *Service) HandleMissionResume(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("app: missing mission id"))

		return
	}

	mission, ok := svc.missions.Get(id)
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

	allRecords, err := svc.activity.All(id)
	if err != nil && !errors.Is(err, activitylog.ErrNotFound) {
		svc.logger.Warn("session resume: read activity failed", "mission_id", id, "err", err)
	}

	whereLeftOff := summarizeMissionActivity(mission, allRecords)

	linkedQs, err := svc.duck.QueryMissionQuestions(r.Context(), mission.Project, mission.MissionID, rexBlock, mission.SpecID)
	if err != nil {
		svc.logger.Warn("session resume: query mission questions failed", "mission_id", id, "err", err)

		linkedQs = nil
	}

	pending, answered := splitByPending(linkedQs)
	for i := range answered {
		if answered[i].Status == inboxdomain.StatusConfirmed && answered[i].DeliveryError != "" {
			answered[i].CanRetryDelivery = svc.canRetry(answered[i].QuestionID)
		}
	}

	if len(pending) > 0 && !whereLeftOff.WaitingForOwner {
		whereLeftOff.WaitingForOwner = true
		whereLeftOff.WaitingReason = fmt.Sprintf("%d open Inbox question(s) awaiting your answer", len(pending))
	}

	httpapi.WriteJSON(w, http.StatusOK, api.MissionResume{
		Mission:           mission,
		Spec:              svc.missionSpecSummary(mission),
		WhereLeftOff:      whereLeftOff,
		PendingQuestions:  pending,
		AnsweredQuestions: answered,
	})
}

func (svc *Service) missionSpecSummary(m api.MissionView) *api.SpecSummary {
	if m.Project == "" || m.SpecID == "" {
		return nil
	}

	card, found := svc.specstore.GetSpec(m.Project, m.SpecID)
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
