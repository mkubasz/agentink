package domain

import (
	"context"
	"time"
)

// ---- Driver contract v1 (ADR 0035) ----------------------------------------

// Driver maps the neutral contract to one engine. Every operation is
// idempotent and reconcile-shaped, so the controller may repeat it after a
// crash. Only the controller calls a driver.
type Driver interface {
	// Engine is the engine family this driver speaks (e.g. "openshell").
	Engine() string
	// Declared lists the extensions the driver implements.
	Declared() []Capability
	// Describe reports what the target confirms now, valid until a time.
	Describe(ctx context.Context, t Target) (CapabilityReport, error)
	// Validate lists what the plan needs that the target cannot give, without creating anything.
	Validate(ctx context.Context, p ResolvedPlan) ([]Violation, error)
	// EnsureCreated asks for the allocation under the request's key; a repeat
	// returns the same allocation.
	EnsureCreated(ctx context.Context, r CreateRequest) (CreateResult, error)
	// Observe looks the allocation up by key and checks the ownership proof.
	Observe(ctx context.Context, h Handle) (Observation, error)
	// EnsureDeleted removes the allocation, never one whose proof differs.
	EnsureDeleted(ctx context.Context, r DeleteRequest) (DeleteResult, error)
}

// PowerDriver is the power.stopStart extension: stop keeps the workspace.
type PowerDriver interface {
	EnsureStopped(ctx context.Context, h Handle) error
	EnsureStarted(ctx context.Context, h Handle) error
}

// MemoryDriver is the memory.suspendResume extension: suspend keeps memory.
type MemoryDriver interface {
	EnsureSuspended(ctx context.Context, h Handle) error
	EnsureResumed(ctx context.Context, h Handle) error
}

// Handle addresses one allocation.
type Handle struct {
	TargetID       string
	AllocationKey  string
	OwnershipProof string
	ExternalID     string // empty until observed
}

// HandleOf returns the handle of a sandbox.
func HandleOf(s Sandbox) Handle {
	return Handle{
		TargetID: s.Plan.TargetID, AllocationKey: s.Binding.AllocationKey,
		OwnershipProof: s.Binding.OwnershipProof, ExternalID: s.Binding.ExternalID,
	}
}

// CreateRequest is the input of EnsureCreated (driver/v1/ensure-created-request).
// Credentials carry values resolved by the hub at start time; they live only
// in memory and never marshal.
type CreateRequest struct {
	SandboxID    string
	OperationID  string
	Generation   uint64
	RuntimeEpoch uint64
	Handle       Handle
	Plan         ResolvedPlan
	Labels       map[string]string
	Credentials  []CredentialValue
}

// CredentialValue is one resolved credential for the driver.
type CredentialValue struct {
	Name  string
	Value Secret
}

// Secret holds a value that must never be printed, logged or marshalled.
type Secret struct{ v string }

// NewSecret wraps a value.
func NewSecret(v string) Secret { return Secret{v: v} }

// Reveal returns the value; only a driver calls it.
func (s Secret) Reveal() string { return s.v }

// String hides the value.
func (Secret) String() string { return "[redacted]" }

// GoString hides the value from %#v.
func (Secret) GoString() string { return "[redacted]" }

// MarshalJSON hides the value.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

// CreateOutcome is how EnsureCreated ended.
type CreateOutcome string

// Create outcomes.
const (
	CreateAccepted  CreateOutcome = "Accepted"
	CreateUncertain CreateOutcome = "Uncertain" // observe before deciding anything
)

// CreateResult is the answer of EnsureCreated (driver/v1/ensure-created-result).
type CreateResult struct {
	Outcome    CreateOutcome `json:"outcome"`
	ExternalID string        `json:"externalId,omitempty"`
	Retryable  bool          `json:"retryable,omitempty"`
	Detail     string        `json:"detail,omitempty"`
}

// DeleteRequest is the input of EnsureDeleted.
type DeleteRequest struct {
	Handle      Handle
	OperationID string
}

// DeleteOutcome is how EnsureDeleted ended.
type DeleteOutcome string

// Delete outcomes.
const (
	DeleteInProgress DeleteOutcome = "InProgress"
	DeleteAbsent     DeleteOutcome = "Absent"
	DeleteRefused    DeleteOutcome = "Refused" // the proof does not match: a foreign instance
)

// DeleteResult is the answer of EnsureDeleted (driver/v1/ensure-deleted-result).
type DeleteResult struct {
	Outcome DeleteOutcome `json:"outcome"`
	Detail  string        `json:"detail,omitempty"`
}

// ---- State store (ADR 0037) -------------------------------------------------

