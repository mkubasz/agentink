package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// specHere is a spec as the project's folder around the working directory has it.
type specHere struct {
	folder string
	text   string
	card   specguard.Card
	wf     api.WorkflowDefinition
}

// planGaps is what `ink check plan` prints.
type planGaps struct {
	SpecID string          `json:"spec_id"`
	Tasks  int             `json:"tasks"`
	Rows   int             `json:"rows"`
	Gaps   []specguard.Gap `json:"gaps"`
}

func (c *cli) checkPlan(args []string) error {
	fs := flag.NewFlagSet("ink check plan", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	accept := fs.Bool("accept", false, "have the hub keep the plan as the one to be built")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"check plan takes one spec id"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	if *accept {
		project, at, err := c.checkoutHere(ctx, *slug)
		if err != nil {
			return err
		}

		got, err := c.client.AcceptPlan(ctx, project.Slug, pos[0], at.Root)
		if err != nil {
			return err //nolint:wrapcheck // the client's errors are already named
		}

		return c.print(got, func() string {
			if got.Stored == "" {
				return linef("the plan of %s was already accepted\n", got.SpecID)
			}

			return linef("the plan of %s is accepted\n", got.SpecID)
		})
	}

	spec, err := c.specHere(ctx, *slug, pos[0])
	if err != nil {
		return err
	}

	plan := specguard.ReadPlan(spec.text)
	settings := cmp.Or(spec.wf.Checks, &api.WorkflowChecks{})
	out := planGaps{
		SpecID: pos[0], Tasks: len(plan.Tasks), Rows: len(plan.Rows),
		Gaps: append([]specguard.Gap{}, plan.Gaps(settings.OwnerPlaces)...),
	}

	if err := c.print(out, func() string { return formatGaps(out) }); err != nil {
		return err
	}

	if len(out.Gaps) > 0 {
		return errNotConfirmed
	}

	return nil
}

func formatGaps(p planGaps) string {
	if len(p.Gaps) == 0 {
		return linef("the plan of %s is complete: %d tasks, %d gate rows\n", p.SpecID, p.Tasks, p.Rows)
	}

	var b strings.Builder
	for _, g := range p.Gaps {
		writeLinef(&b, "%s\n", g)
	}

	return b.String()
}

func (c *cli) checkReady(args []string) error {
	fs := flag.NewFlagSet("ink check ready", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	target := fs.String("for", "", "the step it moves to")
	status := fs.String(keyStatus, "doing", "the status it gets there")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 || *target == "" {
		return usageError{"check ready takes one spec id and --for <step>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	// A move that nobody guards has to go on while the hub is down.
	spec, err := c.specHere(ctx, *slug, pos[0])
	if err != nil {
		return err
	}

	x, err := workflowkit.CrossingOf(spec.wf, spec.card.Step, spec.card.Status, *target, *status)
	if err != nil {
		return err //nolint:wrapcheck // it names the move
	}

	got := api.ReadyResponse{SpecID: pos[0]}

	if x.Guard != "" {
		project, at, err := c.checkoutHere(ctx, *slug)
		if err != nil {
			return err
		}

		got, err = c.client.Ready(ctx, project.Slug, pos[0], api.ReadyRequest{Folder: at.Root, For: *target, Status: *status})
		if err != nil {
			return err //nolint:wrapcheck // the client's errors are already named
		}
	}

	return c.print(got, func() string { return linef("%s is ready for %s\n", got.SpecID, x.ToLabel) })
}

// specHere reads the spec from the folders around the working directory, up to
// the repository's root. Only a project that keeps its specs somewhere else is
// looked up in the hub.
func (c *cli) specHere(ctx context.Context, slug, id string) (specHere, error) {
	for dir := c.cwd; slug == ""; dir = filepath.Dir(dir) {
		spec, err := readSpecHere(dir, "", id)
		if !errors.Is(err, specguard.ErrNoSpec) {
			return spec, err
		}

		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || dir == filepath.Dir(dir) {
			break
		}
	}

	project, at, err := c.checkoutHere(ctx, slug)
	if err != nil {
		return specHere{}, err
	}

	return readSpecHere(filepath.Join(at.Root, filepath.FromSlash(at.Prefix)), project.SpecsDir, id)
}

func readSpecHere(dir, specsDir, id string) (specHere, error) {
	name, text, err := specguard.FindSpec(dir, specguard.SpecsDir(specsDir), id)
	if err != nil {
		return specHere{}, err //nolint:wrapcheck // it names the spec and the folder
	}

	wf, _, err := workflowkit.LoadDefinition(dir)
	if err != nil {
		return specHere{}, err //nolint:wrapcheck // it names the file
	}

	card, _ := specguard.ReadCard(name, text)

	return specHere{dir, text, card, wf}, nil
}

// refused prints what a move lacks and how to get it. Its status says whether
// all of that waits for the owner's answers.
func (c *cli) refused(r api.CheckRefusal) int {
	if c.json {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(r)
	}

	fmt.Fprint(c.stderr, plaintext.Clean(formatRefusal(r)))

	if len(r.Missing) > 0 && !slices.ContainsFunc(r.Missing, func(m api.CheckMissing) bool { return m.QuestionID == "" }) {
		return exitPending
	}

	return exitError
}

func formatRefusal(r api.CheckRefusal) string {
	var b strings.Builder

	writeLinef(&b, "refused: %s\n", r.Error)

	for _, m := range r.Missing {
		text := m.Why
		if m.State != "" {
			text = strings.TrimSpace(missingState(m) + "   " + m.Why)
		}

		writeLinef(&b, "  %-6s %s\n", m.Row, text)
	}

	for _, f := range r.Fix {
		writeLinef(&b, "Fix: %s\n", f)
	}

	return b.String()
}

// missingState is the state of a missing row without the output of its command.
func missingState(m api.CheckMissing) string {
	if m.State != api.CheckStale {
		return m.State
	}

	return checkState(api.CheckRow{
		State: m.State, Last: m.Last, At: m.At,
		ChangedFiles: m.ChangedFiles, ChangedMore: m.ChangedMore, ChangedUnknown: m.ChangedUnknown,
	})
}
