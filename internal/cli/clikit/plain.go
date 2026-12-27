package clikit

import (
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// Linef formats a line of agentink-cli's own. Whoever wrote a text in it, it stays inside
// that line and the terminal obeys nothing in it.
func Linef(format string, args ...any) string {
	for i, arg := range args {
		if s, ok := arg.(string); ok {
			args[i] = plaintext.Line(s)
		}
	}

	return fmt.Sprintf(format, args...)
}

// WriteLinef writes Linef to b.
func WriteLinef(b *strings.Builder, format string, args ...any) {
	b.WriteString(Linef(format, args...))
}
