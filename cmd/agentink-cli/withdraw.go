package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
)

// withdraw takes back one or more stale questions. Each id is withdrawn on
// its own; the first failure stops the run and is reported.
func (c *cli) withdraw(args []string) error {
	fs := flag.NewFlagSet("agentink-cli withdraw", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	reason := fs.String("reason", "", "why the question is no longer relevant")

	ids, err := parseInterspersed(fs, args)
	if err != nil || len(ids) == 0 {
		return usageError{"withdraw takes one or more question ids"}
	}

	for _, id := range ids {
		if err := client.CheckID(id); err != nil {
			return err
		}
	}

	out := make([]api.Question, 0, len(ids))

	for _, id := range ids {
		ctx, cancel := c.ctx()
		q, werr := c.client.WithdrawQuestion(ctx, id, api.WithdrawQuestionRequest{Reason: *reason, Actor: "ink"})

		cancel()

		if werr != nil {
			if isUnknownQuestion(werr) {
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

// isUnknownQuestion: the API's own 404 for a question id, never the mux's
// 404 of a route an older agentink-service lacks (that one is "restart agentink-service", exit 3).
func isUnknownQuestion(err error) bool {
	var apiErr *client.APIError

	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound && !apiErr.UnknownRoute
}
