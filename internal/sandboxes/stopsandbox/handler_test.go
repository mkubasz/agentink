package stopsandbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
	"github.com/mkubasz/agentink/internal/sandboxes/stopsandbox"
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

func handler(st *memory.Store) *stopsandbox.Handler {
	ids := conformance.IDs()

	return stopsandbox.New(st, func(p string) string { return ids(p + "x") }, func() time.Time { return conformance.T0 })
}

func TestStopSandbox_WithoutPowerExtensionIs422AndStaysActive(t *testing.T) {
	t.Parallel()

	st, s := readySandbox(t)

	_, err := handler(st).Handle(context.Background(), stopsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion})
	if !errors.Is(err, domain.ErrUnsupportedCapability) || domain.StatusOf(err) != 422 {
		t.Fatalf("err = %v", err)
	}

	after, _ := st.Get(context.Background(), s.ID)
	if after.Desired != domain.DesiredRunning || after.Status.Phase != domain.PhaseReady || after.ResourceVersion != s.ResourceVersion {
		t.Fatalf("sandbox changed: %+v", after.Status)
	}
}

func TestStopSandbox_AcceptsOnceAndReplays(t *testing.T) {
	t.Parallel()

	st, s := readySandbox(t, domain.CapPowerStopStart)
	h := handler(st)
	cmd := stopsandbox.Command{SandboxID: s.ID, IfMatch: s.ResourceVersion, IdempotencyKey: "stop-1"}

	first, err := h.Handle(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}

	if first.Sandbox.Desired != domain.DesiredStopped || first.Sandbox.Generation != 2 || first.Operation.Action != domain.ActionStop {
		t.Fatalf("first = %+v / %+v", first.Sandbox.Desired, first.Operation)
	}

	again, err := h.Handle(context.Background(), cmd) // If-Match is old now, but the key replays first
	if err != nil || !again.Replayed || again.Operation.ID != first.Operation.ID {
		t.Fatalf("replay = %+v, err %v", again, err)
	}
}

func TestStopSandbox_Preconditions(t *testing.T) {
	t.Parallel()

	st, s := readySandbox(t, domain.CapPowerStopStart)
	h := handler(st)

	if _, err := h.Handle(context.Background(), stopsandbox.Command{SandboxID: s.ID}); !errors.Is(err, domain.ErrPreconditionRequired) {
		t.Fatalf("no If-Match: err = %v", err)
	}

	if _, err := h.Handle(context.Background(), stopsandbox.Command{SandboxID: s.ID, IfMatch: 99}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("old If-Match: err = %v", err)
	}

	if _, err := h.Handle(context.Background(), stopsandbox.Command{SandboxID: "sb-missing", IfMatch: 1}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
}
