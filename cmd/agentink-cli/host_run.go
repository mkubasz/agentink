package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentrex "github.com/mkubasz/agentink/internal/agents/domain/rex"
	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/daemon/missions"
	"github.com/mkubasz/agentink/internal/daemon/spool"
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
		return machineError{"this is the hub, not a registered machine: agentink-cli host ls shows the machines", exitError}
	case errors.Is(err, client.ErrUnreachable):
		return machineError{"the daemon of this machine is not running: start it with 'agentink-cli host run'", exitUnreachable}
	default:
		return err
	}
}

// grpcLogger guards gRPC's one logger of the process.
var grpcLogger sync.Once

// hostRun is the daemon of a registered machine. It runs until a signal, or until
// the hub revokes the machine, which is no failure: starting it again would not help.
func (c *cli) hostRun(args []string) error {
	fs := flag.NewFlagSet("agentink-cli host run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	limit := fs.Int("limit", daemon.DefaultLimit, "how many missions run at once")
	spoolMB := fs.Float64("spool-mb", spool.DefaultSpoolLimit>>20, "how many MB the spool takes before the oldest activity goes")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) != 0 || *limit < 1 || *limit > maxHostLimit || !(*spoolMB >= minSpoolMB && *spoolMB <= maxSpoolMB) {
		return usageError{fmt.Sprintf("host run takes only --limit <1-%d> and --spool-mb <%g-%d>", maxHostLimit, minSpoolMB, maxSpoolMB)}
	}

	// Started by hand, it gets a SIGHUP when ssh goes away. Ended by that it would leave
	// a git behind, which takes the next mission's directory for its own. Under nohup it
	// is to stay, and asking for the signal would undo that.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}

	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()

	return c.runDaemon(ctx, *limit, int64(*spoolMB*(1<<20)))
}

// The spool's bounds: a few activity entries, and more than a disk of a small VPS.
const (
	minSpoolMB = 0.01
	maxSpoolMB = 64 << 10
)

func (c *cli) runDaemon(ctx context.Context, limit int, spool int64) error {
	logger := config.NewLogger(c.stderr, c.cfg.LogLevel, c.cfg.LogFormat)

	grpcLogger.Do(func() { grpcapi.UseLogger(logger) })

	launcher, err := c.launcher()
	if err != nil {
		return err
	}

	d, err := daemon.Open(daemon.Config{
		DataDir: c.cfg.DataDir, Socket: c.cfg.SocketPath, Version: Version, Limit: limit, Spool: spool, Launcher: launcher, Logger: logger,
	})
	if err != nil {
		return err //nolint:wrapcheck // the daemon's errors are already named
	}

	err = d.Run(ctx)
	if closeErr := d.Close(); err == nil {
		err = closeErr
	}

	if errors.Is(err, daemon.ErrRevoked) {
		fmt.Fprintln(c.stdout, "the hub revoked this machine; what it did not send stays in", c.cfg.DataDir)

		return nil
	}

	return err //nolint:wrapcheck // the daemon's errors are already named
}

// launcher is how missions start here: with this machine's own profiles, skills and
// Rex, whatever the hub has.
func (c *cli) launcher() (missions.Launcher, error) {
	profiles, err := agentprofiles.LoadProfiles(c.cfg.ProfilesFile)
	if err != nil {
		return missions.Launcher{}, err //nolint:wrapcheck // the catalog's errors name the file
	}

	skills, err := agentprofiles.LoadSkills(c.cfg.SkillsFile, c.cfg.SkillDirs)
	if err != nil {
		return missions.Launcher{}, err //nolint:wrapcheck // the catalog's errors name the file
	}

	ink := c.cfg.InkBin
	if ink == "" {
		if ink, err = os.Executable(); err != nil {
			return missions.Launcher{}, fmt.Errorf("where this program is: %w", err)
		}
	}

	l := missions.Launcher{Profiles: profiles, Skills: skills, InkBin: ink}
	if c.cfg.RexBin != "off" {
		l.Runtime = agentrex.NewRexRuntime(agentrex.RexRuntimeOptions{RexBin: c.cfg.RexBin, RexServer: c.cfg.RexServer})
	}

	return l, nil
}

// hostProject gives this machine a repository to work on. The clone may take long, so
// only a signal or --timeout ends it.
func (c *cli) hostProject(args []string) error {
	usage := usageError{"host project takes: add <slug> [--dir <path>] [--url <address>]"}
	if len(args) == 0 || args[0] != subcmdAdd {
		return usage
	}

	fs := flag.NewFlagSet("agentink-cli host project add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "the repository on this machine, or where to clone it")
	url := fs.String("url", "", "where to clone it from")

	positional, err := parseInterspersed(fs, args[1:])
	if err != nil || len(positional) != 1 {
		return usage
	}

	// The daemon runs in another directory than this command.
	if *dir != "" && !filepath.IsAbs(*dir) {
		*dir = filepath.Join(c.cwd, *dir)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if c.timeout != defaultTimeout {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	res, err := c.client.AddHostProject(ctx, api.HostProjectRequest{Slug: positional[0], Dir: *dir, URL: *url})
	if err != nil {
		return aboutMachine(err)
	}

	return c.print(res, func() string {
		text := linef("%s is in %s\n", res.Slug, res.Dir)
		if !res.Allowed {
			text += linef("the hub does not let this machine see it yet; type on the hub: agentink-cli host allow <machine> %s\n", res.Slug)
		}

		text += trustStep(res.Dir)

		return text
	})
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

		writeLinef(&b, "host     %s (agentink-cli %s, at most %d missions)\n", st.Host, st.Version, st.Limit)
		writeLinef(&b, "hub      %s: %s\n", st.Hub, st.Link)

		if st.Problem != "" {
			writeLinef(&b, "         %s\n", st.Problem)
		}

		if st.LastContact != "" {
			writeLinef(&b, "contact  %s\n", st.LastContact)
		}

		writeLinef(&b, "projects %s\nwaiting  %d\n", orNone(st.Projects), st.WaitingItems)

		for _, r := range st.Refused {
			writeLinef(&b, "refused  %s %s: %s\n", r.ID, r.Kind, r.Reason)
		}

		for _, k := range st.Kept {
			writeLinef(&b, "kept     %s (%s): %s\n", k.Dir, k.Branch, k.Reason)
		}

		return b.String()
	})
}

func (c *cli) hostRetry(args []string) error {
	fs := flag.NewFlagSet("agentink-cli host retry", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String(keyProject, "", "every refused item of this project")

	positional, err := parseInterspersed(fs, args)
	if err != nil || len(positional) > 1 || (len(positional) == 0) == (*project == "") {
		return usageError{"host retry takes one refused item's id (agentink-cli host status), or --project <slug>"}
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

	return c.print(res, func() string { return linef("%d sent again\n", res.Retried) })
}
