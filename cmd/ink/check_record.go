package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// checkWaive has the hub ask the owner to let the spec go on without a row, and
// says where that question stands.
func (c *cli) checkWaive(args []string) error {
	fs := flag.NewFlagSet("ink check waive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	why := fs.String("why", "", "why the row cannot be checked, for the owner")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 2 || strings.TrimSpace(*why) == "" {
		return usageError{`check waive takes a spec id, a row and --why "…"`}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	project, at, err := c.checkoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	req := api.WaiveCheckRequest{Folder: at.Root, Why: *why, MissionID: strings.TrimSpace(c.getenv("AGENTINK_MISSION_ID"))}

	if agent := agentFromEnv(c.getenv); agent != nil {
		if req.Agent, err = json.Marshal(agent); err != nil {
			return fmt.Errorf("ink check waive: agent: %w", err)
		}
	}

	got, err := c.client.WaiveCheck(ctx, project.Slug, pos[0], pos[1], req)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	if err := c.print(got, func() string { return formatWaiver(pos[0], pos[1], got) }); err != nil {
		return err
	}

	switch got.State {
	case api.WaiverGiven:
		return nil
	case api.WaiverWaiting:
		return errPending
	default:
		return errNotConfirmed
	}
}

func formatWaiver(specID, row string, w api.CheckWaiver) string {
	switch w.State {
	case api.WaiverGiven:
		return linef("%s of %s is waived by the owner (question %s)\n", row, specID, w.QuestionID)
	case api.WaiverWaiting:
		return linef("%s of %s waits for the owner: ink answer %s --wait 5m\n", row, specID, w.QuestionID)
	default:
		return linef("the owner wants %s of %s checked (question %s); ask again once the code or the row has changed\n", row, specID, w.QuestionID)
	}
}

// checkSeen records what somebody saw in a browser or by hand.
func (c *cli) checkSeen(args []string) error {
	fs := flag.NewFlagSet("ink check seen", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	saw := fs.String("saw", "", "a line about what was seen")
	failed := fs.Bool("failed", false, "it was not what the row promises")

	var evidence stringSliceFlag

	fs.Var(&evidence, "evidence", "a file that shows it (repeatable)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 2 || strings.TrimSpace(*saw) == "" || len(evidence) == 0 {
		return usageError{`check seen takes a spec id, a row, --saw "…" and --evidence <file>`}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	project, at, err := c.checkoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	row, err := c.recordSeen(ctx, project.Slug, pos[0], pos[1], api.RecordCheckRequest{
		Folder: at.Root, Outcome: outcome(!*failed), Tail: *saw, Evidence: c.absolute(evidence),
	})
	if err != nil {
		return err
	}

	return c.print(row, func() string { return linef("%-5s %s   seen, %d evidence\n", row.ID, row.State, len(row.Evidence)) })
}

func (c *cli) recordSeen(ctx context.Context, project, specID, id string, req api.RecordCheckRequest) (api.CheckRow, error) {
	checks, err := c.client.SpecChecks(ctx, project, specID, req.Folder)
	if err != nil {
		return api.CheckRow{}, err //nolint:wrapcheck // the client's errors are already named
	}

	i := slices.IndexFunc(checks.Rows, func(r api.CheckRow) bool { return r.ID == id })
	if i < 0 {
		return api.CheckRow{}, noRow(specID, id)
	}

	req.ResultID, req.Basis = eventlog.NewID(time.Now()), api.BasisSeen
	req.Identity, req.Fingerprint = checks.Rows[i].Identity, checks.Fingerprint

	return c.client.RecordCheck(ctx, project, specID, id, req) //nolint:wrapcheck // the client's errors are already named
}

// absolute are the files as the hub, which has another working directory, finds them.
func (c *cli) absolute(files []string) []string {
	out := make([]string, 0, len(files))

	for _, f := range files {
		if !filepath.IsAbs(f) {
			f = filepath.Join(c.cwd, f)
		}

		out = append(out, f)
	}

	return out
}

func outcome(passed bool) string {
	if passed {
		return api.CheckConfirmed
	}

	return api.CheckFailed
}

func noRow(specID, id string) error { return fmt.Errorf("the plan of %s has no row %s", specID, id) }
