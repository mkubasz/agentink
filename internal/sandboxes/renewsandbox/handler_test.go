package renewsandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/renewsandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

func TestRenewSandbox_MovesExpiryWithinTheLimit(t *testing.T) {
	t.Parallel()

	st := memory.New()

	in, err := conformance.ReadyIntent("sb-00000000000000000000000001", "op-00000000000000000000000001", conformance.Plan(), conformance.T0)
	if err != nil {
		t.Fatal(err)
	}

	created, err := st.CommitIntent(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	s := created.Sandbox
	ids := conformance.IDs()
	now := conformance.T0.Add(time.Hour)
	h := renewsandbox.New(st, func(p string) string { return ids(p + "x") }, func() time.Time { return now })

	res, err := h.Handle(context.Background(), renewsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion, TTL: 3 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}

	if !res.Sandbox.ExpiresAt.Equal(now.Add(3*time.Hour)) || res.Sandbox.Desired != domain.DesiredRunning {
		t.Fatalf("expiresAt %v desired %s", res.Sandbox.ExpiresAt, res.Sandbox.Desired)
	}

	_, err = h.Handle(context.Background(), renewsandbox.Command{SandboxID: s.ID, IfMatch: res.Sandbox.ResourceVersion, TTL: 72 * time.Hour})
	if !errors.Is(err, domain.ErrPolicyDenied) {
		t.Fatalf("above the limit: err = %v", err)
	}
}
