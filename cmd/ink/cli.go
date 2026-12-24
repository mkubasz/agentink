package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// Exit codes, documented in skills/ink/SKILL.md.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitUnreachable = 3
	subcmdList      = "list"
	subcmdShow      = "show"
	subcmdRun       = "run"
	subcmdPlan      = "plan"
	subcmdAdd       = "add"
	subcmdLaunch    = "launch"
	keyProject      = "project"
	keyArea         = "area"
	keyColumn       = "column"
	keyOrchestrator = "orchestrator"
	keyType         = "type"
	keyStatus       = "status"
	keyScout        = "scout"
)

const usage = `ink — talk to the AgentInk hub (inkd)

Usage:
  ink [--socket PATH] [--json] [--timeout D] <command> [args]

Commands:
  ask <file|-> [--project SLUG] [--spec-id ID] [--round-id R] [--plan-id P] [--area A] [--tag T] [--wait 5m]
  answer <id> [--wait 5m]                 where a question stands; owner's words once confirmed
  inbox [--project SLUG]                  list the open questions
  withdraw <id> [<id>…] [--reason "..."]  take back stale questions (drops them from the inbox)
  spec ls [--project P] [--plan PL] [--column C] [--area A] [--all]
  spec show <ID> [--project P] [--full]   compact spec summary (<=40 lines default)
  spec new <path> [--project P]           register a spec file /spec-new wrote
  spec move <ID> <column|step> [--status S] [--note "..."] [--origin flow]
  spec level <ID> <light|medium|high> --note "<who>: <why>" [--origin flow]
  spec log <ID> "<msg>"                   append a single-line log entry
  spec sync [--agent A…] [--all] [--project P|--dir D] [--from SRC] [--dry-run]  update agent skills (spec-flow, spec*, ink)
  check plan <ID> [--accept] [--project P]   what the spec's plan lacks, read here without the hub;
                                          --accept has the hub keep it as the plan to be built
  check run <ID> <row>… | --all [--project P]   run the spec's gate rows in this checkout and keep the results in the hub;
                                          a command may take 30m, or --timeout D
  check status <ID> [--project P]         the gate rows and whether their results hold for the code here
  check ready <ID> --for <step> [--status S] [--project P]   may the spec move there? says what is missing
  check waive <ID> <row> --why "…" [--project P]   ask the owner to let the spec go on without the row:
                                          4 while the owner has not answered, 0 waived, 1 not
  check seen <ID> <row> --saw "…" --evidence <file>… [--failed] [--project P]   keep what a browser or a hand showed
  check review <ID> --round <n> --findings <file> [--project P]   hand over what a review round found
  plan ls [--project P]                   list base plans and progress
  plan next <plan> [--project P]          first unclosed item in a base plan
  module ls [--project P]                 the owner's module map + uncommitted files of critical modules here
  mission ls [--project P] [--status S] [--limit N]
  mission preview [--project P] [--profile agy] [--workflow W] [--tag T] "<prompt>"
  mission launch [--project P] [--profile agy] [--spec-id ID] [--idempotency-key K] [--share-folder] [--worktree] "<prompt>"
  mission show <mission-id> [--after N]   the mission's activity timeline (also a Scout expedition id)
  mission resume <mission-id>             where a session left off + answered vs pending questions
  mission reopen <mission-id> [--prompt P] [--share-folder]  reopen/resume a closed mission in Rex
  mission focus <mission-id>              focus mission pane in Rex
  mission stop <mission-id>               stop mission pane cleanly in Rex
  review show <review-id>                 the owner's review of a mission's changes: verdict, note, comments
  graph [status|enrich|install]           inspect, batch-tag, or enable DuckPGQ Decision Knowledge Graph
  report [--project P] [--mission-id M] [--from-ref REF] [--save]  generate Business & Architecture Report (Mermaid)
  scout ls [--project P] [--status S]     list Scout research expeditions
  scout show <id>                         show expedition waypoints and status
  scout new "<topic>" [--project P] [--equip ID…] [--auto-start]
  scout launch <id>                       launch Scout expedition in Rex
  scout step <id> <wp-id> --status S [--sources N] [--note "..."]
  scout note <id> "<message>"             append Scholar/Scout field note
  scout ask <id> --title "..." [--option "A:..."] [--recommend A] [--wait 5m]
  scout report <id> --file <path|->       save final Markdown report
  scout stop <id>                         stop a running Scout expedition
  scout equipment                         list configured search/browser tools
  status                                  is inkd up, how many projects and questions
  project add [path] [--slug S] [--name N] [--specs-dir D] [--orchestrator O] [--type T] [--tag TAG]
  project list
  village show [--project P]
  village set <file|-> [--project P]
  village add-building --type T --x X --y Y [--id ID] [--label L] [--area A] [--stage S…] [--project P]
  village move-building <id> --x X --y Y [--project P]
  village remove-building <id> [--project P]
  village road <add|remove> <x,y> [<x,y>…] [--project P]
  village reset [--project P]
  device add <name> --project SLUG [--project SLUG…] [--profile supernote-manta|boox-tab-x-c|…]
  device revoke <name>
  device list
  host add <name> [--project SLUG…] [--ssh user@host[:port]]   register a machine for agents (or renew its one-use code)
  host ls                                 registered machines and whether they can be reached
  host ssh <name> <user@host[:port]>      where the Mac reaches a machine: its tunnel and the fetch of its branches
  host allow <name> <project>             let a machine see one more project
  host revoke <name> [--stop]             end a machine's access (--stop ends its running missions and lets its unpushed branches go)
  host join --hub 127.0.0.1:PORT --code CODE   on the machine: exchange the code for its token
  host run [--limit N]                    on the machine: keep the link to the hub, at most N missions at once (default 2)
           [--spool-mb MB]                what waits for the hub may take MB before the oldest activity goes (default 256)
  host status                             on the machine: the link, what waits for the hub and what it refused
  host retry <id> | --project SLUG        on the machine: send refused items again
  hook <claude|agy|pi>                    agent hook adapter: payload on stdin, always prints {} and exits 0
  hook install [--claude] [--agy] [--pi] [--project P|--dir D] [--dry-run]  install/update auto-register hooks for Claude, agy & Pi
  mcp [config]                            run AgentInk MCP stdio server (or print Claude/Antigravity MCP config)
  version

Exit codes: 0 ok · 1 error · 2 usage · 3 inkd is not running · 4 no answer yet
`

