// Package workspace is the project, village, device and graph/report commands of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package workspace

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Project runs the `project` command.
func Project(c *clikit.Env, args []string) error { return (&cli{c}).project(args) }

// Village runs the `village` command.
func Village(c *clikit.Env, args []string) error { return (&cli{c}).village(args) }

// Device runs the `device` command.
func Device(c *clikit.Env, args []string) error { return (&cli{c}).device(args) }

// Graph runs the `graph` command.
func Graph(c *clikit.Env, args []string) error { return (&cli{c}).graph(args) }

// Report runs the `report` command.
func Report(c *clikit.Env, args []string) error { return (&cli{c}).report(args) }
