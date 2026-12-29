// Package clikit holds what every agentink-cli command shares: the run
// environment, exit codes, error types, the help text and the flag helpers.
package clikit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// Exit codes, documented in skills/ink/SKILL.md.
const (
	ExitOK          = 0
	ExitError       = 1
	ExitUsage       = 2
	ExitUnreachable = 3
	// ExitPending says the question is known but the owner has not answered yet:
	// an answer the agent has to come back for, not a failure.
	ExitPending = 4
)

// DefaultTimeout bounds one command's calls to agentinkd unless --timeout says.
const DefaultTimeout = 30 * time.Second

// Subcommand and flag names that several commands share.
const (
	SubList         = "list"
	SubShow         = "show"
	SubRun          = "run"
	SubPlan         = "plan"
	SubAdd          = "add"
	SubLaunch       = "launch"
	KeyProject      = "project"
	KeyArea         = "area"
	KeyColumn       = "column"
	KeyOrchestrator = "orchestrator"
	KeyType         = "type"
	KeyStatus       = "status"
	KeyScout        = "scout"
)

// ErrPending carries the pending status up to Exit.
var ErrPending = errors.New("no answer yet")

// ErrNotConfirmed ends a check run whose rows are printed and not all confirmed.
var ErrNotConfirmed = errors.New("not every row is confirmed")

// UsageText is the help text agentink-cli prints for a wrong invocation and `help`.
const UsageText = `agentink-cli — talk to the AgentInk hub (agentinkd)

Usage:
  agentink-cli [--socket PATH] [--json] [--timeout D] <command> [args]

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
  spec sync [--agent A…] [--all] [--project P|--dir D] [--from SRC] [--dry-run]  update agent skills (spec-flow, spec*, ink skill)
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
  status                                  is agentinkd up, how many projects and questions
  project add [path] [--slug S] [--name N] [--specs-dir D] [--orchestrator O] [--type T] [--place ID] [--tag TAG]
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
  instance migrate [--dry-run] [--rollback [--force]] [--backup-dir D]  move an old data directory to the instance and profile layout (offline)
  hook <claude|agy|pi>                    agent hook adapter: payload on stdin, always prints {} and exits 0
  hook install [--claude] [--agy] [--pi] [--project P|--dir D] [--dry-run]  install/update auto-register hooks for Claude, agy & Pi
  mcp [config]                            run AgentInk MCP stdio server (or print Claude/Antigravity MCP config)
  version

Exit codes: 0 ok · 1 error · 2 usage · 3 agentinkd is not running · 4 no answer yet
`

// Env is one agentink-cli run: its streams, where this machine's data and socket
// are, and the client of agentinkd. Every command package gets the same Env.
type Env struct {
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	Getenv       func(string) string
	Cfg          config.Config // where this machine's data and socket are
	Cwd          string
	JSON         bool
	Client       *client.Client
	Timeout      time.Duration
	TimeoutGiven bool   // true when the caller explicitly passed --timeout
	Version      string // stamped into the binary by the justfile's ldflags
}

// UsageError is a wrong invocation: exit 2.
type UsageError struct{ Msg string }

func (e UsageError) Error() string { return e.Msg }

// Usage is the error of a wrong invocation.
func Usage(msg string) error { return UsageError{Msg: msg} }

// MachineError is a failure on a registered machine with the exit code to give.
type MachineError struct {
	Msg  string
	Code int
}

func (e MachineError) Error() string { return e.Msg }

// Machine is the error of a machine command that ends with code.
func Machine(msg string, code int) error { return MachineError{Msg: msg, Code: code} }

// Exit turns a command's error into its exit code and message.
func (c *Env) Exit(err error) int {
	var (
		ue UsageError
		me MachineError
		ae *client.APIError
	)

	switch {
	case err == nil:
		return ExitOK
	case errors.As(err, &me):
		fmt.Fprintln(c.Stderr, "agentink-cli:", plaintext.Clean(me.Msg))

		return me.Code
	case errors.As(err, &ue):
		fmt.Fprintf(c.Stderr, "agentink-cli: %s\n\n%s", ue.Msg, UsageText)

		return ExitUsage
	case errors.As(err, &ae) && ae.Refusal != nil:
		return c.Refused(*ae.Refusal)
	case errors.Is(err, client.ErrRequestTimeout):
		fmt.Fprintf(c.Stderr, "agentink-cli: agentinkd did not answer one request within %s (the limit of one request)\n", client.RequestTimeout)

		return ExitUnreachable
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintf(c.Stderr, "agentink-cli: agentinkd did not answer within %s (raise --timeout)\n", c.Timeout)

		return ExitUnreachable
	case errors.Is(err, client.ErrBadID):
		fmt.Fprintln(c.Stderr, "agentink-cli:", err, "(give the id, name or --project)")

		return ExitUsage
	case errors.Is(err, client.ErrUnknownRoute):
		fmt.Fprintln(c.Stderr, "agentink-cli: agentinkd does not know this request: it is older than this agentink-cli; restart agentinkd")

		return ExitUnreachable
	case errors.Is(err, client.ErrUnreachable):
		fmt.Fprintln(c.Stderr, "agentink-cli: agentinkd is not running: start it with 'agentinkd' (then 'agentink-cli status')")

		return ExitUnreachable
	case errors.Is(err, ErrPending):
		return ExitPending
	case errors.Is(err, ErrNotConfirmed):
		return ExitError
	default:
		fmt.Fprintln(c.Stderr, "agentink-cli:", plaintext.Clean(err.Error()))

		return ExitError
	}
}

// Ctx is the context of one command: it ends after --timeout.
func (c *Env) Ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.Timeout)
}

// Print writes v as JSON with --json and the text otherwise.
func (c *Env) Print(v any, text func() string) error {
	if c.JSON {
		enc := json.NewEncoder(c.Stdout)
		enc.SetIndent("", "  ")

		return enc.Encode(v) //nolint:wrapcheck // the writer is the terminal; nothing to add
	}

	fmt.Fprint(c.Stdout, plaintext.Clean(text()))

	return nil
}
