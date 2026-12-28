// Package instance is the instance commands of agentink-cli: `instance migrate` (INK-69, slice M4).
package instance

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Instance runs the `instance` command.
func Instance(c *clikit.Env, args []string) error { return (&cli{c}).instance(args) }
