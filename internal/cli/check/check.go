package check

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

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/specguard"
)

const (
	// runLimit is how long a row's command may take unless --timeout says.
	runLimit = 30 * time.Minute
	// keepLogs is how long the whole output of a run stays in the checkout.
	keepLogs  = 14 * 24 * time.Hour
	logSuffix = ".log"
)

func (c *cli) check(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("check needs a subcommand: plan, run, status, ready, waive, seen or review")
	}

	switch args[0] {
	case clikit.SubRun:
		return c.checkRun(args[1:])
	case clikit.KeyStatus:
		return c.checkStatus(args[1:])
	case clikit.SubPlan:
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
		return clikit.Usage(fmt.Sprintf("unknown check subcommand %q", args[0]))
	}
}

func (c *cli) checkStatus(args []string) error {
	fs := flag.NewFlagSet("agentink-cli check status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return clikit.Usage("check status takes one spec id")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	project, at, err := c.CheckoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	checks, err := c.Client.SpecChecks(ctx, project.Slug, pos[0], at.Root)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(checks, func() string { return formatChecks(checks) })
}

func (c *cli) checkRun(args []string) error {
	fs := flag.NewFlagSet("agentink-cli check run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	all := fs.Bool("all", false, "every row that can be run here")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) == 0 || *all == (len(pos) > 1) {
		return clikit.Usage("check run takes a spec id and its rows, or --all")
	}

	// Here --timeout is about the command that is run, not about the hub.
	limit := runLimit
	if c.TimeoutGiven {
		limit, c.Timeout = c.Timeout, clikit.DefaultTimeout
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	project, at, err := c.CheckoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	checks, err := c.Client.SpecChecks(ctx, project.Slug, pos[0], at.Root)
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

	if err := c.Print(checks, func() string { return formatRun(checks, had) }); err != nil {
		return err
	}

	if len(chosen.left) > 0 || slices.ContainsFunc(checks.Rows, func(r api.CheckRow) bool { return r.State != api.CheckConfirmed }) {
		return clikit.ErrNotConfirmed
	}

	return nil
}

// sayNotRun names the rows that a run leaves out.
func (c *cli) sayNotRun(chosen rowChoice) {
	if len(chosen.waived) > 0 {
		fmt.Fprintf(c.Stderr, "agentink-cli: not run, waived by the owner: %s\n", strings.Join(chosen.waived, ", "))
	}

	if len(chosen.left) > 0 {
		fmt.Fprintf(c.Stderr, "agentink-cli: not run here: %s\n", strings.Join(chosen.left, "; "))
	}
}

// rowChoice is what a run is asked for.
type rowChoice struct {
	run    []api.CheckRow
	waived []string // a new result would end the waiver
	left   []string // not confirmed, and not for agentink-cli to run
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

// notRunHere says what to do with a row that agentink-cli does not run.
func notRunHere(specID string, r api.CheckRow) string {
	if r.Place != specguard.PlaceLocal && r.Place != specguard.PlaceBrowser {
		return fmt.Sprintf("%s is not run here (%s): the owner starts it and passes it in the panel: %s", r.ID, r.Where, r.Command)
	}

	return fmt.Sprintf("%s is not run here (%s): %s\nFix: do that, then agentink-cli check seen %s %s --saw \"…\" --evidence <file>", r.ID, r.Where, r.Command, specID, r.ID)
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

	hub, cancel := r.c.Ctx()
	defer cancel()

	now, err := r.c.Client.SpecChecks(hub, r.checks.Project, r.checks.SpecID, r.checks.Folder)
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

	fmt.Fprintf(r.c.Stderr, "agentink-cli: %s: %s\n", row.ID, plaintext.Line(row.Run))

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

	hub, cancel := r.c.Ctx()
	defer cancel()

	_, err = r.c.Client.RecordCheck(hub, r.checks.Project, r.checks.SpecID, row.ID, req)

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

// formatRun is formatChecks for the rows that ran, out of the had ones of the spec.
func formatRun(ran api.SpecChecks, had int) string {
	if len(ran.Rows) == 0 && had > 0 {
		return "nothing to run here\n"
	}

	return formatChecks(ran)
}

func formatChecks(checks api.SpecChecks) string {
	if len(checks.Rows) == 0 {
		return clikit.Linef("%s has no gate rows in %s\n", checks.SpecID, checks.Folder)
	}

	var b strings.Builder

	if w := checks.PlanWaiver; w != nil {
		clikit.WriteLinef(&b, "plan  %s%s\n", w.State, waiverNote(w))
	}

	for _, r := range checks.Rows {
		clikit.WriteLinef(&b, "%-5s %s\n", r.ID, clikit.CheckState(r)+waiverNote(r.Waiver))
	}

	if len(checks.Nested) > 0 {
		clikit.WriteLinef(&b, "not looked at: another repository in %s\n", checks.Nested[0])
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
