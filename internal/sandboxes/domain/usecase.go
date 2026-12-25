package domain

import (
	"context"
	"errors"
	"fmt"
)

// The three helpers below are the only functions of this package that call a
// port. They hold no lifecycle rule (those are Decide*); they keep the slices
// that change an existing sandbox short and identical in their I/O order:
// replay first, then the version check, then decide, then one commit.

// Replay returns the stored result when the idempotency key was already used
// for the same request, and ErrIdempotencyMismatch for another request.
func Replay(ctx context.Context, r SandboxReader, idem IdempotencyRecord) (CommitResult, bool, error) {
	if idem.Key == "" {
		return CommitResult{}, false, nil
	}

	prev, fp, found, err := r.FindIdempotent(ctx, idem.Scope, idem.Key)

	switch {
	case err != nil:
		return CommitResult{}, false, fmt.Errorf("idempotency: %w", err)
	case !found:
		return CommitResult{}, false, nil
	case fp != idem.Fingerprint:
		return CommitResult{}, false, ErrIdempotencyMismatch
	}

	prev.Replayed = true

	return prev, true, nil
}

// LoadForChange reads the sandbox, checks If-Match against its
// resourceVersion and returns its last operation (nil when unknown).
func LoadForChange(ctx context.Context, r SandboxReader, id string, ifMatch uint64) (Sandbox, *Operation, error) {
	if ifMatch == 0 {
		return Sandbox{}, nil, ErrPreconditionRequired
	}

	s, err := r.Get(ctx, id)
	if err != nil {
		return Sandbox{}, nil, fmt.Errorf("load %s: %w", id, err)
	}

	if s.ResourceVersion != ifMatch {
		return Sandbox{}, nil, fmt.Errorf("%w: have %d, If-Match %d", ErrVersionConflict, s.ResourceVersion, ifMatch)
	}

	if s.Status.LastOperationID == "" {
		return s, nil, nil
	}

	op, err := r.GetOperation(ctx, s.Status.LastOperationID)
	if errors.Is(err, ErrNotFound) {
		return s, nil, nil
	}

	if err != nil {
		return Sandbox{}, nil, fmt.Errorf("load operation: %w", err)
	}

	return s, &op, nil
}

// CommitChange commits a decided change of s. A safe retry (empty decision)
// commits nothing and answers with the sandbox as it is and its last operation.
func CommitChange(ctx context.Context, st StateStore, s Sandbox, prev *Operation, d Decision, opID string, idem IdempotencyRecord) (CommitResult, error) {
	if d.NoOp() {
		res := CommitResult{Sandbox: s}
		if prev != nil {
			res.Operation = *prev
		}

		return res, nil
	}

	next, events := Evolve(s, d.Events)

	res, err := st.CommitIntent(ctx, Intent{
		Sandbox: next, ExpectedVersion: s.ResourceVersion, OperationID: opID,
		Operations: d.Operations, Events: events, Idempotency: idem,
	})
	if err != nil {
		return CommitResult{}, fmt.Errorf("commit: %w", err)
	}

	return res, nil
}
