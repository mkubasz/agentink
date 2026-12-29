// Package cli is agentink-cli: it reads the command line, resolves where the
// hub is and hands the command to the package that owns it. The commands live
// in the sub-packages (docs/architecture/modular-hub.md, "CLI split").
package cli

import (
	"fmt"
	"io"

	"github.com/mkubasz/agentink/internal/cli/check"
	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/cli/hook"
	"github.com/mkubasz/agentink/internal/cli/host"
	"github.com/mkubasz/agentink/internal/cli/instance"
	"github.com/mkubasz/agentink/internal/cli/mcp"
	"github.com/mkubasz/agentink/internal/cli/mission"
	"github.com/mkubasz/agentink/internal/cli/questions"
	"github.com/mkubasz/agentink/internal/cli/scout"
	"github.com/mkubasz/agentink/internal/cli/spec"
	"github.com/mkubasz/agentink/internal/cli/workspace"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// Run is agentink-cli: it returns the exit code. version is stamped into the
// binary by the justfile's ldflags.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, cwd, version string) int {
	g, rest, err := extractGlobalFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "agentink-cli: %v\n\n%s", err, clikit.UsageText)

		return clikit.ExitUsage
	}

	if len(rest) == 0 {
		fmt.Fprint(stderr, clikit.UsageText)

		return clikit.ExitUsage
	}

	if rest[0] == "hook" && (len(rest) < 2 || rest[1] != "install") {
		return hook.RunAdapter(rest[1:], g.socket, stdin, stdout, getenv)
	}

	cfg, err := config.Resolve("", g.socket, getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return clikit.ExitError
	}

	env := &clikit.Env{
		Stdin: stdin, Stdout: stdout, Stderr: stderr, Getenv: getenv, Cwd: cwd, Cfg: cfg,
		JSON: g.asJSON, Client: client.New(cfg.SocketPath), Timeout: g.timeout, TimeoutGiven: g.timeoutGiven, Version: version,
	}

	return dispatch(env, rest[0], rest[1:])
}

func dispatch(c *clikit.Env, cmd string, args []string) int {
	switch cmd {
	case "version":
		fmt.Fprintln(c.Stdout, "agentink-cli", c.Version)

		return clikit.ExitOK
	case "help", "-h", "--help":
		fmt.Fprint(c.Stdout, clikit.UsageText)

		return clikit.ExitOK
	}

	handlers := map[string]func(*clikit.Env, []string) error{
		"ask":      questions.Ask,
		"answer":   questions.Answer,
		"inbox":    questions.Inbox,
		"withdraw": questions.Withdraw,
		"spec":     spec.Spec,
		"check":    check.Check,
		"plan":     spec.Plan,
		"mission":  mission.Mission,
		"module":   spec.Module,
		"review":   mission.Review,
		"graph":    workspace.Graph,
		"report":   workspace.Report,
		keyScout:   scout.Scout,
		keyStatus:  status,
		keyProject: workspace.Project,
		"village":  workspace.Village,
		"device":   workspace.Device,
		"host":     host.Host,
		"instance": instance.Instance,
		"hook":     hook.Command,
		"mcp":      mcp.MCP,
	}

	if fn, ok := handlers[cmd]; ok {
		return c.Exit(fn(c, args))
	}

	fmt.Fprintf(c.Stderr, "agentink-cli: unknown command %q\n\n%s", cmd, clikit.UsageText)

	return clikit.ExitUsage
}

func status(c *clikit.Env, args []string) error {
	if len(args) > 0 {
		return clikit.Usage("status takes no arguments")
	}

	ctx, cancel := c.Ctx()
	defer cancel()

	st, err := c.Client.Status(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.Print(st, func() string {
		return fmt.Sprintf("agentinkd %s · data %s · render %s · share %s · %d projects · %d open questions\n", st.Version, st.DataDir, st.Render, st.WebDAV, st.Projects, st.OpenQuestions)
	})
}
