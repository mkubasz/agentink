package manage

import (
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

// HandleListEquipment serves GET /v1/scout/equipment.
func (h *Handler) HandleListEquipment(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.ListEquipment())
}

// HandleUpsertEquipment serves PUT /v1/scout/equipment/{id}.
func (h *Handler) HandleUpsertEquipment(w http.ResponseWriter, r *http.Request) {
	var req api.UpsertScoutEquipmentRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	item, err := h.UpsertEquipment(r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, item)
}

// HandleDeleteEquipment serves DELETE /v1/scout/equipment/{id}.
func (h *Handler) HandleDeleteEquipment(w http.ResponseWriter, r *http.Request) {
	if err := h.DeleteEquipment(r.PathValue("id")); err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// HandleListExpeditions serves GET /v1/scout/expeditions.
func (h *Handler) HandleListExpeditions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows := h.ListExpeditions(domain.ExpeditionFilter{
		Project: q.Get("project"),
		Status:  q.Get("status"),
	})

	httpapi.WriteJSON(w, http.StatusOK, rows)
}

// HandleCreateExpedition serves POST /v1/scout/expeditions.
func (h *Handler) HandleCreateExpedition(w http.ResponseWriter, r *http.Request) {
	var req api.CreateScoutExpeditionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	exp, err := h.CreateExpedition(r.Context(), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusCreated, exp)
}

// HandleGetExpedition serves GET /v1/scout/expeditions/{id}.
func (h *Handler) HandleGetExpedition(w http.ResponseWriter, r *http.Request) {
	exp, err := h.GetExpedition(r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleUpdatePlan serves PUT /v1/scout/expeditions/{id}/plan.
func (h *Handler) HandleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateScoutPlanRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	exp, err := h.UpdatePlan(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandlePreviewExpedition serves GET /v1/scout/expeditions/{id}/preview.
func (h *Handler) HandlePreviewExpedition(w http.ResponseWriter, r *http.Request) {
	resp, err := h.PreviewExpedition(r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleLaunchExpedition serves POST /v1/scout/expeditions/{id}/launch.
func (h *Handler) HandleLaunchExpedition(w http.ResponseWriter, r *http.Request) {
	exp, err := h.LaunchExpedition(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleUpdateWaypoint serves POST /v1/scout/expeditions/{id}/waypoints/{wpId}.
func (h *Handler) HandleUpdateWaypoint(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateScoutWaypointRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	exp, err := h.UpdateWaypoint(r.Context(), r.PathValue("id"), r.PathValue("wpId"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleAppendNote serves POST /v1/scout/expeditions/{id}/notes.
func (h *Handler) HandleAppendNote(w http.ResponseWriter, r *http.Request) {
	var req api.AppendScoutNoteRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	exp, err := h.AppendNote(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleSaveReport serves POST /v1/scout/expeditions/{id}/report.
func (h *Handler) HandleSaveReport(w http.ResponseWriter, r *http.Request) {
	var req api.SaveScoutReportRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	exp, err := h.SaveReport(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleExportReport serves POST /v1/scout/expeditions/{id}/export.
func (h *Handler) HandleExportReport(w http.ResponseWriter, r *http.Request) {
	var req api.ExportScoutReportRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.ExportReport(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleFocusExpedition serves POST /v1/scout/expeditions/{id}/focus.
func (h *Handler) HandleFocusExpedition(w http.ResponseWriter, r *http.Request) {
	resp, err := h.FocusExpedition(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleSendInputExpedition serves POST /v1/scout/expeditions/{id}/input.
func (h *Handler) HandleSendInputExpedition(w http.ResponseWriter, r *http.Request) {
	var req api.SendMissionInputRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.SendInputExpedition(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleStopExpedition serves POST /v1/scout/expeditions/{id}/stop.
func (h *Handler) HandleStopExpedition(w http.ResponseWriter, r *http.Request) {
	exp, err := h.StopExpedition(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, exp)
}

// HandleGetSandbox serves GET /v1/scout/expeditions/{id}/sandbox.
func (h *Handler) HandleGetSandbox(w http.ResponseWriter, r *http.Request) {
	status, err := h.GetSandboxContext(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, status)
}

// HandleInitSandbox serves POST /v1/scout/expeditions/{id}/sandbox/init.
func (h *Handler) HandleInitSandbox(w http.ResponseWriter, r *http.Request) {
	var req api.InitScoutSandboxRequest
	if r.ContentLength > 0 {
		if err := httpapi.Decode(r, &req); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)

			return
		}
	}

	status, err := h.InitSandbox(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, status)
}

// HandleStartSandbox serves POST /v1/scout/expeditions/{id}/sandbox/start.
func (h *Handler) HandleStartSandbox(w http.ResponseWriter, r *http.Request) {
	status, err := h.StartSandbox(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	code := http.StatusOK
	if status.RunnerState == domain.SandboxRunnerStarting {
		code = http.StatusAccepted
	}

	httpapi.WriteJSON(w, code, status)
}

// HandleStopSandbox serves POST /v1/scout/expeditions/{id}/sandbox/stop.
func (h *Handler) HandleStopSandbox(w http.ResponseWriter, r *http.Request) {
	status, err := h.StopSandbox(r.Context(), r.PathValue("id"))
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, status)
}

// HandleSaveSandboxFile serves PUT /v1/scout/expeditions/{id}/sandbox/file.
func (h *Handler) HandleSaveSandboxFile(w http.ResponseWriter, r *http.Request) {
	var req api.SaveScoutSandboxFileRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.SaveSandboxFile(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeScoutError(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

func writeScoutError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrLaunchDisabled):
		httpapi.WriteError(w, http.StatusForbidden, err)
	case errors.Is(err, domain.ErrExpeditionNotFound), errors.Is(err, domain.ErrWaypointNotFound),
		errors.Is(err, domain.ErrEquipmentUnknown), errors.Is(err, ErrProjectNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrBuiltinProtected), errors.Is(err, domain.ErrNoReportToExport),
		errors.Is(err, domain.ErrExpeditionNotRunning), errors.Is(err, domain.ErrSandboxNotInitialized):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrAPIRuntimePending):
		httpapi.WriteError(w, http.StatusNotImplemented, err)
	case errors.Is(err, ErrRuntimeUnavailable), errors.Is(err, domain.ErrSandboxRuntimeMissing):
		httpapi.WriteError(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, domain.ErrSandboxFileTooLarge):
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, err)
	case errors.Is(err, domain.ErrSandboxFileBinary):
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, err)
	case errors.Is(err, domain.ErrEmptyTopic), errors.Is(err, domain.ErrBadWaypointStatus),
		errors.Is(err, domain.ErrEmptyWaypoints), errors.Is(err, domain.ErrEmptyMessage),
		errors.Is(err, domain.ErrEmptyReport), errors.Is(err, domain.ErrBadRuntimeMode), errors.Is(err, domain.ErrBadCampaignRef),
		errors.Is(err, domain.ErrBadEquipmentID), errors.Is(err, domain.ErrBadEnvVarName),
		errors.Is(err, domain.ErrBadExportPath), errors.Is(err, domain.ErrBadSandboxFilePath):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
