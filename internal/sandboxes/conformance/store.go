package conformance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// NewStore returns a fresh, empty adapter for one scenario.
type NewStore func(t *testing.T) domain.Store

// RunStateStore runs the store scenarios of ADR 0037 against an adapter. The
// SQLite and etcd adapters of phase 6 must pass the same suite.
func RunStateStore(t *testing.T, newStore NewStore) {
	t.Helper()

	scenarios := map[string]func(*testing.T, domain.Store){
		"identical creates give one sandbox, one operation, one reservation": storeIdenticalCreates,
		"a reused key with another request is refused":                       storeIdempotencyMismatch,
		"a second create with the same id is refused":                        storeDuplicateID,
		"a change against an old version is refused":                         storeVersionConflict,
		"the active limit is checked in the same write":                      storeQuota,
		"an interrupted intent is pending at the next start":                 storeInterruptAfterIntent,
		"a lost notification is found by the scan":                           storeLostNotification,
		"one claim at a time, and an old lease is fenced":                    storeClaimFencing,
		"an observation for a replaced intent is refused":                    storeStaleGeneration,
		"an observation for an older epoch is refused":                       storeStaleEpoch,
		"the reservation is released only by a confirmed removal":            storeRemoval,
		"the outbox keeps order and acknowledges":                            storeOutbox,
	}

	for name, run := range scenarios {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t, newStore(t))
		})
	}
}

func mustCreate(t *testing.T, st domain.Store, id, op, key string) domain.CommitResult {
	t.Helper()

	in, err := CreateIntent(id, op, key, Plan(), T0)
	if err != nil {
		t.Fatal(err)
	}

	res, err := st.CommitIntent(context.Background(), in)
	if err != nil {
		t.Fatalf("CommitIntent: %v", err)
	}

	return res
}

func storeIdenticalCreates(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	sb, op := ids("sb"), ids("op")

	first := mustCreate(t, st, sb, op, "key-1")
	if first.Replayed || first.Sandbox.ResourceVersion == 0 || first.Operation.ID != op {
		t.Fatalf("first = %+v", first)
	}

	in, _ := CreateIntent(ids("sb"), ids("op"), "key-1", Plan(), T0) // a retry gets new ids from the API

	second, err := st.CommitIntent(ctx, in)
	if err != nil || !second.Replayed || second.Sandbox.ID != sb || second.Operation.ID != op {
		t.Fatalf("second = %+v, err %v", second, err)
	}

	items, _, _ := st.List(ctx, domain.ListQuery{})
	active, _ := st.ActiveOn(ctx, FakeTarget)

	if len(items) != 1 || active != 1 {
		t.Fatalf("sandboxes %d, reservations %d", len(items), active)
	}

	if _, fp, found, _ := st.FindIdempotent(ctx, "POST /v1/sandboxes", "key-1"); !found || fp == "" {
		t.Fatal("FindIdempotent lost the key")
	}
}

func storeIdempotencyMismatch(t *testing.T, st domain.Store) {
	t.Helper()

	ids := IDs()
	mustCreate(t, st, ids("sb"), ids("op"), "key-1")

	in, _ := CreateIntent(ids("sb"), ids("op"), "key-1", Plan(), T0)
	in.Idempotency.Fingerprint = domain.Digest("another body")

	if _, err := st.CommitIntent(context.Background(), in); !errors.Is(err, domain.ErrIdempotencyMismatch) {
		t.Fatalf("err = %v", err)
	}
}

func storeDuplicateID(t *testing.T, st domain.Store) {
	t.Helper()

	ids := IDs()
	sb := ids("sb")
	mustCreate(t, st, sb, ids("op"), "key-1")

	in, _ := CreateIntent(sb, ids("op"), "key-2", Plan(), T0)
	if _, err := st.CommitIntent(context.Background(), in); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("err = %v", err)
	}
}

func storeVersionConflict(t *testing.T, st domain.Store) {
	t.Helper()

	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")

	in, _ := DeleteIntent(res.Sandbox, ids("op"), T0)
	in.ExpectedVersion = res.Sandbox.ResourceVersion + 7

	if _, err := st.CommitIntent(context.Background(), in); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("err = %v", err)
	}
}

func storeQuota(t *testing.T, st domain.Store) {
	t.Helper()

	ids := IDs()
	mustCreate(t, st, ids("sb"), ids("op"), "")

	in, _ := CreateIntent(ids("sb"), ids("op"), "", Plan(), T0)
	in.MaxActive = 1

	if _, err := st.CommitIntent(context.Background(), in); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func storeInterruptAfterIntent(t *testing.T, st domain.Store) {
	t.Helper()

	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")

	// No controller ran: the next start finds the work, and nothing else.
	pending, err := st.ListPending(context.Background())
	if err != nil || len(pending) != 1 || pending[0].ID != res.Sandbox.ID {
		t.Fatalf("pending = %v, err %v", pending, err)
	}

	if pending[0].Binding.AllocationKey != domain.AllocationKeyFor(res.Sandbox.ID) {
		t.Fatalf("binding lost: %+v", pending[0].Binding)
	}
}

func storeLostNotification(t *testing.T, st domain.Store) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_ = st.ObserveChanges(ctx) // subscribed, never read: notices are dropped, commits never block

	ids := IDs()

	done := make(chan error, 1)

	go func() {
		for range 100 {
			in, err := CreateIntent(ids("sb"), ids("op"), "", Plan(), T0)
			if err == nil {
				_, err = st.CommitIntent(ctx, in)
			}

			if err != nil {
				done <- err

				return
			}
		}

		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a commit blocked on an unread notification")
	}

	pending, err := st.ListPending(ctx)
	if err != nil || len(pending) != 100 {
		t.Fatalf("pending %d, err %v", len(pending), err)
	}
}

