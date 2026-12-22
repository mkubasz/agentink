package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// recordTimeout leaves time to show the list when the look at the folder is slow.
const recordTimeout = 3 * time.Second

// What a list of changes says about itself.
const (
	noteNoStart    = "no_start"
	noteBaseGone   = "base_gone"
	noteIncomplete = "incomplete"
	noteNotStarted = "not_started"
	noteDirGone    = "dir_gone"
)

// missionChanges is the list as the record of the mission's folder has it. A
// mission from before the hub kept one gets the comparison of that time.
func (a *App) missionChanges(ctx context.Context, repo missionRepo, mission api.MissionView) (api.MissionChangesResponse, error) {
	resp := api.MissionChangesResponse{Root: repo.Root, Base: missionChangesBase, BaseCommit: repo.head}

	if mission.StartedAt == nil || recordchanges.Unmade(mission) {
		// What lies in the folder is somebody else's.
		resp.Files, resp.Notes = []api.MissionChangedFile{}, append(resp.Notes, noteNotStarted)

		return resp, nil
	}

	looking, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()

	log, err := a.recordChanges.Current(looking, mission)
	if errors.Is(err, recordchanges.ErrNoRecord) {
		err = a.changesWithoutStart(ctx, repo, mission, &resp)
	} else {
		if err != nil {
			a.logger.WarnContext(ctx, "mission changes: the last look failed", "mission_id", mission.MissionID, "err", err)

			log.Incomplete = true
		}

		err = recordedChanges(ctx, repo, mission, log, &resp)
	}

	if err != nil {
		return resp, err
	}

	if repo.dirGone {
		resp.Notes = append(resp.Notes, noteDirGone)
	}

	finishMissionChanges(ctx, &resp, a.moduleMarks(ctx, repo, mission.Project))

	return resp, nil
}

// recordedChanges lists the paths of the record, each compared between its two
// sides.
func recordedChanges(ctx context.Context, repo missionRepo, mission api.MissionView, log agentsdomain.ChangeLog, resp *api.MissionChangesResponse) error {
	versions, err := repo.versions(ctx, mission, log)
	if err != nil {
		return err
	}

	resp.StartCommit, resp.Truncated = versions.start, log.Truncated

	if versions.gone {
		resp.Notes = append(resp.Notes, noteBaseGone)
	}

	if log.Incomplete {
		resp.Notes = append(resp.Notes, noteIncomplete)
	}

	rows := recordedRows(repo, versions, &log)
	compared := map[sides][]string{}

	for _, row := range rows {
		if !row.Untracked {
			between := sides{row.Base, row.At}
			compared[between] = append(compared[between], row.Path)
		}
	}

	diffs, err := repo.diffs(ctx, compared)
	if err != nil {
		return err
	}

	for _, row := range rows {
		if diff, differs := diffs[sides{row.Base, row.At}][row.Path]; differs {
			diff.fill(&row)
		} else if !row.Untracked && !row.ChangedAfterEnd {
			continue // it is again as it was
		}

		if row.Status == agentsdomain.ChangeAdded {
			row.Base = ""
		}

		resp.Files = append(resp.Files, row)
	}

	if repo.dirGone {
		committedLater(ctx, repo, &log, resp.Files)
	}

	return nameLeftFiles(ctx, repo, &log, resp.Files)
}

// nameLeftFiles says where the files are that the mission left on a branch the
// folder is not on: the branch, or the commit when no branch has a name for it.
// Their content is the one of that commit, not the one on disk.
func nameLeftFiles(ctx context.Context, repo missionRepo, log *agentsdomain.ChangeLog, files []api.MissionChangedFile) error {
	left := map[string][]string{} // by commit

	for _, f := range files {
		if log.Paths[f.Path].LeftAt(f.At) {
			left[f.At] = append(left[f.At], f.Path)
		}
	}

	branches := repo.branchesOf(ctx, slices.Collect(maps.Keys(left)))
	contents := map[string]map[string]string{}

	for commit, paths := range left {
		blobs, err := repo.blobs(ctx, commit, paths)
		if err != nil {
			return err
		}

		contents[commit] = blobs
	}

	for i := range files {
		if f := &files[i]; left[f.At] != nil && log.Paths[f.Path].LeftAt(f.At) {
			f.Branch = cmp.Or(branches[f.At], f.At[:min(len(f.At), shortCommit)])
			f.SHA256 = contents[f.At][f.Path]
		}
	}

	return nil
}

// shortCommit is as much of a commit's name as people read.
const shortCommit = 7

// recordedRows is what the record alone says about its paths, and the sides to
// compare each between.
func recordedRows(repo missionRepo, versions missionVersions, log *agentsdomain.ChangeLog) []api.MissionChangedFile {
	var rows []api.MissionChangedFile

	budget := int64(maxUntrackedCountBytes)

	for _, path := range log.Listed() {
		p := log.Paths[path]
		if versions.gone && !p.Uncommitted {
			continue
		}

		between := versions.of(p)
		if versions.dirGone && between.at == "" {
			continue // no commit holds it
		}

		row := api.MissionChangedFile{
			Path: path, Status: p.Status, Untracked: p.Untracked && between.at == "", Base: between.base, At: between.at,
			Evidence: p.Evidence, Shared: p.IsShared(), SHA256: p.SHA256,
		}
		row.Group, row.Why = log.Group(path)
		row.ByAgent = row.Group == agentsdomain.ChangeGroupMission

		if row.Group == agentsdomain.ChangeGroupBefore {
			row.Evidence, row.Shared = nil, false // the mission took back what it wrote
		}

		if versions.ended && between.at == "" {
			row.SHA256 = repo.Sum(path, p, &budget)
			row.ChangedAfterEnd = row.SHA256 != p.SHA256
		}

		rows = append(rows, row)
	}

	return rows
}

