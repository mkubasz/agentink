package dispatchmission

import (
	"maps"
	"slices"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// heldLocked is who works in which folder. A folder that Rex was asked to open a pane
// in is held until it answers, whatever happened meanwhile to the mission. After those
// come the ended missions whose agent may still run.
func (h *Handler) heldLocked() map[string]mission.Holder {
	held := map[string]mission.Holder{}
	add := func(dir string, holder mission.Holder) {
		folder := h.folders.Of(dir)
		if _, taken := held[folder]; folder != "" && !taken {
			held[folder] = holder
		}
	}

	for _, m := range h.missions.InFolders() {
		add(m.Cwd, mission.Holder{MissionID: m.MissionID})
	}

	for _, id := range slices.Sorted(maps.Keys(h.opening)) {
		add(h.opening[id], mission.Holder{MissionID: id})
	}

	for _, m := range h.missions.UnsureInFolders() {
		add(m.Cwd, mission.Holder{MissionID: m.MissionID, Unsure: true})
	}

	return held
}

// FolderHolder is the other mission that holds the folder of this one now.
func (h *Handler) FolderHolder(missionID string) (mission.Holder, bool) {
	m, ok := h.missions.Get(missionID)
	if !ok {
		return mission.Holder{}, false
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	holder, held := h.heldLocked()[h.folders.Of(m.Cwd)]
	if holder.MissionID == missionID {
		return mission.Holder{}, false
	}

	return holder, held
}

// waitsLocked says what the missions of the queue wait for, with more ones at its end.
func (h *Handler) waitsLocked(more ...queuedMission) map[string]api.MissionWait {
	waiting := make([]mission.Waiter, 0, len(h.queue)+len(more))
	for _, q := range slices.Concat(h.queue, more) {
		if q.stopping {
			continue
		}

		var prepState string
		if cur, ok := h.missions.Get(q.MissionID); ok {
			prepState = cur.PrepState
		}

		waiting = append(waiting, mission.Waiter{
			MissionID:     q.MissionID,
			Folder:        h.folders.Of(q.Cwd),
			Share:         q.ShareFolder,
			Restored:      q.restored,
			DependsOn:     q.DependsOn,
			NotBefore:     q.NotBefore,
			PreClarify:    q.PreClarify,
			PrepState:     prepState,
			OpenPrepCount: h.openPrepCount(q.MissionID),
		})
	}

	return mission.DecideQueue(mission.QueueInput{
		Waiting:   waiting,
		Held:      h.heldLocked(),
		Silent:    !h.answered,
		InFlight:  h.missions.InFlightCount(),
		MaxActive: h.effectiveMaxActive(),
		Now:       h.now().UTC(),
		Lookup:    h.missions.Get,
	})
}

// showWaits says in the views of queued missions what each of them waits for.
func (h *Handler) showWaits(views []api.MissionView) {
	queued := func(m api.MissionView) bool { return m.Status == mission.MissionStatusQueued && m.Host == "" }
	if !slices.ContainsFunc(views, queued) {
		return
	}

	h.mu.Lock()
	waits := h.waitsLocked()
	h.mu.Unlock()

	for i, m := range views {
		wait, ok := waits[m.MissionID]
		if h.dispatchNotify == nil {
			wait, ok = api.MissionWait{Reason: mission.WaitsForLaunching}, true
		}

		if ok && queued(m) {
			folderWait := wait.Reason == mission.WaitsForFolder || wait.Reason == mission.WaitsForUnsureFolder
			wait.CanWorktree = folderWait && wait.MissionID != "" && canWorktree(m)
			views[i].WaitsFor = &wait
		}
	}
}

// shown is a mission as it is now, with what it waits for.
func (h *Handler) shown(missionID string) api.MissionView {
	view, _ := h.missions.Get(missionID)
	views := []api.MissionView{view}
	h.showWaits(views)

	return views[0]
}

// takeFolder reserves the folder of a mission that starts outside the queue. It
// comes back with opened, once Rex has answered.
func (h *Handler) takeFolder(missionID, dir string, share bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, busy := h.opening[missionID]; busy {
		return runtime.ErrMissionAlreadyActive // Rex has not answered its last launch
	}

	if holder, held := h.heldLocked()[h.folders.Of(dir)]; held && !share {
		return &mission.FolderHeldError{Holder: holder}
	}

	h.opening[missionID] = dir

	return nil
}

// opened says that Rex has answered and its answer is written down: from here on
// the mission's own state says whether it holds its folder.
func (h *Handler) opened(missionID string) {
	h.mu.Lock()
	delete(h.opening, missionID)
	h.mu.Unlock()

	h.signalDispatch()
}
