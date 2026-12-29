package clikit

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// CheckoutHere is the checkout around the working directory and its project: the
// one named, or the registered project of the same repository whose folder is
// the nearest around the working directory.
func (c *Env) CheckoutHere(ctx context.Context, slug string) (api.Project, gitrepo.Checkout, error) {
	if slug != "" {
		project, err := c.ProjectFor(ctx, slug)
		if err != nil {
			return api.Project{}, gitrepo.Checkout{}, err
		}

		at, err := gitrepo.CheckoutOf(ctx, c.Cwd, project.Path)

		return project, at, err //nolint:wrapcheck // it names the folder
	}

	cwd, err := filepath.EvalSymlinks(c.Cwd)
	if err != nil {
		return api.Project{}, gitrepo.Checkout{}, fmt.Errorf("the working directory: %w", err)
	}

	projects, err := c.Client.Projects(ctx)
	if err != nil {
		return api.Project{}, gitrepo.Checkout{}, err //nolint:wrapcheck // the client's errors are already named
	}

	here := checkoutsAround(ctx, projects, cwd)
	if err := ctx.Err(); err != nil {
		return api.Project{}, gitrepo.Checkout{}, fmt.Errorf("the project of this repository: %w", err)
	}

	switch {
	case len(here) == 0:
		return api.Project{}, gitrepo.Checkout{}, Machine("no project of this hub has the repository around "+c.Cwd+": register it with 'agentink-cli project add'", ExitUnreachable)
	case len(here) > 1 && !here[0].holds(cwd):
		return api.Project{}, gitrepo.Checkout{}, Usage("several projects share this repository: pass --project")
	}

	return here[0].project, here[0].at, nil
}

// MoveSpec moves the spec as the hub has it now, judged by the checkout around
// the current directory. From outside the project the hub picks the folder.
func (c *Env) MoveSpec(ctx context.Context, slug, id string, req api.MoveSpecRequest) (api.SpecDetail, error) {
	cur, err := c.Client.SpecDetail(ctx, slug, id)
	if err != nil {
		return api.SpecDetail{}, err //nolint:wrapcheck // the client's errors are already named
	}

	req.SpecHash = cur.SpecHash

	if _, at, err := c.CheckoutHere(ctx, slug); err == nil {
		req.Folder = at.Root
	}

	return c.Client.MoveSpec(ctx, slug, id, req) //nolint:wrapcheck // the client's errors are already named
}

// Refused prints what a guarded move lacks and how to get it. Its status says
// whether all of that waits for the owner's answers.
func (c *Env) Refused(r api.CheckRefusal) int {
	if c.JSON {
		enc := json.NewEncoder(c.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(r)
	}

	fmt.Fprint(c.Stderr, plaintext.Clean(FormatRefusal(r)))

	if len(r.Missing) > 0 && !slices.ContainsFunc(r.Missing, func(m api.CheckMissing) bool { return m.QuestionID == "" }) {
		return ExitPending
	}

	return ExitError
}

// FormatRefusal formats a guarded-move CheckRefusal for terminal stderr output.
func FormatRefusal(r api.CheckRefusal) string {
	var b strings.Builder

	WriteLinef(&b, "refused: %s\n", r.Error)

	for _, m := range r.Missing {
		text := m.Why
		if m.State != "" {
			text = strings.TrimSpace(missingState(m) + "   " + m.Why)
		}

		WriteLinef(&b, "  %-6s %s\n", m.Row, text)
	}

	for _, f := range r.Fix {
		WriteLinef(&b, "Fix: %s\n", f)
	}

	return b.String()
}

// CheckState formats one gate row's state for terminal output.
func CheckState(r api.CheckRow) string {
	switch r.State {
	case api.CheckStale:
		return fmt.Sprintf("%s (last: %s %s)   changed: %s", r.State, r.Last, r.At.Local().Format("15:04"), ChangedFiles(r))
	case api.CheckFailed:
		return fmt.Sprintf("%s   exit %d\n%s", r.State, r.ExitCode, r.Tail)
	case api.CheckWaived:
		return fmt.Sprintf("%s by the owner (it was: %s)", r.State, r.Last)
	case api.CheckNotRun:
		if r.Reason != "" {
			return r.State + ": " + r.Reason
		}
	}

	return r.State
}

// ChangedFiles formats the changed-file summary of a stale gate row.
func ChangedFiles(r api.CheckRow) string {
	switch {
	case r.ChangedUnknown:
		return "not known, the code of that result is gone"
	case r.ChangedMore > 0:
		return fmt.Sprintf("%s and %d more", strings.Join(r.ChangedFiles, ", "), r.ChangedMore)
	default:
		return strings.Join(r.ChangedFiles, ", ")
	}
}

func missingState(m api.CheckMissing) string {
	if m.State != api.CheckStale {
		return m.State
	}

	return CheckState(api.CheckRow{
		State: m.State, Last: m.Last, At: m.At,
		ChangedFiles: m.ChangedFiles, ChangedMore: m.ChangedMore, ChangedUnknown: m.ChangedUnknown,
	})
}

type projectCheckout struct {
	project api.Project
	at      gitrepo.Checkout
}

func (p projectCheckout) holds(dir string) bool {
	return strings.HasPrefix(dir+"/", filepath.Join(p.at.Root, p.at.Prefix)+"/")
}

func checkoutsAround(ctx context.Context, projects []api.Project, dir string) []projectCheckout {
	var here []projectCheckout

	for _, p := range projects {
		if at, err := gitrepo.CheckoutOf(ctx, dir, p.Path); err == nil {
			here = append(here, projectCheckout{p, at})
		}
	}

	depth := func(p projectCheckout) int {
		if !p.holds(dir) {
			return -1
		}

		return len(p.at.Prefix)
	}

	slices.SortStableFunc(here, func(a, b projectCheckout) int { return depth(b) - depth(a) })

	return here
}
