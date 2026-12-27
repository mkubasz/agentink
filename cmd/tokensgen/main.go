// Command tokensgen renders the design tokens of desktop/ui (00-tokens.css) as Kotlin and Swift
// constants for the native clients (INK-64, ADR 0062). Run it through `just tokens`.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/platform/designtokens"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tokensgen:", err)
		os.Exit(1)
	}
}

type outputs []string

func (o *outputs) String() string     { return fmt.Sprint([]string(*o)) }
func (o *outputs) Set(v string) error { *o = append(*o, v); return nil }

func run(args []string) error {
	fs := flag.NewFlagSet("tokensgen", flag.ContinueOnError)
	css := fs.String("css", "desktop/ui/assets/styles/00-tokens.css", "design source")

	var kotlin, swift outputs

	fs.Var(&kotlin, "kotlin", "write AgentInkTokens.kt to this path (repeatable)")
	fs.Var(&swift, "swift", "write AgentInkTokens.swift to this path (repeatable)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	raw, err := os.ReadFile(*css)
	if err != nil {
		return err
	}

	toks := designtokens.Parse(string(raw))
	if len(toks) == 0 {
		return fmt.Errorf("no colour tokens found in %s", *css)
	}

	for _, w := range []struct {
		paths outputs
		text  string
	}{{kotlin, designtokens.Kotlin(toks)}, {swift, designtokens.Swift(toks)}} {
		for _, p := range w.paths {
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return err
			}

			if err := os.WriteFile(p, []byte(w.text), 0o600); err != nil {
				return err
			}
		}
	}

	return nil
}
