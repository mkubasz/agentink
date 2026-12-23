package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// exitPending says the question is known but the owner has not answered yet:
// the agent ends its turn and comes back when its orchestrator says so.
const exitPending = 4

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

// errPending carries the pending status up to exit().
var errPending = errors.New("no answer yet")

// answer prints where a question stands and, once confirmed, the owner's words.
// With --wait <duration>, it streams GET /v1/events until confirmed or timeout.
func (c *cli) answer(args []string) error {
	fs := flag.NewFlagSet("agentink-cli answer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	wait := fs.Duration("wait", 0, "wait up to this long for a confirmed answer")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return usageError{"answer takes one argument: the question id"}
	}

	if *wait < 0 {
		return usageError{"--wait must be a positive duration"}
	}

	id := positional[0]
	if err := client.CheckID(id); err != nil {
		return err
	}

	var q api.Question

	if *wait > 0 {
		waitCtx, cancel := context.WithTimeout(context.Background(), *wait)
		defer cancel()

		q, err = c.client.WaitQuestion(waitCtx, id)
		if errors.Is(err, client.ErrWaitTimeout) {
			ctx, fcancel := c.ctx()
			latest, lerr := c.client.Question(ctx, id)

			fcancel()

			if lerr == nil {
				_ = c.print(latest, func() string { return formatQuestion(latest) })
			}

			return errPending
		}
	} else {
		ctx, cancel := c.ctx()
		defer cancel()

		q, err = c.client.Question(ctx, id)
	}

	if err != nil {
		if isUnknownQuestion(err) {
			return fmt.Errorf("unknown question %s", id)
		}

		return err
	}

	if perr := c.print(q, func() string { return formatQuestion(q) }); perr != nil {
		return perr
	}

	if err := unanswerable(id, q); err != nil {
		return err
	}

	if !answered(q.Status) {
		return errPending
	}

	return nil
}

func answered(status string) bool {
	return status == domain.StatusConfirmed || status == domain.StatusDelivered
}

func formatQuestion(q api.Question) string {
	var b strings.Builder

	writeLinef(&b, "%s · %s · %s · %s\n", q.QuestionID, q.Project, q.Kind, q.Status)
	writeLinef(&b, "%s\n", q.Title)

	switch {
	case answered(q.Status):
		b.WriteString("answer: " + q.Words + "\n") // the owner's own lines
	case q.Status == domain.StatusWithdrawn:
		b.WriteString("withdrawn: the question is no longer relevant; do not wait for an answer\n")
	case q.Status == statusRefused:
		writeLinef(&b, "refused by the hub: %s; it will not be answered\n", q.Refusal)
	default:
		b.WriteString("no answer yet: end your turn; the orchestrator resumes you when the owner has written\n")
	}

	return b.String()
}
