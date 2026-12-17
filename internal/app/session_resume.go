package app

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func (a *App) registerSessionResumeRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/missions/{id}/resume", http.HandlerFunc(a.handleMissionResume))
}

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
	}

	var specSummary *api.SpecSummary
	if mission.Project != "" && mission.SpecID != "" {
		if card, found := a.specstore.GetSpec(mission.Project, mission.SpecID); found {
			s := card.Summary
			specSummary = &s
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

	pending := make([]api.MissionResumeQuestion, 0)
	answered := make([]api.MissionResumeQuestion, 0)

	for _, q := range linkedQs {
		if inboxdomain.IsPendingStatus(q.Status) {
			pending = append(pending, q)
		} else {
			answered = append(answered, q)
		}
	}

	if len(pending) > 0 && !whereLeftOff.WaitingForOwner {
		whereLeftOff.WaitingForOwner = true
		whereLeftOff.WaitingReason = fmt.Sprintf("%d open Inbox question(s) awaiting your answer", len(pending))
	}

	httpapi.WriteJSON(w, http.StatusOK, api.MissionResume{
		Mission:           mission,
		Spec:              specSummary,
		WhereLeftOff:      whereLeftOff,
		PendingQuestions:  pending,
		AnsweredQuestions: answered,
	})
}

func summarizeMissionActivity(m api.MissionView, recs []api.MissionActivity) api.MissionResumeState {
	st := api.MissionResumeState{
		TotalRecords: len(recs),
	}

	for _, r := range recs {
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
			if r.Text != nil && strings.TrimSpace(r.Text.Text) != "" {
				st.LastPrompt = clipResumeText(r.Text.Text, 240)
			}
		case api.ActivityTurnEnd:
			st.Turns++
			if r.Text != nil && strings.TrimSpace(r.Text.Text) != "" {
				st.LastAgentReply = clipResumeText(r.Text.Text, 380)
			}
		case api.ActivityNotification:
			if r.Text != nil && strings.TrimSpace(r.Text.Text) != "" {
				st.LastNotification = clipResumeText(r.Text.Text, 220)
			}
		}
	}

	switch m.ActivityState {
	case "awaiting_permission":
		st.WaitingForOwner = true
		if m.ActivityTool != "" {
			st.WaitingReason = "Needs permission for " + m.ActivityTool
		} else {
			st.WaitingReason = "Needs permission in terminal"
		}
	case "awaiting_prompt":
		st.WaitingForOwner = true
		st.WaitingReason = "Agent is waiting for your next reply"
	}

	st.ResumeHeadline = buildResumeHeadline(m, st)

	return st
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