type cli struct {
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	getenv  func(string) string
	cfg     config.Config // where this machine's data and socket are
	cwd     string
	json    bool
	client  *client.Client
	timeout time.Duration
	// timeoutGiven says that the caller chose timeout.
	timeoutGiven bool
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, cwd string) int {
	g, rest, err := extractGlobalFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "ink: %v\n\n%s", err, usage)

		return exitUsage
	}

	if len(rest) == 0 {
		fmt.Fprint(stderr, usage)

		return exitUsage
	}

	if rest[0] == "hook" && (len(rest) < 2 || rest[1] != "install") {
		return runHook(rest[1:], g.socket, stdin, stdout, getenv)
	}

	cfg, err := config.Resolve("", g.socket, getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return exitError
	}

	c := &cli{
		stdin: stdin, stdout: stdout, stderr: stderr, getenv: getenv, cwd: cwd, cfg: cfg,
		json: g.asJSON, client: client.New(cfg.SocketPath), timeout: g.timeout, timeoutGiven: g.timeoutGiven,
	}

	return c.dispatch(rest[0], rest[1:])
}

func (c *cli) dispatch(cmd string, args []string) int {
	switch cmd {
	case "version":
		fmt.Fprintln(c.stdout, "ink", Version)

		return exitOK
	case "help", "-h", "--help":
		fmt.Fprint(c.stdout, usage)

		return exitOK
	}

	handlers := map[string]func([]string) error{
		"ask":      c.ask,
		"answer":   c.answer,
		"inbox":    c.inbox,
		"withdraw": c.withdraw,
		"spec":     c.spec,
		"check":    c.check,
		subcmdPlan: c.plan,
		"mission":  c.mission,
		"module":   c.module,
		"review":   c.review,
		"graph":    c.graph,
		"report":   c.report,
		keyScout:   c.scout,
		keyStatus:  c.status,
		keyProject: c.project,
		"village":  c.village,
		"device":   c.device,
		"host":     c.host,
		"hook":     c.hookCmd,
		"mcp":      c.mcp,
	}

	if fn, ok := handlers[cmd]; ok {
		return c.exit(fn(args))
	}

	fmt.Fprintf(c.stderr, "ink: unknown command %q\n\n%s", cmd, usage)

	return exitUsage
}

