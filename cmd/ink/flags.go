package main

import (
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// valueTakingFlags lists subcommand flags that consume the following argument,
// so extractGlobalFlags never steals a flag value like `--note --json`.
var valueTakingFlags = map[string]bool{
	keyProject:        true,
	"spec-id":         true,
	"round-id":        true,
	"round":           true,
	"findings":        true,
	"plan-id":         true,
	keyArea:           true,
	"tag":             true,
	"wait":            true,
	subcmdPlan:        true,
	keyColumn:         true,
	keyStatus:         true,
	"note":            true,
	"slug":            true,
	"name":            true,
	"specs-dir":       true,
	keyOrchestrator:   true,
	keyType:           true,
	"profile":         true,
	"model":           true,
	"effort":          true,
	"workflow":        true,
	"stage":           true,
	"prompt":          true,
	"idempotency-key": true,
	"limit":           true,
	"origin":          true,
	"agent":           true,
	"dir":             true,
	"from":            true,
	"ssh":             true,
	"hub":             true,
	"code":            true,
	"for":             true,
	"why":             true,
	"saw":             true,
	"evidence":        true,
}

// extractGlobalFlags pulls --json and --socket from anywhere before `--`,
// respecting value-taking subcommand flags so `ink answer <id> --json`,
// `ink --json answer <id>`, `ink status --json`, and `ink spec log ID -- --json`
// all behave deterministically (ADR 0013).
func extractGlobalFlags(args []string) (globalFlags, []string, error) {
	var (
		g    = globalFlags{timeout: defaultTimeout}
		rest = make([]string, 0, len(args))
	)

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)

			break
		}

		if consumed, ok, err := parseGlobalFlag(args, i, &g); err != nil {
			return globalFlags{}, nil, err
		} else if ok {
			i += consumed

			continue
		}

		rest = append(rest, a)

		if takesNextArg(a) && i+1 < len(args) {
			rest = append(rest, args[i+1])
			i++
		}
	}

	return g, rest, nil
}

// globalFlags are the flags every command takes.
type globalFlags struct {
	socket  string
	asJSON  bool
	timeout time.Duration
	// timeoutGiven says that --timeout was among the arguments.
	timeoutGiven bool
}

// defaultTimeout bounds one command's calls to inkd unless --timeout says.
const defaultTimeout = 30 * time.Second

func parseGlobalFlag(args []string, i int, g *globalFlags) (int, bool, error) {
	a := args[i]

	if consumed, ok, err := parseTimeoutFlag(args, i, &g.timeout); ok || err != nil {
		g.timeoutGiven = ok

		return consumed, ok, err
	}

	socket, asJSON := &g.socket, &g.asJSON

	if a == "--json" || a == "-json" {
		*asJSON = true

		return 0, true, nil
	}

	if v, ok := cutFlagValue(a, "json"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return 0, false, fmt.Errorf("invalid --json value %q", v)
		}

		*asJSON = b

		return 0, true, nil
	}

	if a == "--socket" || a == "-socket" {
		if i+1 >= len(args) {
			return 0, false, fmt.Errorf("flag %s requires a value", a)
		}

		*socket = args[i+1]

		return 1, true, nil
	}

	if v, ok := cutFlagValue(a, "socket"); ok {
		*socket = v

		return 0, true, nil
	}

	return 0, false, nil
}

func takesNextArg(a string) bool {
	name, hasEq := flagName(a)

	return name != "" && !hasEq && valueTakingFlags[name]
}

func cutFlagValue(arg, name string) (string, bool) {
	if v, ok := strings.CutPrefix(arg, "--"+name+"="); ok {
		return v, true
	}

	if v, ok := strings.CutPrefix(arg, "-"+name+"="); ok {
		return v, true
	}

	return "", false
}

func flagName(arg string) (string, bool) {
	if !strings.HasPrefix(arg, "-") || arg == "-" || arg == "--" {
		return "", false
	}

	s := strings.TrimPrefix(arg, "--")
	if s == arg {
		s = strings.TrimPrefix(arg, "-")
	}

	if name, _, ok := strings.Cut(s, "="); ok {
		return name, true
	}

	return s, false
}

// parseInterspersed parses fs over args, allowing flags before and after the
// positional arguments while respecting `--` as end-of-flags.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string

	for len(args) > 0 {
		if args[0] == "--" {
			positional = append(positional, args[1:]...)

			return positional, nil
		}

		if err := fs.Parse(args); err != nil {
			return nil, err //nolint:wrapcheck // the caller turns it into a usage error
		}

		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}

		// If fs.Parse stopped because of "--", every remaining arg is positional.
		consumed := len(args) - len(rest)
		if consumed > 0 && args[consumed-1] == "--" {
			positional = append(positional, rest...)

			return positional, nil
		}

		positional = append(positional, rest[0])
		args = rest[1:]
	}

	return positional, nil
}

// parseTimeoutFlag reads --timeout D (a Go duration above zero).
func parseTimeoutFlag(args []string, i int, timeout *time.Duration) (int, bool, error) {
	a, consumed := args[i], 0

	v, ok := cutFlagValue(a, "timeout")
	if !ok && (a == "--timeout" || a == "-timeout") {
		if i+1 >= len(args) {
			return 0, false, fmt.Errorf("flag %s requires a value", a)
		}

		v, ok, consumed = args[i+1], true, 1
	}

	if !ok {
		return 0, false, nil
	}

	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, false, fmt.Errorf("invalid --timeout value %q (a duration such as 3s)", v)
	}

	*timeout = d

	return consumed, true, nil
}
