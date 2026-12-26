package dispatchmission

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// folders says which folder a mission writes in, for the rule that one mission at a
// time works in a folder.
type folders struct {
	projects Projects
	dataDir  string

	mu    sync.Mutex
	roots []string          // the registered ones that known was read with
	known map[string]string // a mission's directory to its folder
}

// of is the folder that a mission in dir holds: a directory of a mission's own, else
// the project around it. It is empty for the hub's own data folder, where missions
// without a project work side by side.
func (f *folders) of(dir string) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		resolved = dir // it is not made yet
	}

	if own, ok := gitworktree.Around(resolved); ok {
		return own
	}

	return f.around(dir)
}

// project is the folder of the registered project that dir lies in, or dir itself.
func (f *folders) project(dir string) string {
	return cmp.Or(f.around(dir), dir)
}

// around is the registered project around dir, or dir itself with its links resolved.
// It is empty in the hub's own data folder.
func (f *folders) around(dir string) string {
	var roots []string

	for _, p := range f.projects.List() {
		if p.Path != "" {
			roots = append(roots, p.Path)
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.known == nil || !slices.Equal(roots, f.roots) {
		f.roots, f.known = roots, map[string]string{}
	}

	if folder, ok := f.known[dir]; ok {
		return folder
	}

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return folderAround(filepath.Clean(dir), f.dataDir, roots)
	}

	folder := folderAround(resolved, f.dataDir, roots)
	if resolved == dir { // a link may lead elsewhere the next time
		f.known[dir] = folder
	}

	return folder
}

// folderAround is the innermost of the roots and the data folder that holds dir. It
// compares directories, not names: a disk may take two spellings for one.
func folderAround(dir, dataDir string, roots []string) string {
	data, _ := os.Stat(dataDir)
	infos := make([]os.FileInfo, len(roots))

	for i, root := range roots {
		infos[i], _ = os.Stat(root)
	}

	for at := dir; ; at = filepath.Dir(at) {
		if info, err := os.Stat(at); err == nil { //nolint:gosec // it only compares folders, on the local-only launch surface
			is := func(other os.FileInfo) bool { return other != nil && os.SameFile(info, other) }

			if i := slices.IndexFunc(infos, is); i >= 0 {
				return roots[i]
			}

			if is(data) {
				return ""
			}
		}

		if at == filepath.Dir(at) {
			return dir
		}
	}
}

// heldLocked is who works in which folder. A folder that Rex was asked to open a pane
// in is held until it answers, whatever happened meanwhile to the mission. After those
// come the ended missions whose agent may still run.
func (h *Handler) heldLocked() map[string]mission.Holder {
	held := map[string]mission.Holder{}
	add := func(dir string, holder mission.Holder) {
		folder := h.folders.of(dir)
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

	holder, held := h.heldLocked()[h.folders.of(m.Cwd)]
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

		waiting = append(waiting, mission.Waiter{
			MissionID: q.MissionID, Folder: h.folders.of(q.Cwd), Share: q.ShareFolder, Restored: q.restored,
		})
	}

	return mission.DecideQueue(mission.QueueInput{
		Waiting: waiting, Held: h.heldLocked(), Silent: !h.answered,
		InFlight: h.missions.InFlightCount(), MaxActive: h.effectiveMaxActive(),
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
			wait.CanWorktree = wait.MissionID != "" && canWorktree(m)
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

	if holder, held := h.heldLocked()[h.folders.of(dir)]; held && !share {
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
