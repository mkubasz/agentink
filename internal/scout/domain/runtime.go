package domain

import (
	"context"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ScoutLaunchInput carries the runtime-neutral inputs for launching or
// previewing a Scout expedition via an external agent runtime (Rex CLI v1 or
// future APIRuntime).
type ScoutLaunchInput struct {
	ExpeditionID string
	Project      string
	Cwd          string
	Profile      string
	Model        string
	Effort       string
	Prompt       string
	Env          map[string]string
	Title        string
	Budget       *api.ScoutBudget
}

// ScoutLaunchResult holds the runtime metadata returned after launching a Scout.
type ScoutLaunchResult struct {
	MissionID string
	Handle    map[string]string
}

// Launcher is the runtime-neutral seam used by internal/scout/manage to preview,
// launch, focus, and stop Scout agents without importing internal/agents (ADR 0001).
type Launcher interface {
	Enabled() bool
	PreviewCommand(profile, model, effort, prompt string) (string, error)
	Launch(ctx context.Context, in ScoutLaunchInput) (ScoutLaunchResult, error)
	Focus(ctx context.Context, handle map[string]string) (api.FocusMissionResponse, error)
	SendInput(ctx context.Context, handle map[string]string, text string) error
	Stop(ctx context.Context, handle map[string]string) error
}
