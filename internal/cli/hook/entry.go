// Package hook is the agent hook adapter (`agentink-cli hook <agent>`) and `hook install` of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package hook

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Command runs the `hook` command.
func Command(c *clikit.Env, args []string) error { return (&cli{c}).hookCmd(args) }
