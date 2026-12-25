// Package memory is the in-memory sandbox state store: one mutex, maps, and a
// slice as the outbox. It is the reference behaviour for the SQLite and etcd
// adapters of INK-50 phase 6 and backs every test; it keeps nothing across a
// restart of the process, so it is never the hub's store.
package memory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// notifyBuffer is how many change notices one subscriber may lag behind
// before notices are dropped (ListPending catches up).
const notifyBuffer = 16

type record struct {
	sandbox domain.Sandbox
	holder  string
	lease   uint64
	until   time.Time
}

type idempotent struct {
	fingerprint string
	result      domain.CommitResult
}

// Store implements domain.Store in memory. It is safe for concurrent use.
type Store struct {
	mu        sync.Mutex
	sandboxes map[string]*record
	ops       map[string]domain.Operation
	keys      map[string]idempotent
	outbox    []domain.OutboxRecord
	seq       uint64
	subs      map[chan domain.Change]struct{}
}

var _ domain.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store {
	return &Store{
		sandboxes: map[string]*record{},
		ops:       map[string]domain.Operation{},
		keys:      map[string]idempotent{},
		subs:      map[chan domain.Change]struct{}{},
	}
}

func keyOf(scope, key string) string { return scope + "\x00" + key }

// CommitIntent implements domain.StateStore.
func (m *Store) CommitIntent(_ context.Context, in domain.Intent) (domain.CommitResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	idem := in.Idempotency
	if idem.Key != "" {
		if prev, ok := m.keys[keyOf(idem.Scope, idem.Key)]; ok {
			if prev.fingerprint != idem.Fingerprint {
				return domain.CommitResult{}, domain.ErrIdempotencyMismatch
			}

			res := prev.result
			res.Replayed = true

			return res, nil
		}
	}

	cur, exists := m.sandboxes[in.Sandbox.ID]
	if err := checkIntent(in, cur, exists); err != nil {
		return domain.CommitResult{}, err
	}

	takes := in.Sandbox.Reservation.Held && (!exists || !cur.sandbox.Reservation.Held)
	if takes && in.MaxActive > 0 && m.activeLocked("") >= in.MaxActive {
		return domain.CommitResult{}, fmt.Errorf("%w: %d active", domain.ErrQuotaExceeded, in.MaxActive)
	}

	if !exists {
		cur = &record{}
		m.sandboxes[in.Sandbox.ID] = cur
	}

	s := cloneSandbox(in.Sandbox)
	s.ResourceVersion = cur.sandbox.ResourceVersion + 1
	cur.sandbox = s

	m.writeLocked(in.Operations, in.Events)

	res := domain.CommitResult{Sandbox: cloneSandbox(s), Operation: m.ops[in.OperationID]}
	if idem.Key != "" {
		m.keys[keyOf(idem.Scope, idem.Key)] = idempotent{fingerprint: idem.Fingerprint, result: res}
	}

	m.notifyLocked(s)

	return res, nil
}

func checkIntent(in domain.Intent, cur *record, exists bool) error {
	switch {
	case in.Sandbox.ID == "":
		return fmt.Errorf("%w: intent without a sandbox", domain.ErrInvalid)
	case in.ExpectedVersion == 0 && exists:
		return domain.ErrAlreadyExists
	case in.ExpectedVersion != 0 && !exists:
		return domain.ErrNotFound
	case in.ExpectedVersion != 0 && cur.sandbox.ResourceVersion != in.ExpectedVersion:
		return fmt.Errorf("%w: have %d, asked for %d", domain.ErrVersionConflict, cur.sandbox.ResourceVersion, in.ExpectedVersion)
	}

	return nil
}

// ClaimWork implements domain.StateStore.
func (m *Store) ClaimWork(_ context.Context, id, holder string, until, now time.Time) (domain.Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.sandboxes[id]
	if !ok {
		return domain.Claim{}, domain.ErrNotFound
	}

	if rec.holder != "" && rec.holder != holder && now.Before(rec.until) {
		return domain.Claim{}, fmt.Errorf("%w: %s until %s", domain.ErrClaimHeld, rec.holder, rec.until.Format(time.RFC3339))
	}

	rec.lease++
	rec.holder, rec.until = holder, until

	return m.claimLocked(rec), nil
}

