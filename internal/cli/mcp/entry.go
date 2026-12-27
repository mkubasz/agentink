// Package mcp is the MCP stdio server (`agentink-cli mcp`) of agentink-cli (docs/architecture/modular-hub.md, "CLI split").
package mcp

import "github.com/mkubasz/agentink/internal/cli/clikit"

// cli is one command run: the shared environment and the methods of this package.
type cli struct{ *clikit.Env }

// MCP runs the `mcp` command.
func MCP(c *clikit.Env, args []string) error { return (&cli{c}).mcp(args) }
