package host

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/daemon"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) host(args []string) error {
	if len(args) == 0 {
		return clikit.Usage("host needs a subcommand: add, ls, ssh, allow, revoke, join, run, project, status or retry")
	}

	switch args[0] {
	case clikit.SubAdd:
		return c.hostAdd(args[1:])
	case "ls", clikit.SubList:
		return c.hostList()
	case "ssh":
		return c.hostAddress(args[1:])
	case "allow":
		return c.hostAllow(args[1:])
	case "revoke":
		return c.hostRevoke(args[1:])
	case "join":
		return c.hostJoin(args[1:])
	case "run":
		return c.hostRun(args[1:])
	case clikit.KeyProject:
		return c.hostProject(args[1:])
	case clikit.KeyStatus:
		return c.hostStatus(args[1:])
	case "retry":
		return c.hostRetry(args[1:])
	default:
		return clikit.Usage(fmt.Sprintf("unknown host subcommand %q", args[0]))
	}
}

// hostAdd registers a machine and prints its one-use code exactly once.
func (c *cli) hostAdd(args []string) error {
	fs := flag.NewFlagSet("agentink-cli host add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	ssh := fs.String("ssh", "", "the machine's SSH address, user@host[:port]")

	var projects clikit.MultiFlag

	fs.Var(&projects, clikit.KeyProject, "a project the machine may see (repeatable)")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return clikit.Usage("host add takes one argument: the machine's name, plus --project <slug> (repeatable) and --ssh <user@host[:port]>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.AddHost(ctx, api.AddHostRequest{Name: positional[0], SSH: *ssh, Projects: projects})
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(res, func() string {
		var b strings.Builder

		clikit.WriteLinef(&b, "host %s added (projects %s)\n", res.Host.Name, orNone(res.Host.Projects))
		clikit.WriteLinef(&b, "code: %s\n", res.Code)
		clikit.WriteLinef(&b, "The code works once, until %s. With the tunnel up, type on the machine:\n", res.ExpiresAt)

		if res.Listen == "" {
			clikit.WriteLinef(&b, "  agentink-cli host join --hub 127.0.0.1:<port> --code %s\n", res.Code)
			b.WriteString("agentinkd has no port for machines yet: start it with --host-listen 127.0.0.1:<port>.\n")

			return b.String()
		}

		clikit.WriteLinef(&b, "  agentink-cli host join --hub %s --code %s\n", res.Listen, res.Code)

		return b.String()
	})
}

func (c *cli) hostList() error {
	ctx, cancel := c.Ctx()
	defer cancel()

	res, err := c.Client.Hosts(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(res, func() string {
		if len(res.Hosts) == 0 {
			return "no machines: agentink-cli host add <name> --project <slug>\n"
		}

		var b strings.Builder

		for _, h := range res.Hosts {
			clikit.WriteLinef(&b, "%-16s %-13s %-10s %s", h.Name, h.Reach, h.Version, orNone(h.Projects))

			if len(h.Warnings) > 0 {
				clikit.WriteLinef(&b, "  ! %s", strings.Join(h.Warnings, ", "))
			}

			b.WriteByte('\n')
		}

		return b.String()
	})
}

// hostAddress sets where the Mac reaches a machine over SSH: its tunnel and the
// fetch of its branches use it (INK-19 contract, section 9).
func (c *cli) hostAddress(args []string) error {
	if len(args) != 2 {
		return clikit.Usage("host ssh takes two arguments: the machine's name and user@host[:port]")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	h, err := c.Client.SetHostAddress(ctx, args[0], args[1])
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(h, func() string { return clikit.Linef("%s is reached at %s\n", h.Name, h.SSH) })
}

func (c *cli) hostAllow(args []string) error {
	if len(args) != 2 {
		return clikit.Usage("host allow takes two arguments: the machine's name and a project")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	h, err := c.Client.AllowHost(ctx, args[0], args[1])
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(h, func() string { return clikit.Linef("%s may see %s\n", h.Name, orNone(h.Projects)) })
}

func (c *cli) hostRevoke(args []string) error {
	fs := flag.NewFlagSet("agentink-cli host revoke", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stop := fs.Bool("stop", false, "end the machine's running missions first")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) != 1 {
		return clikit.Usage("host revoke takes one argument: the machine's name, plus --stop")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	if err := c.Client.RevokeHost(ctx, positional[0], *stop); err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(map[string]string{"revoked": positional[0]}, func() string { return "revoked " + positional[0] + "\n" })
}

// hostJoin runs on the machine itself and talks to the hub through the tunnel,
// not to a local agentinkd.
func (c *cli) hostJoin(args []string) error {
	fs := flag.NewFlagSet("agentink-cli host join", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	hub := fs.String("hub", "", "the near end of the tunnel, 127.0.0.1:<port>")
	code := fs.String("code", "", "the one-use code from agentink-cli host add")

	positional, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(positional) != 0 || *hub == "" || *code == "" {
		return clikit.Usage("host join needs --hub 127.0.0.1:<port> and --code <code>")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	id, err := daemon.Join(ctx, c.Cfg.DataDir, *hub, *code, c.Version)
	if err != nil {
		return err //nolint:wrapcheck // the daemon's errors are already named
	}

	return c.Print(map[string]string{"host": id.Host, "hub": id.Hub}, func() string {
		return clikit.Linef("this machine is %s of the hub at %s\na daemon that runs takes this up by itself; else start one: agentink-cli host run\n", id.Host, id.Hub)
	})
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}

	return strings.Join(list, ", ")
}

// trustStep is the line `agentink-cli host project add` ends with: the one step the owner
// does by hand per project and machine. AgentInk never writes that consent into
// Claude's settings (ADR 0022), and an agent in an untrusted folder never speaks.
func trustStep(dir string) string {
	return "last step, by hand, once on this machine: run `claude` in " + dir +
		" and trust the folder; AgentInk never writes that consent into Claude's settings\n"
}