func (m *Store) claimLocked(rec *record) domain.Claim {
	return domain.Claim{
		SandboxID: rec.sandbox.ID, Holder: rec.holder, Lease: rec.lease, Until: rec.until,
		Sandbox: cloneSandbox(rec.sandbox),
	}
}

// checkClaim fences a write by the controller: the current lease, the same
// generation, no older epoch, the version the claim saw.
func (m *Store) checkClaim(c domain.Claim, u domain.Update) (*record, error) {
	rec, ok := m.sandboxes[c.SandboxID]

	switch {
	case !ok:
		return nil, domain.ErrNotFound
	case rec.lease != c.Lease || rec.holder != c.Holder:
		return nil, domain.ErrStaleClaim
	case rec.sandbox.Generation != c.Sandbox.Generation || u.Sandbox.Generation != rec.sandbox.Generation:
		return nil, fmt.Errorf("%w: stored %d, claim %d", domain.ErrStaleGeneration, rec.sandbox.Generation, c.Sandbox.Generation)
	case u.Sandbox.Status.RuntimeEpoch < rec.sandbox.Status.RuntimeEpoch:
		return nil, fmt.Errorf("%w: stored %d, update %d", domain.ErrStaleEpoch, rec.sandbox.Status.RuntimeEpoch, u.Sandbox.Status.RuntimeEpoch)
	case rec.sandbox.ResourceVersion != c.Sandbox.ResourceVersion:
		return nil, domain.ErrVersionConflict
	}

	return rec, nil
}

// CommitObservation implements domain.StateStore. It never releases a
// reservation: that is ConfirmRemoval's.
func (m *Store) CommitObservation(_ context.Context, c domain.Claim, u domain.Update) (domain.Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.checkClaim(c, u)
	if err != nil {
		return domain.Claim{}, err
	}

	if rec.sandbox.Reservation.Held && !u.Sandbox.Reservation.Held {
		return domain.Claim{}, domain.ErrRemovalUnconfirmed
	}

	m.storeLocked(rec, u)

	return m.claimLocked(rec), nil
}

// ConfirmRemoval implements domain.StateStore.
func (m *Store) ConfirmRemoval(_ context.Context, c domain.Claim, u domain.Update) (domain.Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.checkClaim(c, u)
	if err != nil {
		return domain.Claim{}, err
	}

	if rec.sandbox.Desired != domain.DesiredDeleted || u.Sandbox.Status.Phase != domain.PhaseDeleted || u.Sandbox.Reservation.Held {
		return domain.Claim{}, domain.ErrRemovalUnconfirmed
	}

	m.storeLocked(rec, u)

	return m.claimLocked(rec), nil
}

func (m *Store) storeLocked(rec *record, u domain.Update) {
	s := cloneSandbox(u.Sandbox)
	s.ResourceVersion = rec.sandbox.ResourceVersion + 1
	rec.sandbox = s

	m.writeLocked(u.Operations, u.Events)
	m.notifyLocked(s)
}

func (m *Store) writeLocked(ops []domain.Operation, events []domain.Event) {
	for _, op := range ops {
		m.ops[op.ID] = op
	}

	for _, e := range events {
		m.seq++
		m.outbox = append(m.outbox, domain.OutboxRecord{Seq: m.seq, Event: e})
	}
}

func (m *Store) notifyLocked(s domain.Sandbox) {
	for ch := range m.subs {
		select {
		case ch <- domain.Change{SandboxID: s.ID, ResourceVersion: s.ResourceVersion}:
		default: // lossy on purpose
		}
	}
}

// ListPending implements domain.StateStore.
func (m *Store) ListPending(context.Context) ([]domain.Sandbox, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out []domain.Sandbox

	for _, rec := range m.sandboxes {
		if domain.NeedsReconcile(rec.sandbox) {
			out = append(out, cloneSandbox(rec.sandbox))
		}
	}

	slices.SortFunc(out, func(a, b domain.Sandbox) int { return strings.Compare(a.ID, b.ID) })

	return out, nil
}

