// Package tunnel publishes the tablet gateway through a program of the owner's choice (INK-75, ADR
// 0079). Which one, and how, is a definition the owner writes: Load reads it, Run keeps the program in
// the foreground. A new vendor needs a file and no code.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Errors a caller can tell apart.
var (
	ErrNoDefinition = errors.New("tunnel: no such definition")
	ErrDefinition   = errors.New("tunnel: wrong definition")
	ErrNotInstalled = errors.New("tunnel: program not found")
	ErrNotReady     = errors.New("tunnel: the program is not ready")
	ErrEnded        = errors.New("tunnel: the program ended by itself")
)

// stopGrace is how long the program may take to end after the interrupt before it is killed.
var stopGrace = 10 * time.Second

// Endpoint is a definition with everything worked out.
type Endpoint struct {
	// Host is the public host name, and Address the same with its port when that is not 443: the panel
	// is at https://<Address>/.
	Host, Address string
	// RequireHeader is the header without which the gateway refuses a request.
	RequireHeader string
	// Notice is the owner's note from the definition, and File the definition itself.
	Notice, File string
	// Program and Args run the tunnel in the foreground.
	Program string
	Args    []string
}

// Run runs the endpoint's program until ctx ends, which is not an error; a program that ends
// before that is. Its output goes to out.
func Run(ctx context.Context, e Endpoint, out io.Writer) error {
	cmd := exec.CommandContext(ctx, e.Program, e.Args...) //nolint:gosec // the owner's own definition, without a shell
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = stopGrace

	err := cmd.Run()

	if ctx.Err() != nil {
		return nil //nolint:nilerr // the interrupt Run itself sent is why the program ended
	}

	if err != nil {
		return withNote(fmt.Errorf("%w: %s: %w", ErrEnded, e.Program, err), e.Notice)
	}

	return withNote(fmt.Errorf("%w: %s", ErrEnded, e.Program), e.Notice)
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// cleanHost returns a DNS name in lower case, without a trailing dot, or "".
func cleanHost(raw string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if !hostName.MatchString(h) {
		return ""
	}

	return h
}
