package questions

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) inbox(args []string) error {
	fs := flag.NewFlagSet("agentink-cli inbox", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "only this project")

	if positional, err := clikit.ParseInterspersed(fs, args); err != nil || len(positional) != 0 {
		return clikit.Usage("inbox takes no arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	rows, err := c.Client.Inbox(ctx, *project)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	if rows == nil {
		rows = []api.InboxRow{}
	}

	return c.Print(rows, func() string { return formatInbox(rows, time.Now()) })
}

func formatInbox(rows []api.InboxRow, now time.Time) string {
	if len(rows) == 0 {
		return "nothing waits on you\n"
	}

	var b strings.Builder

	for _, r := range rows {
		mark := " "
		if r.Critical {
			mark = "!"
		}

		clikit.WriteLinef(&b, "%s %s  %-9s %-10s %-8s %6s  %s\n", mark, r.QuestionID, r.Kind, r.Project, r.Status, age(now.Sub(r.AskedAt)), r.Title)
	}

	return b.String()
}

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
