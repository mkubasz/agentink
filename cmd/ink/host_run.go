package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/mkubasz/agentink/internal/hostd"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
)

const maxHostLimit = 100

// machineError is an answer about the daemon of this machine, with its exit code.
type machineError struct {
	msg  string
	code int
}

func (e machineError) Error() string { return e.msg }

// aboutMachine explains the errors of commands that only a registered machine has.
func aboutMachine(err error) error {
	switch {
	case errors.Is(err, client.ErrUnknownRoute):
		return machineError{"this is the hub, not a registered machine: ink host ls shows the machines", exitError}
	case errors.Is(err, client.ErrUnreachable):
		return machineError{"the daemon of this machine is not running: start it with 'ink host run'", exitUnreachable}
	default:
		return err
	}
}

// grpcLogger guards gRPC's one logger of the process.
var grpcLogger sync.Once

// hostRun is the daemon of a registered machine. It runs until a signal, or until
// the hub revokes the machine, which is no failure: starting it again would not help.
func (c *cli) hostRun(args []string) error {
	fs := flag.NewFlagSet("ink host run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	limit := fs.Int("limit", hostd.DefaultLimit, "how many missions run at once")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) != 0 || *limit < 1 || *limit > maxHostLimit {
		return usageError{fmt.Sprintf("host run takes only --limit <1-%d>", maxHostLimit)}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return c.runDaemon(ctx, *limit)
}

func (c *cli) runDaemon(ctx context.Context, limit int) error {
	logger := config.NewLogger(c.stderr, c.cfg.LogLevel, c.cfg.LogFormat)

	grpcLogger.Do(func() { grpcapi.UseLogger(logger) })

	d, err := hostd.Open(hostd.Config{DataDir: c.cfg.DataDir, Socket: c.cfg.SocketPath, Version: Version, Limit: limit, Logger: logger})
	if err != nil {
		return err //nolint:wrapcheck // hostd's errors are already named
	}

	err = d.Run(ctx)
	if closeErr := d.Close(); err == nil {
		err = closeErr
	}

	if errors.Is(err, hostd.ErrRevoked) {
		fmt.Fprintln(c.stdout, "the hub revoked this machine; what it did not send stays in", c.cfg.DataDir)

		return nil
	}

	return err //nolint:wrapcheck // hostd's errors are already named
}

func (c *cli) hostStatus(args []string) error {
	if len(args) > 0 {
		return usageError{"host status takes no arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	st, err := c.client.Self(ctx)
	if err != nil {
		return aboutMachine(err)
	}

	return c.print(st, func() string {
		var b strings.Builder

		fmt.Fprintf(&b, "host     %s (ink %s, at most %d missions)\n", st.Host, st.Version, st.Limit)
		fmt.Fprintf(&b, "hub      %s: %s\n", st.Hub, st.Link)

		if st.Problem != "" {
			fmt.Fprintf(&b, "         %s\n", st.Problem)
		}

		if st.LastContact != "" {
			fmt.Fprintf(&b, "contact  %s\n", st.LastContact)
		}

		fmt.Fprintf(&b, "projects %s\nwaiting  %d\n", orNone(st.Projects), st.WaitingItems)

		for _, r := range st.Refused {
			fmt.Fprintf(&b, "refused  %s %s: %s\n", r.ID, r.Kind, r.Reason)
		}

		return b.String()
	})
}

func (c *cli) hostRetry(args []string) error {
	fs := flag.NewFlagSet("ink host retry", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String(keyProject, "", "every refused item of this project")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) > 1 || (len(positional) == 0) == (*project == "") {
		return usageError{"host retry takes one refused item's id (ink host status), or --project <slug>"}
	}

	req := api.HostRetryRequest{Project: *project}
	if len(positional) == 1 {
		req.ID = positional[0]
	}

	ctx, cancel := c.ctx()
	defer cancel()

	res, err := c.client.RetryRefused(ctx, req)
	if err != nil {
		return aboutMachine(err)
	}

	return c.print(res, func() string { return fmt.Sprintf("%d sent again\n", res.Retried) })
}
