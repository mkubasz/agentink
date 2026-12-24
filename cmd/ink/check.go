package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/specguard"
)

// errNotConfirmed ends a run whose rows are printed and not all confirmed.
var errNotConfirmed = errors.New("not every row is confirmed")

const (
	// runLimit is how long a row's command may take unless --timeout says.
	runLimit = 30 * time.Minute
	// keepLogs is how long the whole output of a run stays in the checkout.
	keepLogs  = 14 * 24 * time.Hour
	logSuffix = ".log"
)

func (c *cli) check(args []string) error {
	if len(args) == 0 {
		return usageError{"check needs a subcommand: plan, run, status, ready, waive, seen or review"}
	}

	switch args[0] {
	case subcmdRun:
		return c.checkRun(args[1:])
	case keyStatus:
		return c.checkStatus(args[1:])
	case subcmdPlan:
		return c.checkPlan(args[1:])
	case "ready":
		return c.checkReady(args[1:])
	case "waive":
		return c.checkWaive(args[1:])
	case "seen":
		return c.checkSeen(args[1:])
	case "review":
		return c.checkReview(args[1:])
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

	// Here --timeout is about the command that is run, not about the hub.
	limit := runLimit
	if c.timeoutGiven {
		limit, c.timeout = c.timeout, defaultTimeout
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

	chosen, err := chosenRows(checks, pos[1:])
	if err != nil {
		return err
	}

	c.sayNotRun(chosen)

	had := len(checks.Rows)
	run := checkRunner{c: c, checks: checks, dir: filepath.Join(at.Root, filepath.FromSlash(at.Prefix)), limit: limit}

	if checks.Rows, err = run.rows(chosen.run); err != nil {
		return err
	}

	if err := c.print(checks, func() string { return formatRun(checks, had) }); err != nil {
		return err
	}

	if len(chosen.left) > 0 || slices.ContainsFunc(checks.Rows, func(r api.CheckRow) bool { return r.State != api.CheckConfirmed }) {
		return errNotConfirmed
	}

	return nil
}

// sayNotRun names the rows that a run leaves out.
func (c *cli) sayNotRun(chosen rowChoice) {
	if len(chosen.waived) > 0 {
		fmt.Fprintf(c.stderr, "ink: not run, waived by the owner: %s\n", strings.Join(chosen.waived, ", "))
	}

	if len(chosen.left) > 0 {
		fmt.Fprintf(c.stderr, "ink: not run here: %s\n", strings.Join(chosen.left, "; "))
	}
}

// rowChoice is what a run is asked for.
type rowChoice struct {
	run    []api.CheckRow
	waived []string // a new result would end the waiver
	left   []string // not confirmed, and not for ink to run
}

// chosenRows are the named rows, or every row that can be run here but for the
// ones the owner waived.
func chosenRows(checks api.SpecChecks, ids []string) (rowChoice, error) {
	var (
		chosen  rowChoice
		refused []string
	)

	if len(ids) == 0 {
		for _, r := range checks.Rows {
			switch {
			case r.State == api.CheckWaived:
				chosen.waived = append(chosen.waived, r.ID)
			case r.Runnable:
				chosen.run = append(chosen.run, r)
			case r.State != api.CheckConfirmed:
				chosen.left = append(chosen.left, r.ID+" ("+r.Where+")")
			}
		}

		return chosen, nil
	}

	for _, id := range ids {
		i := slices.IndexFunc(checks.Rows, func(r api.CheckRow) bool { return r.ID == id })

		switch {
		case i < 0:
			refused = append(refused, noRow(checks.SpecID, id).Error())
		case !checks.Rows[i].Runnable:
			refused = append(refused, notRunHere(checks.SpecID, checks.Rows[i]))
		default:
			chosen.run = append(chosen.run, checks.Rows[i])
		}
	}

	if len(refused) > 0 {
		return rowChoice{}, errors.New(strings.Join(refused, "\n"))
	}

	return chosen, nil
}

// notRunHere says what to do with a row that ink does not run.
func notRunHere(specID string, r api.CheckRow) string {
	if r.Place != specguard.PlaceLocal && r.Place != specguard.PlaceBrowser {
		return fmt.Sprintf("%s is not run here (%s): the owner starts it and passes it in the panel: %s", r.ID, r.Where, r.Command)
	}

	return fmt.Sprintf("%s is not run here (%s): %s\nFix: do that, then ink check seen %s %s --saw \"…\" --evidence <file>", r.ID, r.Where, r.Command, specID, r.ID)
}

// checkRunner runs rows in one checkout.
type checkRunner struct {
	c      *cli
	checks api.SpecChecks
	dir    string // the project's folder in the checkout
	limit  time.Duration
}

// rows runs each command once, in the rows' order, and returns the rows as they
// stand after the last one. An interruption ends the whole run.
func (r checkRunner) rows(rows []api.CheckRow) ([]api.CheckRow, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := removeOldLogs(r.logs(), time.Now().Add(-keepLogs)); err != nil {
		return nil, err
	}

	notRun := map[string]string{} // by command

	for _, row := range rows {
		if _, done := notRun[row.Run]; done {
			continue
		}

		reason := "the run was interrupted before it"

		if ctx.Err() == nil {
			var err error
			if reason, err = r.row(ctx, row); err != nil {
				return nil, err
			}
		}

		notRun[row.Run] = reason
	}

	hub, cancel := r.c.ctx()
	defer cancel()

	now, err := r.c.client.SpecChecks(hub, r.checks.Project, r.checks.SpecID, r.checks.Folder)
	if err != nil {
		return nil, err //nolint:wrapcheck // the client's errors are already named
	}

	for i, row := range rows {
		if at := slices.IndexFunc(now.Rows, func(n api.CheckRow) bool { return n.Identity == row.Identity }); at >= 0 {
			rows[i] = now.Rows[at]
		}

		if reason := notRun[row.Run]; reason != "" {
			rows[i].State, rows[i].Reason = api.CheckNotRun, reason
		}
	}

	return rows, nil
}

// row runs one row and records what it showed, or says why it showed nothing.
func (r checkRunner) row(ctx context.Context, row api.CheckRow) (notRun string, err error) {
	id := eventlog.NewID(time.Now())

	log, err := createLog(r.logs(), row.ID+"-"+id+logSuffix)
	if err != nil {
		return "", err
	}

	defer log.Close() //nolint:errcheck // every write was checked

	fmt.Fprintf(r.c.stderr, "ink: %s: %s\n", row.ID, plaintext.Line(row.Run))

	got, err := specguard.Run(ctx, specguard.Job{
		Root: r.checks.Folder, Dir: r.dir, Ignore: r.checks.Ignore, Command: row.Run, Limit: r.limit,
	}, log)

	switch {
	case ctx.Err() != nil:
		return "it was interrupted", nil
	case err != nil:
		return "", err //nolint:wrapcheck // it says what it did
	case got.NotRun != "":
		return got.NotRun + "   output: " + log.Name(), nil
	}

	req := api.RecordCheckRequest{
		ResultID: id, Folder: r.checks.Folder, Identity: row.Identity, Basis: api.BasisRan, Outcome: outcome(got.Passed),
		ExitCode: got.ExitCode, Fingerprint: got.Fingerprint, Tail: got.Tail,
	}

	hub, cancel := r.c.ctx()
	defer cancel()

	_, err = r.c.client.RecordCheck(hub, r.checks.Project, r.checks.SpecID, row.ID, req)

	return "", err //nolint:wrapcheck // the client's errors are already named
}

func (r checkRunner) logs() string {
	return filepath.Join(r.checks.Folder, filepath.FromSlash(specguard.Folder))
}

func createLog(dir, name string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("the output's folder: %w", err)
	}

	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // a name we made in the checkout's own folder
	if err != nil {
		return nil, fmt.Errorf("the output's file: %w", err)
	}

	return f, nil
}

// removeOldLogs removes the outputs last written before the given time.
func removeOldLogs(dir string, before time.Time) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the output's folder: %w", err)
	}

	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || filepath.Ext(e.Name()) != logSuffix || !info.ModTime().Before(before) {
			continue
		}

		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("an old output: %w", err)
		}
	}

	return nil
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

