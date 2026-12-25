// Package domain is the sandbox manager's model (INK-50, ADR 0035): sandboxes,
// operations, the catalog model, targets and plans, the pure Decide* and
// Evolve functions, and the ports to drivers and the state store. Nothing in
// this package performs I/O; the caller passes the clock and the ids.
package domain

// DesiredState is what the owner asked for.
type DesiredState string

// Desired states (ADR 0035).
const (
	DesiredRunning   DesiredState = "Running"
	DesiredStopped   DesiredState = "Stopped"
	DesiredSuspended DesiredState = "Suspended"
	DesiredDeleted   DesiredState = "Deleted"
)

// Phase is what the controller last observed.
type Phase string

// Observed phases.
const (
	PhasePending      Phase = "Pending"
	PhaseProvisioning Phase = "Provisioning"
	PhaseReady        Phase = "Ready"
	PhaseStopping     Phase = "Stopping"
	PhaseStopped      Phase = "Stopped"
	PhaseStarting     Phase = "Starting"
	PhaseSuspending   Phase = "Suspending"
	PhaseSuspended    Phase = "Suspended"
	PhaseResuming     Phase = "Resuming"
	PhaseDeleting     Phase = "Deleting"
	PhaseDeleted      Phase = "Deleted"
	PhaseCompleted    Phase = "Completed"
	PhaseFailed       Phase = "Failed"
	PhaseUnknown      Phase = "Unknown"
)

// Transitional is true for a phase that a step entered and an observation
// has yet to leave.
func (p Phase) Transitional() bool {
	switch p {
	case PhaseProvisioning, PhaseStopping, PhaseStarting, PhaseSuspending, PhaseResuming, PhaseDeleting:
		return true
	case PhasePending, PhaseReady, PhaseStopped, PhaseSuspended, PhaseDeleted, PhaseCompleted, PhaseFailed, PhaseUnknown:
		return false
	}

	return false
}

// Finished is true when the main process ended: only delete and renew remain.
func (p Phase) Finished() bool { return p == PhaseCompleted || p == PhaseFailed }

// ConditionType names one condition of the status.
type ConditionType string

// Conditions.
const (
	CondPolicyApplied    ConditionType = "PolicyApplied"
	CondRuntimeReady     ConditionType = "RuntimeReady"
	CondCredentialsReady ConditionType = "CredentialsReady"
	CondCleanupPending   ConditionType = "CleanupPending"
	CondNeedsReview      ConditionType = "NeedsReview"
)

// ConditionStatus is the value of a condition.
type ConditionStatus string

// Condition values.
const (
	CondTrue    ConditionStatus = "True"
	CondFalse   ConditionStatus = "False"
	CondUnknown ConditionStatus = "Unknown"
)

// OperationState is where one asynchronous change stands.
type OperationState string

// Operation states.
const (
	OpQueued      OperationState = "Queued"
	OpRunning     OperationState = "Running"
	OpReconciling OperationState = "Reconciling"
	OpSucceeded   OperationState = "Succeeded"
	OpFailed      OperationState = "Failed"
	OpSuperseded  OperationState = "Superseded"
)

// Done is true when the operation will not change any more.
func (s OperationState) Done() bool {
	return s == OpSucceeded || s == OpFailed || s == OpSuperseded
}

// Action is a lifecycle request.
type Action string

// Actions.
const (
	ActionCreate  Action = "create"
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionSuspend Action = "suspend"
	ActionResume  Action = "resume"
	ActionRenew   Action = "renew"
	ActionDelete  Action = "delete"
)

// Capability is an optional driver extension negotiated by name (ADR 0035).
type Capability string

// Extensions of driver contract v1.
const (
	CapPowerStopStart         Capability = "power.stopStart"
	CapMemorySuspendResume    Capability = "memory.suspendResume"
	CapLifetimeRenew          Capability = "lifetime.renew"
	CapExecExitCode           Capability = "exec.exitCode"
	CapExecStreams            Capability = "exec.streams"
	CapExecCancel             Capability = "exec.cancel"
	CapSessionTerminal        Capability = "session.terminal"
	CapFilesTransfer          Capability = "files.transfer"
	CapNetworkEgressAllowlist Capability = "network.egressAllowlist"
	CapCredentialsBind        Capability = "credentials.bind"
	CapGPUCompute             Capability = "gpu.compute"
)

// WorkloadMode is how a variant describes its workload: never both.
type WorkloadMode string

// Workload modes.
const (
	ModeNativeTemplate WorkloadMode = "NativeTemplate"
	ModeInlineWorkload WorkloadMode = "InlineWorkload"
)

// IntentNone is the network intent that asks for no egress at all.
const IntentNone = "none"
