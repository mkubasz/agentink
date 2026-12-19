package app

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
)

const (
	maxShippedCommits = 200
	maxShippedTitle   = 200
	shippedTimeout    = 5 * time.Second
)

// handleShippedModules serves GET /v1/projects/{slug}/modules/shipped.
func (a *App) handleShippedModules(w http.ResponseWriter, r *http.Request) {
	proj, err := a.registry.Get(r.PathValue("slug"))
	if errors.Is(err, projdomain.ErrNotFound) {
		httpapi.WriteError(w, http.StatusNotFound, err)

		return
	}

	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), shippedTimeout)
	defer cancel()

	httpapi.WriteJSON(w, http.StatusOK, shippedModules(ctx, proj.Path, a.modules.Get(proj.Slug)))
}

// shippedModules reads the critical commits of the production ref from the
// repository on this machine. Nothing is fetched, so the ref is as fresh as the
// last push or fetch made here, and the answer says when that was.
func shippedModules(ctx context.Context, folder string, m api.ProjectModules) api.ShippedModulesResponse {
	resp := api.ShippedModulesResponse{ProductionRef: m.ProductionRef, Commits: []api.ShippedCommit{}}

	var paths []string

	for _, mod := range m.Modules {
		if projdomain.IsCritical(mod) {
			paths = append(paths, mod.Path)
		}
	}

	if len(paths) == 0 {
		resp.Problem = api.ShippedNoCritical

		return resp
	}

	prefix, err := gitrepo.Output(ctx, folder, "rev-parse", "--show-prefix")
	if err != nil {
		resp.Problem = orSlow(ctx, api.ShippedNotGit)

		return resp
	}

	top, err := gitrepo.Output(ctx, folder, "log", "-1", "--format=%H %ct", "--end-of-options", m.ProductionRef, "--")
	if err != nil {
		resp.Problem = orSlow(ctx, api.ShippedNoRef)

		return resp
	}

	hash, at, _ := strings.Cut(strings.TrimSpace(string(top)), " ")
	resp.RefCommit, resp.RefCommitAt = hash, unixTime(at)
	resp.RefMovedAt = refMovedAt(ctx, folder, m.ProductionRef)

	marks := moduleMarks{modules: m.Modules, place: gitrepo.Place{Strip: strings.TrimSuffix(string(prefix), "\n")}}

	resp.Commits, resp.Truncated, err = criticalCommits(ctx, folder, hash, paths, marks)
	if err != nil {
		resp.Problem = api.ShippedSlow
	}

	return resp
}

func orSlow(ctx context.Context, problem string) string {
	if ctx.Err() != nil {
		return api.ShippedSlow
	}

	return problem
}

// refMovedAt is the date of the ref's newest reflog entry: the last push or
// fetch that changed it. A tag and a fresh clone have none.
func refMovedAt(ctx context.Context, folder, ref string) *time.Time {
	out, err := gitrepo.Output(ctx, folder, "log", "-g", "-1", "--date=unix", "--format=%gd", "--end-of-options", ref, "--")
	if err != nil {
		return nil
	}

	_, at, _ := strings.Cut(string(out), "@{")

	return unixTime(strings.TrimSuffix(strings.TrimSpace(at), "}"))
}

func unixTime(s string) *time.Time {
	sec, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}

	t := time.Unix(sec, 0).UTC()

	return &t
}

// criticalCommits reads the log until it has enough. The map decides about each
// file after git picked the commits: a part of a critical module can be marked
// as less important, which a list of paths to git cannot say.
func criticalCommits(ctx context.Context, folder, from string, paths []string, marks moduleMarks) ([]api.ShippedCommit, bool, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	// -c: a merge lists the files it changed against all its parents, which is
	// where a conflict was settled. --no-renames: a file that left a module
	// counts under its old path.
	args := []string{"log", "-z", "-c", "--name-only", gitNoRenames, "--format=%x01%H%x00%ct%x00%s", from, "--"}
	cmd := gitrepo.Command(ctx, folder, append(args, paths...)...)

	out, err := cmd.StdoutPipe()
	if err != nil {
		return []api.ShippedCommit{}, false, err
	}

	if err := cmd.Start(); err != nil {
		return []api.ShippedCommit{}, false, err
	}

	commits, more := readShipped(bufio.NewReader(out), marks)
	if more {
		stop()
	}

	if err := cmd.Wait(); err != nil && !more {
		return commits, false, err
	}

	return commits, more, nil
}

// readShipped parses the NUL-separated log of criticalCommits, and reports
// whether it holds more commits than the list takes.
func readShipped(r *bufio.Reader, marks moduleMarks) ([]api.ShippedCommit, bool) {
	var (
		commits = []api.ShippedCommit{}
		commit  api.ShippedCommit
		field   int
	)

	for {
		token, err := r.ReadString(0)
		token = strings.TrimSuffix(token, "\x00")

		if hash, starts := strings.CutPrefix(token, "\x01"); starts || err != nil {
			if len(commit.Modules) > 0 {
				if len(commits) == maxShippedCommits {
					return commits, true
				}

				commits = append(commits, commit)
			}

			if err != nil {
				return commits, false
			}

			commit, field = api.ShippedCommit{Hash: hash}, 0

			continue
		}

		field++

		switch field {
		case 1:
			if at := unixTime(token); at != nil {
				commit.At = *at
			}
		case 2:
			commit.Title = cutTitle(token)
		default:
			if name, ok := marks.critical(strings.TrimPrefix(token, "\n")); ok && !slices.Contains(commit.Modules, name) {
				commit.Modules = append(commit.Modules, name)
			}
		}
	}
}

func cutTitle(title string) string {
	if runes := []rune(title); len(runes) > maxShippedTitle {
		return string(runes[:maxShippedTitle]) + "…"
	}

	return title
}
