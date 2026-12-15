package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// withdraw takes back one or more stale questions. Each id is withdrawn on
// its own; the first failure stops the run and is reported.
func (c *cli) withdraw(args []string) error {
	fs := flag.NewFlagSet("ink withdraw", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	reason := fs.String("reason", "", "why the question is no longer relevant")

	ids, err := parseInterspersed(fs, args)
	if err != nil || len(ids) == 0 {
		return usageError{"withdraw takes one or more question ids"}
	}

	out := make([]api.Question, 0, len(ids))

	for _, id := range ids {
		ctx, cancel := c.ctx()
		q, werr := c.client.WithdrawQuestion(ctx, id, api.WithdrawQuestionRequest{Reason: *reason, Actor: "ink"})

		cancel()

		if werr != nil {
			var apiErr *client.APIError
			if errors.As(werr, &apiErr) && apiErr.Status == 404 {
				return fmt.Errorf("unknown question %s", id)
			}

			return fmt.Errorf("withdraw %s: %w", id, werr)
		}

		out = append(out, q)
	}

	return c.print(out, func() string {
		var b strings.Builder
		for _, q := range out {
			fmt.Fprintf(&b, "%s withdrawn  %s\n", q.QuestionID, q.Title)
		}

		return b.String()
	})
}
