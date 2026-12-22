package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"

	"github.com/mkubasz/agentink/internal/agents/cleanworktree"
	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// worktreeRoutes lets the owner have a mission's own directory removed (ADR 0033).
// Only the panel does it: an agent on the socket cannot take away another's files.
func (a *App) worktreeRoutes() {
	clean := cleanworktree.New(cleanworktree.Options{Bus: a.bus, Missions: a.missions, LastLook: a.lastLookAtChanges})
	a.webMux.Handle("DELETE /v1/missions/{id}/worktree", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, http.HandlerFunc(clean.HandleRemove)))
}

// lastLookAtChanges records what a mission changed while its files are still there. The
// removal goes on when the page is closed, and so does the look before it.
func (a *App) lastLookAtChanges(ctx context.Context, mission api.MissionView) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), missionChangesTimeout)
	defer cancel()

	if _, err := a.recordChanges.Current(ctx, mission); err != nil && !errors.Is(err, recordchanges.ErrNoRecord) {
		a.logger.WarnContext(ctx, "mission changes: the last look before the removal failed", "mission_id", mission.MissionID, "err", err)
	}
}

// missionRepo opens the repository that the mission works in. When the mission's own
// directory is gone its commits are read from the project's repository, and no file on
// disk is.
func (a *App) missionRepo(ctx context.Context, mission api.MissionView) (missionRepo, error) {
	if workdir, ok := a.missionWorkdir(mission); ok {
		return openMissionRepo(ctx, workdir)
	}

	w := mission.Worktree
	if w == nil || gitworktree.IsCheckout(w.Dir) {
		return missionRepo{}, errMissionNoWorkdir
	}

	project, ok := a.missionWorkdir(api.MissionView{Project: mission.Project})
	if !ok {
		return missionRepo{}, errMissionNoWorkdir
	}

	repo, err := openMissionRepo(ctx, project)
	if err != nil {
		return missionRepo{}, err
	}

	repo.dirGone, repo.head, repo.Folder = true, "", recordchanges.Folder{Root: w.Dir}

	for _, last := range []string{w.Commit, "refs/heads/" + w.Branch} {
		if last == "" {
			continue
		}

		if commit, err := repo.commit(ctx, last); err == nil {
			repo.head = commit

			break
		}
	}

	return repo, nil
}

// writeMissionRepoError answers for a mission whose repository cannot be read.
func writeMissionRepoError(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity
	if errors.Is(err, errMissionNoWorkdir) {
		status = http.StatusNotFound
	}

	httpapi.WriteError(w, status, err)
}

// committedLater compares what the mission left uncommitted with what somebody has
// committed since, for the files of a directory that is gone.
func committedLater(ctx context.Context, repo missionRepo, log *agentsdomain.ChangeLog, files []api.MissionChangedFile) {
	var wg sync.WaitGroup

	slots := make(chan struct{}, parallelDiffs)

	for i := range files {
		f := &files[i]
		if !log.Paths[f.Path].Uncommitted {
			continue
		}

		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			sum := "" // the file is deleted
			if content, err := repo.git.File(ctx, f.At, f.Path, maxFileViewBytes); err == nil {
				sum = contentHash(string(content))
			} else if !errors.Is(err, os.ErrNotExist) {
				return // too big to compare: the record's own word stays
			}

			f.ChangedAfterEnd, f.SHA256 = sum != f.SHA256, sum
		})
	}

	wg.Wait()
}
