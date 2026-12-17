// Package manageworkflow serves HTTP CRUD for AgentInk's workflow preset library,
// per-project .agentink/workflow.json + .agentink/spec-flow.yaml authoring, and
// external agent transformation prompt generation.
package manageworkflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// EventWorkflowUpdated is emitted when a project's workflow definition changes.
const EventWorkflowUpdated = "WorkflowUpdated"

// Projects resolves registered repositories.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Scanner rescans a project workspace after its workflow changes.
type Scanner interface {
	ScanProject(ctx context.Context, proj api.Project) error
}

// Publisher broadcasts workflow change notifications on the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Handler serves workflow preset and per-project workflow endpoints.
type Handler struct {
	projects Projects
	library  *workflowkit.WorkflowLibrary
	scanner  Scanner
	bus      Publisher
	now      func() time.Time
}

// New constructs a workflow management HTTP handler.
func New(projects Projects, library *workflowkit.WorkflowLibrary, scanner Scanner, bus Publisher, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{
		projects: projects,
		library:  library,
		scanner:  scanner,
		bus:      bus,
		now:      now,
	}
}

// HandleListPresets serves GET /v1/workflow-presets.
func (h *Handler) HandleListPresets(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, api.WorkflowPresetsResponse{
		Presets: h.library.List(),
	})
}

// HandleSavePreset serves PUT /v1/workflow-presets/{id}.
func (h *Handler) HandleSavePreset(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))

	var req api.SaveWorkflowPresetRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	preset, err := h.library.Save(id, req.Definition, req.ContentYAML)
	if err != nil {
		writeWorkflowErr(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, preset)
}

// HandleDeletePreset serves DELETE /v1/workflow-presets/{id}.
func (h *Handler) HandleDeletePreset(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := h.library.Delete(id); err != nil {
		writeWorkflowErr(w, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}

// HandleGetProjectWorkflow serves GET /v1/projects/{slug}/workflow.
func (h *Handler) HandleGetProjectWorkflow(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))

	proj, err := h.projects.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("workflow: project %q not found", slug))

		return
	}

	wf, source, content, contentYAML, hasCustom, loadErr := workflowkit.LoadProjectWorkflowBundle(proj.Path)
	resp := api.ProjectWorkflow{
		Project:          proj.Slug,
		Definition:       wf,
		Source:           source,
		ContentYAML:      contentYAML,
		Content:          content,
		HasCustomContent: hasCustom,
	}

	if loadErr != nil {
		resp.Error = loadErr.Error()
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// HandleSaveProjectWorkflow serves PUT /v1/projects/{slug}/workflow.
func (h *Handler) HandleSaveProjectWorkflow(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))

	proj, err := h.projects.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("workflow: project %q not found", slug))

		return
	}

	if strings.TrimSpace(proj.Path) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("workflow: project has no local repository path"))

		return
	}

	var req api.SaveWorkflowRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	cleanWF, content, contentYAML, err := workflowkit.SaveProjectWorkflow(proj.Path, req.Definition, req.ContentYAML)
	if err != nil {
		writeWorkflowErr(w, err)

		return
	}

	if h.scanner != nil {
		_ = h.scanner.ScanProject(r.Context(), proj)
	}

	h.emitUpdated(r.Context(), proj.Slug, cleanWF.ID)

	httpapi.WriteJSON(w, http.StatusOK, api.ProjectWorkflow{
		Project:          proj.Slug,
		Definition:       cleanWF,
		Source:           "file",
		ContentYAML:      contentYAML,
		Content:          content,
		HasCustomContent: strings.TrimSpace(req.ContentYAML) != "",
	})
}

// HandleTransformPrompt serves POST /v1/workflows/transform-prompt.
func (h *Handler) HandleTransformPrompt(w http.ResponseWriter, r *http.Request) {
	var req api.TransformPromptRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if req.Workflow == nil && strings.TrimSpace(req.Project) != "" {
		if proj, err := h.projects.Get(strings.TrimSpace(req.Project)); err == nil {
			wf, _, _, yml, _, _ := workflowkit.LoadProjectWorkflowBundle(proj.Path)
			req.Workflow = &wf

			if strings.TrimSpace(req.ContentYAML) == "" {
				req.ContentYAML = yml
			}
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, workflowkit.BuildTransformPrompt(req))
}

func (h *Handler) emitUpdated(ctx context.Context, slug, workflowID string) {
	if h.bus == nil {
		return
	}

	raw, err := json.Marshal(map[string]string{
		"project":     slug,
		"workflow_id": workflowID,
	})
	if err != nil {
		return
	}

	now := h.now().UTC()
	_ = h.bus.Publish(ctx, eventlog.Envelope{
		ID:      eventlog.NewID(now),
		Type:    EventWorkflowUpdated,
		At:      now,
		Project: slug,
		Subject: "workflow/" + slug,
		Rev:     1,
		Data:    raw,
	})
}

func writeWorkflowErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workflowkit.ErrPresetNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, workflowkit.ErrBuiltinPreset):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, workflowkit.ErrInvalidWorkflow), errors.Is(err, workflowkit.ErrInvalidWorkflowContent):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
