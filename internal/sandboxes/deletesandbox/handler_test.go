package deletesandbox_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/deletesandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

func TestDeleteSandbox_KeepsTheReservationUntilConfirmed(t *testing.T) {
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

	ids := conformance.IDs()
	h := deletesandbox.New(st, func(p string) string { return ids(p + "x") }, func() time.Time { return conformance.T0 })

	res, err := h.Handle(context.Background(), deletesandbox.Command{SandboxID: created.Sandbox.ID, IfMatch: created.Sandbox.ResourceVersion})
	if err != nil {
		t.Fatal(err)
	}

	if res.Sandbox.Desired != domain.DesiredDeleted || res.Operation.Action != domain.ActionDelete || !res.Sandbox.Reservation.Held {
		t.Fatalf("after delete: desired %s op %s held %v", res.Sandbox.Desired, res.Operation.Action, res.Sandbox.Reservation.Held)
	}

	again, err := h.Handle(context.Background(), deletesandbox.Command{SandboxID: res.Sandbox.ID, IfMatch: res.Sandbox.ResourceVersion})
	if err != nil || again.Sandbox.ResourceVersion != res.Sandbox.ResourceVersion || again.Operation.ID != res.Operation.ID {
		t.Fatalf("second delete is not a safe retry: %+v, err %v", again, err)
	}

	if active, _ := st.ActiveOn(context.Background(), conformance.FakeTarget); active != 1 {
		t.Fatalf("active = %d", active)
	}
}
