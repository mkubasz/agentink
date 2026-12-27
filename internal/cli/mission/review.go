package mission

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

func (c *cli) review(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("review needs a subcommand: show")
	}

	if args[0] != clikit.SubShow {
		return clikit.Usage(fmt.Sprintf("unknown review subcommand %q", args[0]))
	}

	fs := flag.NewFlagSet("agentink-cli review show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	pos, err := clikit.ParseInterspersed(fs, args[1:])
	if err != nil || len(pos) != 1 {
		return clikit.Usage("review show takes one review id")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	rev, err := c.Client.Review(ctx, pos[0])
	if err != nil {
		return err
	}

	return c.Print(rev, func() string { return formatReview(rev) })
}

// formatReview prints a review for the agent that is to act on it: where each
// comment stands, the lines it was written on and what the owner says.
func formatReview(rev api.MissionReview) string {
	var b strings.Builder

	clikit.WriteLinef(&b, "review %s of mission %s: %s\n", rev.ID, rev.MissionID, reviewOutcome(rev))

	if rev.Note != "" {
		b.WriteString("\nNote:\n")
		writeQuoted(&b, "  ", rev.Note)
	}

	for i, c := range rev.Comments {
		lines := strconv.Itoa(c.StartLine)
		if c.EndLine != c.StartLine {
			lines += "-" + strconv.Itoa(c.EndLine)
		}

		side := ""
		if c.Side == "old" {
			side = " (the version before the mission)"
		}

		clikit.WriteLinef(&b, "\n%d. %s:%s%s\n", i+1, c.Path, lines, side)

		if c.Quote != "" {
			writeQuoted(&b, "  > ", c.Quote)
		}

		writeQuoted(&b, "  ", c.Text)
	}

	return b.String()
}

func reviewOutcome(rev api.MissionReview) string {
	switch rev.Verdict {
	case "changes":
		return "changes requested"
	case "accept":
		return "accepted"
	default:
		return rev.Status
	}
}

// writeQuoted prints each line of text after prefix, so that no line of it can
// pass for one of agentink-cli's own.
func writeQuoted(b *strings.Builder, prefix, text string) {
	for line := range strings.Lines(strings.ReplaceAll(strings.TrimRight(text, "\r\n"), "\r\n", "\n")) {
		b.WriteString(prefix + plaintext.Clean(strings.TrimSuffix(line, "\n")) + "\n")
	}
}