// formatRun is formatChecks for the rows that ran, out of the had ones of the spec.
func formatRun(ran api.SpecChecks, had int) string {
	if len(ran.Rows) == 0 && had > 0 {
		return "nothing to run here\n"
	}

	return formatChecks(ran)
}

func formatChecks(checks api.SpecChecks) string {
	if len(checks.Rows) == 0 {
		return linef("%s has no gate rows in %s\n", checks.SpecID, checks.Folder)
	}

	var b strings.Builder

	if w := checks.PlanWaiver; w != nil {
		writeLinef(&b, "plan  %s%s\n", w.State, waiverNote(w))
	}

	for _, r := range checks.Rows {
		writeLinef(&b, "%-5s %s\n", r.ID, checkState(r)+waiverNote(r.Waiver))
	}

	if len(checks.Nested) > 0 {
		writeLinef(&b, "not looked at: another repository in %s\n", checks.Nested[0])
	}

	return b.String()
}

// waiverNote says beside a row where the question about it stands.
func waiverNote(w *api.CheckWaiver) string {
	switch {
	case w == nil || w.State == api.WaiverGiven:
		return ""
	case w.State == api.WaiverWaiting:
		return "   the owner is asked: " + w.QuestionID
	default:
		return "   the owner wants it checked: " + w.QuestionID
	}
}

func checkState(r api.CheckRow) string {
	switch r.State {
	case api.CheckStale:
		return fmt.Sprintf("%s (last: %s %s)   changed: %s", r.State, r.Last, r.At.Local().Format("15:04"), changedFiles(r))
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
