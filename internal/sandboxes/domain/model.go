package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strings"
	"time"
)

// Sandbox is the control-plane record of one sandbox.
type Sandbox struct {
	ID              string
	Owner           string
	Labels          map[string]string
	Plan            ResolvedPlan
	Desired         DesiredState
	Generation      uint64
	ResourceVersion uint64 // set by the store on every committed write
	CreatedAt       time.Time
	ExpiresAt       time.Time
	Status          Status
	Binding         Binding
	Reservation     Reservation
	Sequence        uint64 // last event sequence of this sandbox
}

// Status is the observed side of the record.
type Status struct {
	Phase              Phase
	Conditions         []Condition
	ObservedGeneration uint64
	RuntimeEpoch       uint64
	ObservedAt         time.Time
	LastConfirmedAt    time.Time
	LastOperationID    string
	Reason             string
	ExitCode           *int
}

// Condition reports whether the condition holds.
func (s Status) Condition(t ConditionType) bool {
	for _, c := range s.Conditions {
		if c.Type == t {
			return c.Status == CondTrue
		}
	}

	return false
}

// Condition is one named condition of the status.
type Condition struct {
	Type               ConditionType   `json:"type"`
	Status             ConditionStatus `json:"status"`
	Reason             string          `json:"reason,omitempty"`
	Message            string          `json:"message,omitempty"`
	LastTransitionTime *time.Time      `json:"lastTransitionTime,omitempty"`
}

// Binding is the private link between a sandbox and its runtime allocation.
// It is never shown by the API.
type Binding struct {
	AllocationKey  string // stable for the sandbox: every EnsureCreated asks for the same allocation
	ExternalID     string // the engine's id, once observed
	OwnershipProof string // stamped on the allocation; a mismatch means a foreign instance
}

// Reservation is capacity held on a target. Only ConfirmRemoval releases it.
type Reservation struct {
	TargetID string
	Held     bool
}

// Operation is one asynchronous infrastructure change.
type Operation struct {
	ID            string          `json:"id"`
	SandboxID     string          `json:"sandboxId"`
	Action        Action          `json:"action"`
	Generation    uint64          `json:"generation"`
	State         OperationState  `json:"state"`
	Attempt       int             `json:"attempt"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
	CorrelationID string          `json:"correlationId,omitempty"`
	Error         *OperationError `json:"error,omitempty"`
}

// OperationError is why an operation failed.
type OperationError struct {
	Code      string `json:"code"`
	Detail    string `json:"detail,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// AllocationKeyFor derives the stable allocation key of a sandbox.
func AllocationKeyFor(sandboxID string) string {
	return "ai-" + strings.ToLower(strings.TrimPrefix(sandboxID, "sb-"))
}

// OwnershipProofFor derives the proof stamped on an allocation. It is
// recomputable after a restart, which is what adoption needs.
func OwnershipProofFor(sandboxID, planFingerprint string) string {
	return Digest("agentink-sandbox\x00" + sandboxID + "\x00" + planFingerprint)
}

// Digest is "sha256:<hex>" of s.
func Digest(s string) string {
	sum := sha256.Sum256([]byte(s))

	return "sha256:" + hex.EncodeToString(sum[:])
}

// FingerprintOf is the digest of v's JSON encoding (map keys are sorted by
// encoding/json, so equal values give equal fingerprints).
func FingerprintOf(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return Digest("unmarshalable")
	}

	return Digest(string(raw))
}

// UTC returns t in UTC, truncated to milliseconds, for stable wire output.
func UTC(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

// Labels the hub puts on every allocation, so a restarted hub can adopt it by
// label and proof (ADR 0035). They win over a user label of the same name.
const (
	LabelSandbox = "agentink.dev/sandbox"
	LabelProof   = "agentink.dev/ownership-proof"
)

// AllocationLabels returns the labels for the engine: the sandbox's own
// labels plus LabelSandbox and LabelProof.
func AllocationLabels(s Sandbox) map[string]string {
	out := make(map[string]string, len(s.Labels)+2)
	maps.Copy(out, s.Labels)
	out[LabelSandbox] = s.ID
	out[LabelProof] = s.Binding.OwnershipProof

	return out
}