// changesWithoutStart joins the agent's files, compared with the commit the
// branch had when the mission was created, with the files that differ from HEAD
// (INK-17, D12). Only a file tool names its file, so what a shell command wrote is
// among the rest.
func (a *App) changesWithoutStart(ctx context.Context, repo missionRepo, mission api.MissionView, resp *api.MissionChangesResponse) error {
	resp.Notes = append(resp.Notes, noteNoStart)

	if repo.dirGone {
		return nil // what the project's folder holds is not the mission's
	}

	records, err := a.activity.All(mission.MissionID)
	if err != nil && !errors.Is(err, activitylog.ErrNotFound) {
		return fmt.Errorf("app: %w", err)
	}

	touched := agentsdomain.AgentTouchedPaths(records, filepath.Join(repo.Root, filepath.FromSlash(repo.Scope)), repo.Spellings(mission.Cwd)...)

	uncommitted, err := repo.uncommitted(ctx)
	if err != nil {
		return err
	}

	if resp.StartCommit, err = repo.commitBefore(ctx, mission.CreatedAt); err != nil {
		return err
	}

	files, err := repo.compareUncommitted(ctx, uncommitted)
	if err != nil {
		return err
	}

	if err := repo.compareWritten(ctx, resp.StartCommit, touched, files); err != nil {
		return err
	}

	for path, f := range files {
		f.Group, f.Why = agentsdomain.ChangeGroupOther, agentsdomain.WhyUnknown

		if touch := touched[path]; touch.Writes > 0 {
			f.Group, f.Why, f.Evidence = agentsdomain.ChangeGroupMission, "", []string{agentsdomain.EvidenceHook}
			f.ByAgent, f.Writes, f.LastSeq, f.LastAt = true, touch.Writes, touch.LastSeq, &touch.LastAt
		}

		resp.Files = append(resp.Files, f)
	}

	return nil
}

// compareUncommitted compares what git status names with HEAD.
func (r missionRepo) compareUncommitted(ctx context.Context, entries []agentsdomain.GitStatusEntry) (map[string]api.MissionChangedFile, error) {
	var tracked []string

	files := map[string]api.MissionChangedFile{}

	for _, e := range entries {
		files[e.Path] = api.MissionChangedFile{Path: e.Path, Status: e.Status, Untracked: e.Untracked}

		if !e.Untracked {
			tracked = append(tracked, e.Path)
		}
	}

	diffs, err := r.diff(ctx, sides{base: r.head}, tracked)
	if err != nil {
		return nil, err
	}

	for path, diff := range diffs {
		f := files[path]
		diff.fill(&f)
		files[path] = f
	}

	return files, nil
}

// compareWritten compares the agent's files with the start, whoever committed
// them since. An untracked one is on disk, though the start had it under git: it
// stays as git status lists it.
func (r missionRepo) compareWritten(ctx context.Context, start string, touched map[string]agentsdomain.AgentTouch, files map[string]api.MissionChangedFile) error {
	if start == "" || start == r.head {
		return nil
	}

	var written []string

	for path := range touched {
		if r.Contains(path) && !files[path].Untracked {
			written = append(written, path)
		}
	}

	diffs, err := r.diff(ctx, sides{base: start}, written)
	if err != nil {
		return err
	}

	for path, diff := range diffs {
		f := api.MissionChangedFile{Path: path, Base: start}
		diff.fill(&f)
		files[path] = f
	}

	return nil
}

// finishMissionChanges flags the files of critical modules and those other
// projects use, sorts and cuts the list, counts the lines git did not, and totals
// all but what was there before the mission.
func finishMissionChanges(ctx context.Context, resp *api.MissionChangesResponse, marks moduleMarks) {
	for i := range resp.Files {
		f := &resp.Files[i]
		f.Module, f.Critical = marks.critical(f.Path)
		f.UsedBy = marks.usedBy(f.Path)
	}

	slices.SortFunc(resp.Files, func(x, y api.MissionChangedFile) int {
		return cmp.Or(
			trueFirst(x.Group != agentsdomain.ChangeGroupBefore, y.Group != agentsdomain.ChangeGroupBefore),
			trueFirst(x.Critical, y.Critical),
			trueFirst(len(x.UsedBy) > 0, len(y.UsedBy) > 0),
			trueFirst(x.ByAgent, y.ByAgent),
			strings.Compare(x.Path, y.Path),
		)
	})

	if len(resp.Files) > maxMissionChangedFiles {
		resp.Files, resp.Truncated = resp.Files[:maxMissionChangedFiles], true
	}

	if resp.Files == nil {
		resp.Files = []api.MissionChangedFile{} // a list, never null
	}

	budget := int64(maxUntrackedCountBytes)

	for i := range resp.Files {
		f := &resp.Files[i]

		if f.Untracked && budget > 0 && ctx.Err() == nil {
			f.Additions, f.Binary = countFileLines(filepath.Join(resp.Root, filepath.FromSlash(f.Path)), &budget)
		}

		if f.Group == agentsdomain.ChangeGroupBefore {
			continue
		}

		if f.ByAgent {
			resp.AgentFiles++
		}

		resp.Additions += f.Additions
		resp.Deletions += f.Deletions
	}
}
