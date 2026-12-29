package check

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// reviewFile is what one review round said, as the agent that builds writes it down.
type reviewFile struct {
	Scope    string              `json:"scope"`
	Model    string              `json:"model"`
	Findings []api.ReviewFinding `json:"findings"`
}

// checkReview hands a review round over to the hub.
func (c *cli) checkReview(args []string) error {
	fs := flag.NewFlagSet("agentink-cli check review", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	slug := fs.String("project", "", "project slug")
	round := fs.Int("round", 0, "the round's number, from 1")
	findings := fs.String("findings", "", "a JSON file with the round's scope, model and findings")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 1 || *round < 1 || *findings == "" {
		return clikit.Usage("check review takes a spec id, --round <n> and --findings <file>")
	}

	review, err := c.readReview(*findings)
	if err != nil {
		return err
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	project, at, err := c.CheckoutHere(ctx, *slug)
	if err != nil {
		return err
	}

	report, err := c.Client.ReviewRound(ctx, project.Slug, pos[0], api.ReviewRoundRequest{
		Folder: at.Root, Round: *round, Scope: review.Scope, Model: review.Model, Findings: review.Findings,
	})
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(report, func() string { return formatRounds(report) })
}

// readReview reads the file strictly: a misspelt field would be a finding nobody counts.
func (c *cli) readReview(name string) (reviewFile, error) {
	if !filepath.IsAbs(name) {
		name = filepath.Join(c.Cwd, name)
	}

	text, err := os.ReadFile(name) //nolint:gosec // the file the caller names
	if err != nil {
		return reviewFile{}, fmt.Errorf("agentink-cli check review: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()

	var review reviewFile
	if err := dec.Decode(&review); err != nil {
		return reviewFile{}, fmt.Errorf("agentink-cli check review: %s: %w", name, err)
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return reviewFile{}, fmt.Errorf("agentink-cli check review: %s holds more than one round", name)
	}

	return review, nil
}

func formatRounds(r api.ReviewReport) string {
	var b strings.Builder

	for _, round := range r.Rounds {
		clikit.WriteLinef(&b, "round %d %-5s %d blocks, %d should, %d notes\n", round.Round, round.Scope, round.Blocks, round.Should, round.Notes)
	}

	clikit.WriteLinef(&b, "%d right, %d wrong, %d open\n", r.Right, r.Wrong, r.Open)

	if len(r.Missed) > 0 {
		clikit.WriteLinef(&b, "failed after a clean round: %s\n", strings.Join(r.Missed, ", "))
	}

	return b.String()
}
