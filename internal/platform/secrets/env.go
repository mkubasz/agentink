package secrets

import (
	"context"
	"fmt"
	"os"
)

// EnvResolver serves secret:env:<NAME> from the process environment.
type EnvResolver struct {
	// Lookup is os.LookupEnv unless a test sets it.
	Lookup func(string) (string, bool)
}

// Resolve implements Resolver.
func (e EnvResolver) Resolve(_ context.Context, ref string) (*Secret, error) {
	scheme, name, err := ParseRef(ref)
	if err != nil || scheme != SchemeEnv {
		return nil, fmt.Errorf("%w: %s", ErrBadRef, ref)
	}

	look := e.Lookup
	if look == nil {
		look = os.LookupEnv
	}

	v, ok := look(name)
	if !ok || v == "" {
		return nil, fmt.Errorf("%w: %s: the environment variable is not set", ErrUnavailable, ref)
	}

	return NewSecret([]byte(v)), nil
}
