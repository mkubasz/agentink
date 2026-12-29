package secrets

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// maxSecretBytes bounds a secret read from a file or a command.
const maxSecretBytes = 1 << 20

// FileResolver serves secret:file:<absolute path>: the file must be a regular file that only its
// owner can read (mode 0600 or tighter), and one trailing newline is dropped.
type FileResolver struct{}

// Resolve implements Resolver.
func (FileResolver) Resolve(_ context.Context, ref string) (*Secret, error) {
	scheme, name, err := ParseRef(ref)
	if err != nil || scheme != SchemeFile {
		return nil, fmt.Errorf("%w: %s", ErrBadRef, ref)
	}

	if !filepath.IsAbs(name) {
		return nil, fmt.Errorf("%w: %s: the path must be absolute", ErrUnavailable, ref)
	}

	f, err := os.Open(name) //nolint:gosec // the path is the owner's own reference
	if err != nil {
		return nil, fmt.Errorf("%w: %s: cannot open the file", ErrUnavailable, ref)
	}

	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s: not a regular file", ErrUnavailable, ref)
	}

	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: %s: the file is readable by others, chmod 600 it", ErrUnavailable, ref)
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxSecretBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: cannot read the file", ErrUnavailable, ref)
	}

	raw = bytes.TrimSuffix(raw, []byte("\n"))
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: %s: the file is empty", ErrUnavailable, ref)
	}

	return NewSecret(raw), nil
}
