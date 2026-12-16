package domain

import (
	"context"
	"errors"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Sandbox runner states surfaced in ScoutSandboxStatus.RunnerState.
const (
	SandboxRunnerIdle     = "idle"
	SandboxRunnerStarting = "starting"
	SandboxRunnerRunning  = "running"
	SandboxRunnerStopping = "stopping"
	SandboxRunnerError    = "error"
)

var (
	// ErrSandboxNotInitialized is returned when starting/saving inside an uninitialized sandbox.
	ErrSandboxNotInitialized = errors.New("scout: sandbox not initialized yet")
	// ErrSandboxRuntimeMissing is returned when docker or openshell is not installed.
	ErrSandboxRuntimeMissing = errors.New("scout: openshell and docker are required to run isolated Marimo sandboxes")
	// ErrBadSandboxFilePath is returned when a sandbox file path is empty, absolute, or escapes the lab workspace.
	ErrBadSandboxFilePath = errors.New("scout: invalid sandbox file path")
	// ErrSandboxFileTooLarge is returned when a saved sandbox file exceeds the size limit.
	ErrSandboxFileTooLarge = errors.New("scout: sandbox file exceeds 2 MiB limit")
	// ErrSandboxFileBinary is returned when binary content (NUL bytes) is submitted to the text editor endpoint.
	ErrSandboxFileBinary = errors.New("scout: binary content is not supported for sandbox text files")
)

// SandboxRunnerState reports the managed OpenShell container lifecycle for one expedition.
type SandboxRunnerState struct {
	State     string
	Error     string
	UpdatedAt *time.Time
}

// SandboxRunner manages isolated NVIDIA OpenShell + Docker Marimo sandboxes.
// Implementations MUST execute Marimo strictly inside an isolated OpenShell
// container (never directly on the host — ADR 0015).
type SandboxRunner interface {
	Start(ctx context.Context, expID string, cfg api.ScoutSandboxConfig) (SandboxRunnerState, error)
	Stop(ctx context.Context, expID string, cfg api.ScoutSandboxConfig) (SandboxRunnerState, error)
	UploadFile(ctx context.Context, cfg api.ScoutSandboxConfig, absPath, relPath string) error
	ProbeMarimo(ctx context.Context, port int) (bool, string)
	State(expID string) SandboxRunnerState
	Close()
}
