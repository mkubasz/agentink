package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// ErrTampered says a stored object differs from what the manifest recorded (a changed byte, a
// truncation or a missing object). A set that is tampered with is never staged.
var ErrTampered = errors.New("backups: set does not match its manifest")

// VerifyStored reads each of parts from t and compares the stored size and sha256 with the
// manifest. It does not decrypt. Every difference is reported, wrapped in ErrTampered.
func VerifyStored(ctx context.Context, t Target, id SetID, parts []Part) error {
	var errs []error

	for _, p := range parts {
		if err := verifyOne(ctx, t, id, p); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func verifyOne(ctx context.Context, t Target, id SetID, p Part) error {
	rc, err := t.Get(ctx, ObjectKey(id, p))
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrTampered, p.Path, err)
	}

	defer func() { _ = rc.Close() }()

	h := sha256.New()

	n, err := io.Copy(h, rc)
	if err != nil {
		return fmt.Errorf("%w: %s: read: %w", ErrTampered, p.Path, err)
	}

	if n != p.Size {
		return fmt.Errorf("%w: %s: %d bytes stored, manifest says %d", ErrTampered, p.Path, n, p.Size)
	}

	if hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return fmt.Errorf("%w: %s: checksum differs", ErrTampered, p.Path)
	}

	return nil
}
