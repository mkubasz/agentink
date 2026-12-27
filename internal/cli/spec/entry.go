// Package spec is the spec, plan, module and spec-sync commands of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package spec

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// Spec runs the `spec` command.
func Spec(c *clikit.Env, args []string) error { return (&cli{c}).spec(args) }

// Plan runs the `plan` command.
func Plan(c *clikit.Env, args []string) error { return (&cli{c}).plan(args) }

// Module runs the `module` command.
func Module(c *clikit.Env, args []string) error { return (&cli{c}).module(args) }
