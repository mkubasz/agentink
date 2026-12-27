package cli

import "io"

// run is agentink-cli with the version the tests expect.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, cwd string) int {
	return Run(args, stdin, stdout, stderr, getenv, cwd, "dev")
}
