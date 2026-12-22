package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var (
	errBadFileCommit = errors.New("at must be a full commit hash, with the mission whose changes named it")
	errNotNamed      = errors.New("the mission's changes do not name this commit for this file")
)

// handleGetFileAtCommit serves GET /v1/files/content?at=: the new side of a
// mission's file that is not the one on disk. Only what the list of the mission's
// changes names is read, so it opens no other part of the repository's history.
func (a *App) handleGetFileAtCommit(w http.ResponseWriter, r *http.Request, at, base string) {
	query := r.URL.Query()

	mission, ok := a.missions.Get(strings.TrimSpace(query.Get("mission")))
	if !ok || mission.Host != "" || !commitHashRe.MatchString(at) {
		httpapi.WriteError(w, http.StatusBadRequest, errBadFileCommit)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), gitDiffTimeout)
	defer cancel()

	repo, file, err := a.namedFile(ctx, mission, strings.TrimSpace(query.Get("path")), at)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	data, err := repo.git.File(ctx, at, file, maxFileViewBytes)
	if err != nil {
		writeFileError(w, err, http.StatusNotFound)

		return
	}

	if isLikelyBinary(data) {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errBinaryFile)

		return
	}

	content := string(data)
	resp := api.FileContentResponse{
		Path: filepath.Join(repo.Root, filepath.FromSlash(file)), RelPath: file, Root: repo.Root,
		Language: detectCodeLanguage(file), Content: content, Size: int64(len(data)), LineCount: countLines(content),
	}

	if base != "" && query.Get("diff") != "0" {
		original, err := repo.git.File(ctx, base, file, maxFileViewBytes)
		if err != nil {
			writeFileError(w, err, http.StatusNotFound)

			return
		}

		if string(original) != content {
			resp.Original, resp.HasDiff = string(original), true
		}
	}

	nameSides(&resp)
	placeComments(a.reviews.Of(mission.MissionID).Open, file, &resp)
	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// namedFile is the file's path in the mission's repository, when the list of its
// changes names the commit for it.
func (a *App) namedFile(ctx context.Context, mission api.MissionView, name, at string) (missionRepo, string, error) {
	workdir, ok := a.missionWorkdir(mission)
	if !ok {
		return missionRepo{}, "", errMissionNoWorkdir
	}

	repo, err := openMissionRepo(ctx, workdir)
	if err != nil {
		return missionRepo{}, "", err
	}

	// With its record deleted the list comes from the repository alone, and so
	// does what it names.
	log, err := a.recordChanges.Kept(mission)
	if errors.Is(err, recordchanges.ErrNoRecord) {
		log, err = a.recordChanges.Current(ctx, mission)
	}

	switch {
	case errors.Is(err, recordchanges.ErrNoRecord):
		return missionRepo{}, "", errNotNamed
	case err != nil:
		return missionRepo{}, "", fmt.Errorf("app: %w", err)
	}

	versions, err := repo.versions(ctx, mission, log)
	if err != nil {
		return missionRepo{}, "", err
	}

	file := repo.relative(name, mission.Cwd)
	if p := log.Paths[file]; !p.Listed || versions.of(p).at != at {
		return missionRepo{}, "", errNotNamed
	}

	return repo, file, nil
}

// relative is name in the repository, whichever way it spells the root; it is
// empty for one outside.
func (r missionRepo) relative(name, cwd string) string {
	for _, root := range r.Spellings(cwd) {
		if rel, err := filepath.Rel(root, name); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}

	return ""
}

func writeFileError(w http.ResponseWriter, err error, status int) {
	if errors.Is(err, gitrepo.ErrTooLarge) {
		status, err = http.StatusRequestEntityTooLarge, errFileTooLarge
	}

	httpapi.WriteError(w, status, err)
}

// readGitVersion is the file at rev, HEAD or a full commit hash.
func readGitVersion(ctx context.Context, rev, absPath string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitDiffTimeout)
	defer cancel()

	folder, err := recordchanges.OpenFolder(ctx, filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	git, err := gitrepo.Open(ctx, folder.Root)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	return git.File(ctx, rev, path.Join(folder.Scope, filepath.Base(absPath)), maxFileViewBytes)
}
