// Package secrets resolves secret references of the form "secret:<scheme>:<name>" at the moment of
// use (ADR 0051). A reference is safe to store and print; the value it names is held in a Secret
// that prints as "[secret]" in every format, is never marshaled, and can be zeroed after use.
// Nothing in this package logs a value or puts one in an error.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
)

// Errors every adapter wraps.
var (
	// ErrBadRef says a string is not a secret reference.
	ErrBadRef = errors.New("secrets: not a secret reference")
	// ErrUnknownScheme says a reference names a scheme no adapter serves.
	ErrUnknownScheme = errors.New("secrets: no resolver for the scheme")
	// ErrUnavailable says the source of the secret is missing, locked or unreachable. The error
	// names the reference and the reason in words, never a value.
	ErrUnavailable = errors.New("secrets: secret unavailable")
)

// Reference schemes.
const (
	SchemeEnv  = "env"
	SchemeFile = "file"
	SchemePM   = "pm"
)

var refPattern = regexp.MustCompile(`^secret:(env|file|pm):(\S+)$`)

// ParseRef splits a reference into scheme and name.
func ParseRef(ref string) (scheme, name string, err error) {
	m := refPattern.FindStringSubmatch(ref)
	if m == nil {
		return "", "", fmt.Errorf("%w: want secret:env|file|pm:<name>", ErrBadRef)
	}

	return m[1], m[2], nil
}

// Secret holds a resolved value. It has no String method that shows the value, it refuses to be
// marshaled as JSON or text, and Zero overwrites its bytes.
type Secret struct{ b []byte }

// NewSecret wraps value; the Secret owns the slice and Zero overwrites it.
func NewSecret(value []byte) *Secret { return &Secret{b: value} }

const redacted = "[secret]"

// String shows nothing of the value.
func (s *Secret) String() string { return redacted }

// GoString shows nothing of the value, for %#v.
func (s *Secret) GoString() string { return redacted }

// Format shows nothing of the value, for every fmt verb.
func (s *Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// LogValue keeps the value out of slog output.
func (s *Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalJSON refuses: a secret never reaches a JSON document.
func (s *Secret) MarshalJSON() ([]byte, error) {
	return nil, errors.New("secrets: a Secret is never marshaled")
}

// MarshalText refuses, so YAML and other text encoders cannot write a value either.
func (s *Secret) MarshalText() ([]byte, error) {
	return nil, errors.New("secrets: a Secret is never marshaled")
}

// Bytes is the value. The caller uses it and calls Zero; it must not retain or copy it into logs.
func (s *Secret) Bytes() []byte {
	if s == nil {
		return nil
	}

	return s.b
}

// Len is the number of bytes of the value.
func (s *Secret) Len() int {
	if s == nil {
		return 0
	}

	return len(s.b)
}

// Zero overwrites the value.
func (s *Secret) Zero() {
	if s == nil {
		return
	}

	clear(s.b)
	s.b = nil
}

// Resolver turns a reference into a value at the moment of use.
type Resolver interface {
	Resolve(ctx context.Context, ref string) (*Secret, error)
}

// Mux sends a reference to the adapter of its scheme.
type Mux map[string]Resolver

// Resolve implements Resolver.
func (m Mux) Resolve(ctx context.Context, ref string) (*Secret, error) {
	scheme, _, err := ParseRef(ref)
	if err != nil {
		return nil, err
	}

	r, ok := m[scheme]
	if !ok || r == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownScheme, scheme)
	}

	return r.Resolve(ctx, ref)
}