func claim(t *testing.T, st domain.Store, id, holder string, now time.Time) domain.Claim {
	t.Helper()

	c, err := st.ClaimWork(context.Background(), id, holder, now.Add(time.Minute), now)
	if err != nil {
		t.Fatalf("ClaimWork(%s): %v", holder, err)
	}

	return c
}

// provisioning is the update a controller writes when it starts the create step.
func provisioning(t *testing.T, c domain.Claim) domain.Update {
	t.Helper()

	d, err := domain.DecideStep(c.Sandbox, domain.StepCreate, nil, T0)
	if err != nil {
		t.Fatal(err)
	}

	s, events := domain.Evolve(c.Sandbox, d.Events)

	return domain.Update{Sandbox: s, Events: events}
}

func storeClaimFencing(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")

	a := claim(t, st, res.Sandbox.ID, "controller-a", T0)

	if _, err := st.ClaimWork(ctx, res.Sandbox.ID, "controller-b", T0.Add(time.Minute), T0.Add(time.Second)); !errors.Is(err, domain.ErrClaimHeld) {
		t.Fatalf("second claim while held: err = %v", err)
	}

	b := claim(t, st, res.Sandbox.ID, "controller-b", T0.Add(2*time.Minute))
	if b.Lease <= a.Lease {
		t.Fatalf("lease did not grow: %d -> %d", a.Lease, b.Lease)
	}

	if _, err := st.CommitObservation(ctx, a, provisioning(t, a)); !errors.Is(err, domain.ErrStaleClaim) {
		t.Fatalf("write under the old lease: err = %v", err)
	}

	if _, err := st.CommitObservation(ctx, b, provisioning(t, b)); err != nil {
		t.Fatalf("write under the current lease: %v", err)
	}
}

func storeStaleGeneration(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")
	c := claim(t, st, res.Sandbox.ID, "controller-a", T0)

	del, _ := DeleteIntent(res.Sandbox, ids("op"), T0) // the owner deletes meanwhile
	if _, err := st.CommitIntent(ctx, del); err != nil {
		t.Fatal(err)
	}

	if _, err := st.CommitObservation(ctx, c, provisioning(t, c)); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("err = %v", err)
	}
}

func storeStaleEpoch(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")
	c := claim(t, st, res.Sandbox.ID, "controller-a", T0)

	old := c.Sandbox // epoch 0

	c, err := st.CommitObservation(ctx, c, provisioning(t, c)) // epoch 1
	if err != nil {
		t.Fatal(err)
	}

	late := domain.Update{Sandbox: old}
	late.Sandbox.ResourceVersion = c.Sandbox.ResourceVersion

	if _, err := st.CommitObservation(ctx, c, late); !errors.Is(err, domain.ErrStaleEpoch) {
		t.Fatalf("err = %v", err)
	}
}

func storeRemoval(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")

	del, _ := DeleteIntent(res.Sandbox, ids("op"), T0)
	if _, err := st.CommitIntent(ctx, del); err != nil {
		t.Fatal(err)
	}

	c := claim(t, st, res.Sandbox.ID, "controller-a", T0)

	if _, err := st.ConfirmRemoval(ctx, c, domain.Update{Sandbox: c.Sandbox}); !errors.Is(err, domain.ErrRemovalUnconfirmed) {
		t.Fatalf("removal without absence: err = %v", err)
	}

	absent := domain.Observation{Outcome: domain.OutcomeAbsent, Generation: c.Sandbox.Generation, ObservedAt: T0}

	d, err := domain.DecideRemoval(c.Sandbox, absent, nil)
	if err != nil {
		t.Fatal(err)
	}

	s, events := domain.Evolve(c.Sandbox, d.Events)

	if _, err := st.ConfirmRemoval(ctx, c, domain.Update{Sandbox: s, Events: events}); err != nil {
		t.Fatal(err)
	}

	active, _ := st.ActiveOn(ctx, FakeTarget)
	got, _ := st.Get(ctx, res.Sandbox.ID)
	pending, _ := st.ListPending(ctx)

	if active != 0 || got.Status.Phase != domain.PhaseDeleted || len(pending) != 0 {
		t.Fatalf("after removal: active %d phase %s pending %d", active, got.Status.Phase, len(pending))
	}
}

func storeOutbox(t *testing.T, st domain.Store) {
	t.Helper()

	ctx := context.Background()
	ids := IDs()
	res := mustCreate(t, st, ids("sb"), ids("op"), "")

	del, _ := DeleteIntent(res.Sandbox, ids("op"), T0)
	if _, err := st.CommitIntent(ctx, del); err != nil {
		t.Fatal(err)
	}

	recs, err := st.ReadOutbox(ctx, 0, 100)
	if err != nil || len(recs) < 2 {
		t.Fatalf("outbox %d, err %v", len(recs), err)
	}

	for i := 1; i < len(recs); i++ {
		if recs[i].Seq <= recs[i-1].Seq || recs[i].Event.Sequence <= recs[i-1].Event.Sequence {
			t.Fatalf("out of order at %d: %+v", i, recs)
		}
	}

	if err := st.AckOutbox(ctx, recs[0].Seq); err != nil {
		t.Fatal(err)
	}

	rest, _ := st.ReadOutbox(ctx, 0, 100)
	if len(rest) != len(recs)-1 || rest[0].Seq != recs[1].Seq {
		t.Fatalf("after ack: %d records, first %d", len(rest), rest[0].Seq)
	}
}
