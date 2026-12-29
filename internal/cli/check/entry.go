// Package check is `agentink-cli check` (ADR 0074): it reads a spec's plan,
// runs gate row commands in the local checkout, records results/seen evidence,
// asks for owner waivers, and hands over review rounds.
package check

import "github.com/mkubasz/agentink/internal/cli/clikit"

type cli struct{ *clikit.Env }

// Check is the entry point of `agentink-cli check`.
func Check(c *clikit.Env, args []string) error { return (&cli{c}).check(args) }
