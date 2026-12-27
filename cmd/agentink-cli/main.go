// Command agentink-cli is the CLI for agents and the owner: ask a question, read the
// inbox, check the daemon. It talks to agentinkd over its Unix socket and knows
// nothing of pages, devices or the worker (ADR 0007). The commands live in
// internal/cli.
package main

import (
	"os"

	"github.com/mkubasz/agentink/internal/cli"
)

// Version is stamped by the justfile's ldflags.
var Version = "dev"

func main() {
	cwd, _ := os.Getwd()
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, cwd, Version))
}
