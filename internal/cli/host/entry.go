// Package host is the registered-machine commands (`agentink-cli host ...`) and the daemon they run of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package host

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Host runs the `host` command.
func Host(c *clikit.Env, args []string) error { return (&cli{c}).host(args) }