// usageError is a wrong invocation: exit 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func (c *cli) exit(err error) int {
	var (
		ue usageError
		me machineError
		ae *client.APIError
	)

	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &me):
		fmt.Fprintln(c.stderr, "ink:", plaintext.Clean(me.msg))

		return me.code
	case errors.As(err, &ue):
		fmt.Fprintf(c.stderr, "ink: %s\n\n%s", ue.msg, usage)

		return exitUsage
	case errors.As(err, &ae) && ae.Refusal != nil:
		return c.refused(*ae.Refusal)
	case errors.Is(err, client.ErrRequestTimeout):
		fmt.Fprintf(c.stderr, "ink: inkd did not answer one request within %s (the limit of one request)\n", client.RequestTimeout)

		return exitUnreachable
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintf(c.stderr, "ink: inkd did not answer within %s (raise --timeout)\n", c.timeout)

		return exitUnreachable
	case errors.Is(err, client.ErrBadID):
		fmt.Fprintln(c.stderr, "ink:", err, "(give the id, name or --project)")

		return exitUsage
	case errors.Is(err, client.ErrUnknownRoute):
		fmt.Fprintln(c.stderr, "ink: inkd does not know this request: it is older than this ink; restart inkd")

		return exitUnreachable
	case errors.Is(err, client.ErrUnreachable):
		fmt.Fprintln(c.stderr, "ink: inkd is not running: start it with 'inkd' (then 'ink status')")

		return exitUnreachable
	case errors.Is(err, errPending):
		return exitPending
	case errors.Is(err, errNotConfirmed):
		return exitError
	default:
		fmt.Fprintln(c.stderr, "ink:", plaintext.Clean(err.Error()))

		return exitError
	}
}

func (c *cli) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.timeout)
}

func (c *cli) print(v any, text func() string) error {
	if c.json {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")

		return enc.Encode(v) //nolint:wrapcheck // the writer is the terminal; nothing to add
	}

	fmt.Fprint(c.stdout, plaintext.Clean(text()))

	return nil
}

func (c *cli) status(args []string) error {
	if len(args) > 0 {
		return usageError{"status takes no arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	st, err := c.client.Status(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	return c.print(st, func() string {
		return fmt.Sprintf("inkd %s · data %s · render %s · share %s · %d projects · %d open questions\n", st.Version, st.DataDir, st.Render, st.WebDAV, st.Projects, st.OpenQuestions)
	})
}

func (c *cli) inbox(args []string) error {
	fs := flag.NewFlagSet("ink inbox", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "only this project")

	if positional, err := parseInterspersed(fs, args); err != nil || len(positional) != 0 {
		return usageError{"inbox takes no arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	rows, err := c.client.Inbox(ctx, *project)
	if err != nil {
		return err //nolint:wrapcheck // the client's errors are already named
	}

	if rows == nil {
		rows = []api.InboxRow{}
	}

	return c.print(rows, func() string { return formatInbox(rows, time.Now()) })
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

		writeLinef(&b, "%s %s  %-9s %-10s %-8s %6s  %s\n", mark, r.QuestionID, r.Kind, r.Project, r.Status, age(now.Sub(r.AskedAt)), r.Title)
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