// ObserveChanges implements domain.StateStore. The channel closes with ctx.
func (m *Store) ObserveChanges(ctx context.Context) <-chan domain.Change {
	ch := make(chan domain.Change, notifyBuffer)

	m.mu.Lock()
	m.subs[ch] = struct{}{}
	m.mu.Unlock()

	context.AfterFunc(ctx, func() {
		m.mu.Lock()
		delete(m.subs, ch)
		m.mu.Unlock()
		close(ch)
	})

	return ch
}

// Get implements domain.SandboxReader.
func (m *Store) Get(_ context.Context, id string) (domain.Sandbox, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.sandboxes[id]
	if !ok {
		return domain.Sandbox{}, fmt.Errorf("%w: sandbox %q", domain.ErrNotFound, id)
	}

	return cloneSandbox(rec.sandbox), nil
}

// GetOperation implements domain.SandboxReader.
func (m *Store) GetOperation(_ context.Context, id string) (domain.Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	op, ok := m.ops[id]
	if !ok {
		return domain.Operation{}, fmt.Errorf("%w: operation %q", domain.ErrNotFound, id)
	}

	return op, nil
}

// List implements domain.SandboxReader: ordered by id, the cursor is the last id.
func (m *Store) List(_ context.Context, q domain.ListQuery) ([]domain.Sandbox, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	ids := slices.Sorted(maps.Keys(m.sandboxes))

	var out []domain.Sandbox

	for _, id := range ids {
		s := m.sandboxes[id].sandbox

		if id <= q.Cursor || (q.Owner != "" && s.Owner != q.Owner) || (q.Phase != "" && s.Status.Phase != q.Phase) {
			continue
		}

		if len(out) == limit {
			return out, out[len(out)-1].ID, nil
		}

		out = append(out, cloneSandbox(s))
	}

	return out, "", nil
}

// FindIdempotent implements domain.SandboxReader.
func (m *Store) FindIdempotent(_ context.Context, scope, key string) (domain.CommitResult, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	prev, ok := m.keys[keyOf(scope, key)]

	return prev.result, prev.fingerprint, ok, nil
}

// ActiveOn implements domain.SandboxReader.
func (m *Store) ActiveOn(_ context.Context, targetID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.activeLocked(targetID), nil
}

// activeLocked counts held reservations, on one target or on all ("").
func (m *Store) activeLocked(targetID string) int {
	n := 0

	for _, rec := range m.sandboxes {
		r := rec.sandbox.Reservation
		if r.Held && (targetID == "" || r.TargetID == targetID) {
			n++
		}
	}

	return n
}

// ReadOutbox implements domain.Outbox.
func (m *Store) ReadOutbox(_ context.Context, after uint64, limit int) ([]domain.OutboxRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out []domain.OutboxRecord

	for _, r := range m.outbox {
		if r.Seq > after && (limit <= 0 || len(out) < limit) {
			out = append(out, r)
		}
	}

	return out, nil
}

// AckOutbox implements domain.Outbox.
func (m *Store) AckOutbox(_ context.Context, upTo uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.outbox = slices.DeleteFunc(m.outbox, func(r domain.OutboxRecord) bool { return r.Seq <= upTo })

	return nil
}

func cloneSandbox(s domain.Sandbox) domain.Sandbox {
	s.Labels = maps.Clone(s.Labels)
	s.Status.Conditions = slices.Clone(s.Status.Conditions)
	s.Plan.Capabilities = slices.Clone(s.Plan.Capabilities)
	s.Plan.NetworkIntents = slices.Clone(s.Plan.NetworkIntents)
	s.Plan.CredentialNames = slices.Clone(s.Plan.CredentialNames)
	s.Plan.Parameters = maps.Clone(s.Plan.Parameters)
	s.Plan.Rejected = slices.Clone(s.Plan.Rejected)

	if s.Status.ExitCode != nil {
		code := *s.Status.ExitCode
		s.Status.ExitCode = &code
	}

	return s
}
