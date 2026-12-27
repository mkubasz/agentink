// Package mission is the mission and review commands of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package mission

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Mission runs the `mission` command.
func Mission(c *clikit.Env, args []string) error { return (&cli{c}).mission(args) }

// Review runs the `review` command.
func Review(c *clikit.Env, args []string) error { return (&cli{c}).review(args) }