// StateStore is the control plane's own store (the role etcd plays for
// Kubernetes). Adapters: statestore/memory now, SQLite and etcd later; all
// pass conformance.RunStateStore.
type StateStore interface {
	// CommitIntent writes record, operations, idempotency key, outbox events
	// and reservation in one transaction.
	CommitIntent(ctx context.Context, in Intent) (CommitResult, error)
	// ClaimWork gives one controller a lease on one sandbox.
	ClaimWork(ctx context.Context, sandboxID, holder string, until, now time.Time) (Claim, error)
	// CommitObservation writes the controller's result under a claim.
	CommitObservation(ctx context.Context, c Claim, u Update) (Claim, error)
	// ListPending returns every sandbox that needs the controller.
	ListPending(ctx context.Context) ([]Sandbox, error)
	// ObserveChanges notifies after commits; lossy by design, ListPending catches up.
	ObserveChanges(ctx context.Context) <-chan Change
	// ConfirmRemoval is the only write that releases a reservation.
	ConfirmRemoval(ctx context.Context, c Claim, u Update) (Claim, error)
}

// SandboxReader serves the read side of the slices.
type SandboxReader interface {
	Get(ctx context.Context, id string) (Sandbox, error)
	GetOperation(ctx context.Context, id string) (Operation, error)
	List(ctx context.Context, q ListQuery) ([]Sandbox, string, error)
	// FindIdempotent returns the stored result and request fingerprint of a key.
	FindIdempotent(ctx context.Context, scope, key string) (CommitResult, string, bool, error)
	// ActiveOn counts held reservations on a target.
	ActiveOn(ctx context.Context, targetID string) (int, error)
}

// Outbox is read by the relay that publishes events (phase 6).
type Outbox interface {
	ReadOutbox(ctx context.Context, after uint64, limit int) ([]OutboxRecord, error)
	AckOutbox(ctx context.Context, upTo uint64) error
}

// Store is everything an adapter implements.
type Store interface {
	StateStore
	SandboxReader
	Outbox
}

// Intent is one accepted change of desired state.
type Intent struct {
	Sandbox         Sandbox // the record after the decision's events
	ExpectedVersion uint64  // 0 = create: the id must be new
	OperationID     string  // the operation this intent answers with
	Operations      []Operation
	Events          []Event // stamped by Evolve
	Idempotency     IdempotencyRecord
	MaxActive       int // checked when the intent takes a new reservation; 0 = no limit
}

// IdempotencyRecord ties a client key to a request.
type IdempotencyRecord struct {
	Scope       string // method and path, e.g. "POST /v1/sandboxes"
	Key         string // empty: the request is not idempotent
	Fingerprint string // digest of the request body
}

// CommitResult is what an intent produced, or what the first one produced.
type CommitResult struct {
	Sandbox   Sandbox
	Operation Operation
	Replayed  bool
}

// Claim is one controller's lease on one sandbox. Lease is a fencing token:
// every claim gets a higher one, and a write under an older one is refused.
type Claim struct {
	SandboxID string
	Holder    string
	Lease     uint64
	Until     time.Time
	Sandbox   Sandbox // the record as of the claim (refreshed by each commit)
}

// Update is what the controller writes under a claim.
type Update struct {
	Sandbox    Sandbox
	Operations []Operation
	Events     []Event
}

// Change is a notification after a commit.
type Change struct {
	SandboxID       string
	ResourceVersion uint64
}

// OutboxRecord is one event waiting for the relay.
type OutboxRecord struct {
	Seq   uint64
	Event Event
}

// ListQuery filters List.
type ListQuery struct {
	Owner  string
	Phase  Phase
	Limit  int
	Cursor string
}

// NeedsReconcile is true when the controller has work for s: an intent not
// yet observed, a transitional or unknown phase, or a pending removal. A
// sandbox waiting for an operator (NeedsReview) is left alone.
func NeedsReconcile(s Sandbox) bool {
	switch {
	case s.Status.Phase == PhaseDeleted:
		return false
	case s.Desired == DesiredDeleted:
		return true
	case s.Status.Condition(CondNeedsReview):
		return false
	case s.Status.Phase.Finished():
		return false
	}

	return s.Status.ObservedGeneration < s.Generation || s.Status.Phase.Transitional() ||
		s.Status.Phase == PhaseUnknown || s.Status.Phase == PhasePending
}

// ---- Catalog and targets, as the slices need them ------------------------

// Catalog resolves a template reference (aliases included) to the pinned
// template, its class and the policy that applies. The loader is phase 5.
type Catalog interface {
	Resolve(ctx context.Context, templateRef string) (Template, Class, Policy, error)
}

// TargetDirectory returns the targets as the planner sees them now.
type TargetDirectory interface {
	TargetViews(ctx context.Context, now time.Time) ([]TargetView, error)
}
