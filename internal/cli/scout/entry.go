// Package scout is the Scout expedition commands of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package scout

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Scout runs the `scout` command.
func Scout(c *clikit.Env, args []string) error { return (&cli{c}).scout(args) }
