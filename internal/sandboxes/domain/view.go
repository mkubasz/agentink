package domain

import "time"

// SandboxView is a sandbox as the API shows it (http/v1/sandbox). The runtime
// binding is private and has no field here.
type SandboxView struct {
	ID              string            `json:"id"`
	Owner           string            `json:"owner"`
	Plan            ResolvedPlan      `json:"plan"`
	DesiredState    DesiredState      `json:"desiredState"`
	Generation      uint64            `json:"generation"`
	ResourceVersion uint64            `json:"resourceVersion"`
	ExpiresAt       time.Time         `json:"expiresAt"`
	CreatedAt       time.Time         `json:"createdAt"`
	Labels          map[string]string `json:"labels,omitempty"`
	Status          StatusView        `json:"status"`
}

// StatusView is the observed part of the view.
type StatusView struct {
	Phase              Phase       `json:"phase"`
	Conditions         []Condition `json:"conditions,omitempty"`
	ObservedGeneration uint64      `json:"observedGeneration"`
	RuntimeEpoch       uint64      `json:"runtimeEpoch"`
	ObservedAt         *time.Time  `json:"observedAt,omitempty"`
	LastConfirmedAt    *time.Time  `json:"lastConfirmedAt,omitempty"`
	AllowedActions     []Action    `json:"allowedActions,omitempty"`
	LastOperationID    string      `json:"lastOperationId,omitempty"`
	Reason             string      `json:"reason,omitempty"`
	ExitCode           *int        `json:"exitCode,omitempty"`
}

// ListView is one page of sandboxes (http/v1/sandbox-list).
type ListView struct {
	Items      []SandboxView `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// View is the API form of s. A record the store never wrote shows version 1.
func View(s Sandbox) SandboxView {
	version := max(s.ResourceVersion, 1)

	return SandboxView{
		ID: s.ID, Owner: s.Owner, Plan: s.Plan, DesiredState: s.Desired, Generation: s.Generation,
		ResourceVersion: version, ExpiresAt: UTC(s.ExpiresAt), CreatedAt: UTC(s.CreatedAt), Labels: s.Labels,
		Status: StatusView{
			Phase: s.Status.Phase, Conditions: s.Status.Conditions, ObservedGeneration: s.Status.ObservedGeneration,
			RuntimeEpoch: s.Status.RuntimeEpoch, ObservedAt: optionalTime(s.Status.ObservedAt),
			LastConfirmedAt: optionalTime(s.Status.LastConfirmedAt), AllowedActions: AllowedActions(s),
			LastOperationID: s.Status.LastOperationID, Reason: s.Status.Reason, ExitCode: s.Status.ExitCode,
		},
	}
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	u := UTC(t)

	return &u
}
