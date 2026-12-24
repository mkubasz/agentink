package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

// errNotConfirmed ends a run whose rows are printed and not all confirmed.
var errNotConfirmed = errors.New("not every row is confirmed")

// tailBudget is how much of a command's output the hub keeps.
const tailBudget = 8 << 10

func (c *cli) check(args []string) error {
	if len(args) == 0 {
		return usageError{"check needs a subcommand: run or status"}
	}

	switch args[0] {
	case "run":
		return c.checkRun(args[1:])
	case keyStatus:
		return c.checkStatus(args[1:])
	default:
		return usageError{fmt.Sprintf("unknown check subcommand %q", args[0])}
	}
}

func (c *cli) checkStatus(args []string) error {
	fs := flag.NewFlagSet("ink check status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"check status takes one spec id"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	project, at, err := c.checkoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	checks, err := c.client.SpecChecks(ctx, project.Slug, pos[0], at.Root)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.print(checks, func() string { return formatChecks(checks) })
}

func (c *cli) checkRun(args []string) error {
	fs := flag.NewFlagSet("ink check run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	all := fs.Bool("all", false, "every row that can be run here")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) == 0 || *all == (len(pos) > 1) {
		return usageError{"check run takes a spec id and its rows, or --all"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	project, at, err := c.checkoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	checks, err := c.client.SpecChecks(ctx, project.Slug, pos[0], at.Root)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	rows, err := chosenRows(checks.Rows, pos[1:])
	if err != nil {
		return err
	}

	run := checkRunner{c: c, checks: checks, dir: filepath.Join(at.Root, filepath.FromSlash(at.Prefix))}

	for i, row := range rows {
		if rows[i], err = run.row(row); err != nil {
			return err
		}
	}

	checks.Rows = rows
	if err := c.print(checks, func() string { return formatChecks(checks) }); err != nil {
		return err
	}

	if slices.ContainsFunc(rows, func(r api.CheckRow) bool { return r.State != api.CheckConfirmed }) {
		return errNotConfirmed
	}

	return nil
}

// chosenRows are the named rows, or every row that can be run here.
func chosenRows(rows []api.CheckRow, ids []string) ([]api.CheckRow, error) {
	var chosen []api.CheckRow

	if len(ids) == 0 {
		for _, r := range rows {
			if r.Runnable {
				chosen = append(chosen, r)
			}
		}

		return chosen, nil
	}

	for _, id := range ids {
		i := slices.IndexFunc(rows, func(r api.CheckRow) bool { return r.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("the plan has no row %q", id)
		}

		if !rows[i].Runnable {
			return nil, fmt.Errorf("row %s is not run here (%s): %s", id, rows[i].Where, rows[i].Command)
		}

		chosen = append(chosen, rows[i])
	}

	return chosen, nil
}

// checkRunner runs rows in one checkout.
type checkRunner struct {
	c      *cli
	checks api.SpecChecks
	dir    string // the project's folder in the checkout
}

// row runs one row and records what it showed.
func (r checkRunner) row(row api.CheckRow) (api.CheckRow, error) {
	id := eventlog.NewID(time.Now())

	log, err := createLog(filepath.Join(r.checks.Folder, filepath.FromSlash(specguard.Folder)), row.ID+"-"+id+".log")
	if err != nil {
		return row, err
	}

	defer log.Close() //nolint:errcheck // every write was checked

	ctx := context.Background()

	code, err := specguard.Fingerprint(ctx, r.checks.Folder, r.checks.Ignore)
	if err != nil {
		return row, err //nolint:wrapcheck // it says what it did
	}

	var out bytes.Buffer

	got, err := specguard.Run(ctx, r.dir, row.Run, io.MultiWriter(log, &out))
	if err != nil {
		return row, err //nolint:wrapcheck // it says what it did
	}

	req := api.RecordCheckRequest{
		ResultID: id, Folder: r.checks.Folder, Identity: row.Identity, Basis: api.BasisRan, Outcome: api.CheckFailed,
		ExitCode: got.ExitCode, Fingerprint: code.ID, Tail: textclip.Tail(out.String(), tailBudget),
	}
	if got.Passed {
		req.Outcome = api.CheckConfirmed
	}

	ctx, cancel := r.c.ctx()
	defer cancel()

	return r.c.client.RecordCheck(ctx, r.checks.Project, r.checks.SpecID, row.ID, req) //nolint:wrapcheck // the client's errors are already named
}

func createLog(dir, name string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("the output's folder: %w", err)
	}

	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // a name we made in the checkout's own folder
	if err != nil {
		return nil, fmt.Errorf("the output's file: %w", err)
	}

	return f, nil
}

// checkoutHere is the checkout around the working directory and its project: the
// one named, or the registered project of the same repository whose folder is
// the nearest around the working directory.
func (c *cli) checkoutHere(ctx context.Context, slug string) (api.Project, gitrepo.Checkout, error) {
	if slug != "" {
		project, err := c.projectFor(ctx, slug)
		if err != nil {
			return api.Project{}, gitrepo.Checkout{}, err
		}

		at, err := gitrepo.CheckoutOf(ctx, c.cwd, project.Path)

		return project, at, err //nolint:wrapcheck // it names the folder
	}

	cwd, err := filepath.EvalSymlinks(c.cwd)
	if err != nil {
		return api.Project{}, gitrepo.Checkout{}, fmt.Errorf("the working directory: %w", err)
	}

	projects, err := c.client.Projects(ctx)
	if err != nil {
		return api.Project{}, gitrepo.Checkout{}, err //nolint:wrapcheck // the client's errors are already named
	}

	here := checkoutsAround(ctx, projects, cwd)
	if err := ctx.Err(); err != nil {
		return api.Project{}, gitrepo.Checkout{}, fmt.Errorf("the project of this repository: %w", err)
	}

	switch {
	case len(here) == 0:
		return api.Project{}, gitrepo.Checkout{}, machineError{"no project of this hub has the repository around " + c.cwd + ": register it with 'ink project add'", exitUnreachable}
	case len(here) > 1 && !here[0].holds(cwd):
		return api.Project{}, gitrepo.Checkout{}, usageError{"several projects share this repository: pass --project"}
	}

	return here[0].project, here[0].at, nil
}

// projectCheckout is a checkout of a registered project.
type projectCheckout struct {
	project api.Project
	at      gitrepo.Checkout
}

// holds reports whether dir is in the project's folder there.
func (p projectCheckout) holds(dir string) bool {
	return strings.HasPrefix(dir+"/", filepath.Join(p.at.Root, p.at.Prefix)+"/")
}

// checkoutsAround are the projects whose repository dir is in, the one with
// the deepest folder around dir first.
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

func formatChecks(checks api.SpecChecks) string {
	if len(checks.Rows) == 0 {
		return linef("%s has no gate rows in %s\n", checks.SpecID, checks.Folder)
	}

	var b strings.Builder

	for _, r := range checks.Rows {
		writeLinef(&b, "%-5s %s\n", r.ID, checkState(r))
	}

	if len(checks.Nested) > 0 {
		writeLinef(&b, "not looked at: another repository in %s\n", checks.Nested[0])
	}

	return b.String()
}

func checkState(r api.CheckRow) string {
	switch r.State {
	case api.CheckStale:
		return fmt.Sprintf("%s (last: %s %s)   changed: %s", r.State, r.Last, r.At.Local().Format("15:04"), changedFiles(r))
	case api.CheckFailed:
		return fmt.Sprintf("%s   exit %d\n%s", r.State, r.ExitCode, r.Tail)
	default:
		return r.State
	}
}

func changedFiles(r api.CheckRow) string {
	switch {
	case r.ChangedUnknown:
		return "not known, the code of that result is gone"
	case r.ChangedMore > 0:
		return fmt.Sprintf("%s and %d more", strings.Join(r.ChangedFiles, ", "), r.ChangedMore)
	default:
		return strings.Join(r.ChangedFiles, ", ")
	}
}
