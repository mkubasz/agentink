package questions

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// unanswerable is the error of a question that will never be answered: withdrawn, or
// refused by the hub.
func unanswerable(id string, q api.Question) error {
	if q.Status == domain.StatusWithdrawn {
		return fmt.Errorf("question %s was withdrawn: it will not be answered", id)
	}

	return refusal(q)
}

// statusRefused is a question that the hub refused: asked on a registered machine,
// only that machine shows it (ADR 0022).
const statusRefused = "refused"

// answer prints where a question stands and, once confirmed, the owner's words.
// With --wait <duration>, it streams GET /v1/events until confirmed or timeout.
func (c *cli) answer(args []string) error {
	fs := flag.NewFlagSet("agentink-cli answer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	wait := fs.Duration("wait", 0, "wait up to this long for a confirmed answer")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return clikit.Usage("answer takes one argument: the question id")
	}

	if *wait < 0 {
		return clikit.Usage("--wait must be a positive duration")
	}

	id := positional[0]
	if err := client.CheckID(id); err != nil {
		return err
	}

	var q api.Question

	if *wait > 0 {
		waitCtx, cancel := context.WithTimeout(context.Background(), *wait)
		defer cancel()

		q, err = c.Client.WaitQuestion(waitCtx, id)
		if errors.Is(err, client.ErrWaitTimeout) {
			ctx, fcancel := c.Ctx()
			latest, lerr := c.Client.Question(ctx, id)

			fcancel()

			if lerr == nil {
				_ = c.Print(latest, func() string { return FormatQuestion(latest) })
			}

			return clikit.ErrPending
		}
	} else {
		ctx, cancel := c.Ctx()
		defer cancel()

		q, err = c.Client.Question(ctx, id)
	}

	if err != nil {
		if isUnknownQuestion(err) {
			return fmt.Errorf("unknown question %s", id)
		}

		return err
	}

	if perr := c.Print(q, func() string { return FormatQuestion(q) }); perr != nil {
		return perr
	}

	if err := unanswerable(id, q); err != nil {
		return err
	}

	if !Answered(q.Status) {
		return clikit.ErrPending
	}

	return nil
}

// Answered says the owner's words are confirmed or delivered.
// Answered says the owner's words are confirmed or delivered.
func Answered(status string) bool {
	return status == domain.StatusConfirmed || status == domain.StatusDelivered
}

// FormatQuestion is the text of a question and where it stands.
func FormatQuestion(q api.Question) string {
	var b strings.Builder

	clikit.WriteLinef(&b, "%s · %s · %s · %s\n", q.QuestionID, q.Project, q.Kind, q.Status)
	clikit.WriteLinef(&b, "%s\n", q.Title)

	switch {
	case Answered(q.Status):
		b.WriteString("answer: " + q.Words + "\n") // the owner's own lines
	case q.Status == domain.StatusWithdrawn:
		b.WriteString("withdrawn: the question is no longer relevant; do not wait for an answer\n")
	case q.Status == statusRefused:
		clikit.WriteLinef(&b, "refused by the hub: %s; it will not be answered\n", q.Refusal)
	default:
		b.WriteString("no answer yet: end your turn; the orchestrator resumes you when the owner has written\n")
	}

	return b.String()
}
