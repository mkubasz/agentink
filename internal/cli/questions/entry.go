// Package questions is the commands that move a question: ask, answer, inbox, withdraw of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package questions

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Ask runs the `ask` command.
func Ask(c *clikit.Env, args []string) error { return (&cli{c}).ask(args) }

// Answer runs the `answer` command.
func Answer(c *clikit.Env, args []string) error { return (&cli{c}).answer(args) }

// Inbox runs the `inbox` command.
func Inbox(c *clikit.Env, args []string) error { return (&cli{c}).inbox(args) }

// Withdraw runs the `withdraw` command.
func Withdraw(c *clikit.Env, args []string) error { return (&cli{c}).withdraw(args) }
