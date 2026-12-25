package suspendsandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
	"github.com/mkubasz/agentink/internal/sandboxes/suspendsandbox"
)

func readySandbox(t *testing.T, caps ...domain.Capability) (*memory.Store, domain.Sandbox) {
	t.Helper()

	st := memory.New()

	in, err := conformance.ReadyIntent("sb-00000000000000000000000001", "op-00000000000000000000000001", conformance.Plan(caps...), conformance.T0)
	if err != nil {
		t.Fatal(err)
	}

	res, err := st.CommitIntent(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	return st, res.Sandbox
}

func handler(st *memory.Store) *suspendsandbox.Handler {
	ids := conformance.IDs()

	return suspendsandbox.New(st, func(p string) string { return ids(p + "x") }, func() time.Time { return conformance.T0 })
}

func TestSuspendSandbox_SuspendIsAccepted(t *testing.T) {
	t.Parallel()

	st, s := readySandbox(t, domain.CapMemorySuspendResume)

	res, err := handler(st).Handle(context.Background(), suspendsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion})
	if err != nil {
		t.Fatal(err)
	}

	if res.Sandbox.Desired != domain.DesiredSuspended {
		t.Fatalf("desired = %s", res.Sandbox.Desired)
	}

	if res.Sandbox.Generation != s.Generation+1 || res.Operation.State != domain.OpQueued {
		t.Fatalf("generation %d, operation %+v", res.Sandbox.Generation, res.Operation)
	}
}

func TestSuspendSandbox_NeedsTheExtension(t *testing.T) {
	t.Parallel()

	st, s := readySandbox(t)

	_, err := handler(st).Handle(context.Background(), suspendsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion})
	if !errors.Is(err, domain.ErrUnsupportedCapability) {
		t.Fatalf("err = %v", err)
	}
}
