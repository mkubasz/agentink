package hostd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	agentactivity "github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const kindActivity = "activity"

var errNoMission = errors.New("no such mission on this machine")

// handleActivity takes what an agent's hook saw, with the hub's own check: a record
// the hub would refuse is refused here, where the hook runs.
func (d *Daemon) handleActivity(w http.ResponseWriter, r *http.Request) {
	m := d.missions.find(r.PathValue("id"))
	if m == nil {
		httpapi.WriteError(w, http.StatusNotFound, errNoMission)

		return
	}

	var rec api.MissionActivity

	err := httpapi.Decode(r, &rec)
	if err == nil {
		err = agentactivity.ValidateAgentActivity(rec)
	}

	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	d.missions.follow(r.Context(), r.PathValue("id"), peerOf(r.Context()))

	mission := d.missions.record(m)

	switch rec.Kind {
	case api.ActivityPrompt:
		d.branches.turnBegins(r.Context(), mission)
	case api.ActivityTurnEnd:
		d.branches.turnEnds(r.Context(), mission)
	case api.ActivityToolEnd, api.ActivityToolFailed:
		d.branches.toolEnds(r.Context(), mission)
	}

	switch err := d.keepActivity(mission, rec); {
	case errors.Is(err, ErrTooLarge):
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusAccepted, struct{}{})
	}
}

func (d *Daemon) keepActivity(m missionRecord, rec api.MissionActivity) error {
	rec.MissionID, rec.Project = m.ID, m.Project

	payload, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("hostd: activity: %w", err)
	}

	_, err = d.spool.Add(&hostpb.Item{
		Kind: kindActivity, Project: m.Project, MissionId: m.ID, At: rec.At.UTC().Format(api.HostTime), Payload: payload,
	}, "")

	return err
}

// handleRegister answers a session that starts. Only the missions of the panel are
// known here; a session opened by hand hears that there is none, and its hooks say
// no more.
func (d *Daemon) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req api.RegisterMissionRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	m := d.missions.find(req.MissionID)
	if m == nil {
		httpapi.WriteError(w, http.StatusNotFound, errNoMission)

		return
	}

	d.missions.follow(r.Context(), req.MissionID, peerOf(r.Context()))

	v := viewOf(d.missions.record(m))
	httpapi.WriteJSON(w, http.StatusOK, api.RegisterMissionResponse{MissionID: v.MissionID, Project: v.Project, Mission: v})
}

func (d *Daemon) handleMissions(w http.ResponseWriter, r *http.Request) {
	q, out := r.URL.Query(), []api.MissionView{}

	for _, m := range slices.Backward(d.missions.list()) {
		rec := d.missions.record(m)
		status, project := q.Get("status"), q.Get("project")

		if (project == "" || project == rec.Project) &&
			(status == "" || status == rec.Status || (status == "active" && rec.live())) {
			out = append(out, viewOf(rec))
		}
	}

	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (d *Daemon) handleMission(w http.ResponseWriter, r *http.Request) {
	m := d.missions.find(r.PathValue("id"))
	if m == nil {
		httpapi.WriteError(w, http.StatusNotFound, errNoMission)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, viewOf(d.missions.record(m)))
}

// viewOf shows a mission to `agentink-cli` on this machine, where its directory is.
func viewOf(r missionRecord) api.MissionView {
	v := api.MissionView{
		MissionID: r.ID, Project: r.Project, Cwd: r.Dir, SpecID: r.SpecID, Workflow: r.Workflow, Profile: r.Profile, Model: r.Model,
		Effort: r.Effort, RuntimeKind: rex.RuntimeKindRex, Status: r.Status, HostNote: r.Note, Reason: r.Reason, ExitCode: r.ExitCode,
		HostSkipped: r.Skipped, Origin: runtime.OriginPanel, CreatedAt: r.Created, UpdatedAt: r.Changed,
	}

	if r.Handle != nil {
		v.Handle = maps.Clone(r.Handle.Data)
	}

	if !r.live() {
		v.FinishedAt = &r.Changed
	}

	return v
}

func (d *Daemon) handleProjects(w http.ResponseWriter, _ *http.Request) {
	dirs, out := d.projects.all(), []api.Project{}
	for _, slug := range slices.Sorted(maps.Keys(dirs)) {
		out = append(out, api.Project{Slug: slug, Name: slug, Path: dirs[slug], SpecsDir: "docs/specs"})
	}

	httpapi.WriteJSON(w, http.StatusOK, out)
}

// handleAddProject answers when the repository is there. When `agentink-cli` goes away
// before, the clone ends with it.
func (d *Daemon) handleAddProject(w http.ResponseWriter, r *http.Request) {
	var req api.HostProjectRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	rc := http.NewResponseController(w)
	if err := errors.Join(rc.SetReadDeadline(time.Time{}), rc.SetWriteDeadline(time.Time{})); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	dir, err := d.projects.add(r.Context(), req.Slug, req.Dir, req.URL)

	switch {
	case errors.Is(err, ErrOtherDir), errors.Is(err, ErrOtherRepo):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, context.Canceled): // nobody listens any more
	case err != nil:
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, api.HostProjectResponse{Slug: req.Slug, Dir: dir, Allowed: slices.Contains(d.Status().Projects, req.Slug)})
	}
}
