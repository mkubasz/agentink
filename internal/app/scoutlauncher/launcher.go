// Package scoutlauncher adapts the agent runtime to the Scout module's Launcher
// port. It was split out of internal/app (INK-53).
package scoutlauncher

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/api"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmanage "github.com/mkubasz/agentink/internal/scout/manage"
)

// Lazy resolves the runtime on each call: the scout module is built before the
// runtime exists (wireOptionalWorkers sets it later).
type Lazy struct {
	On       bool // the hub may launch agents
	Profiles *agentprofiles.Catalog
	Runtime  func() agentruntime.Runtime
}

func (l Lazy) cur() adapter {
	return adapter{enabled: l.On, profiles: l.Profiles, runtime: l.Runtime()}
}

// New is the launcher over rt, which must not change.
func New(on bool, profiles *agentprofiles.Catalog, rt agentruntime.Runtime) scoutdomain.Launcher {
	return adapter{enabled: on, profiles: profiles, runtime: rt}
}

// Enabled is the Launcher method of the same name, over the current runtime.
func (l Lazy) Enabled() bool { return l.cur().Enabled() }

// PreviewCommand is the Launcher method of the same name, over the current runtime.
func (l Lazy) PreviewCommand(profile, model, effort, prompt string) (string, error) {
	return l.cur().PreviewCommand(profile, model, effort, prompt)
}

// Launch is the Launcher method of the same name, over the current runtime.
func (l Lazy) Launch(ctx context.Context, in scoutdomain.ScoutLaunchInput) (scoutdomain.ScoutLaunchResult, error) {
	return l.cur().Launch(ctx, in)
}

// Focus is the Launcher method of the same name, over the current runtime.
func (l Lazy) Focus(ctx context.Context, handle map[string]string) (api.FocusMissionResponse, error) {
	return l.cur().Focus(ctx, handle)
}

// SendInput is the Launcher method of the same name, over the current runtime.
func (l Lazy) SendInput(ctx context.Context, handle map[string]string, text string) error {
	return l.cur().SendInput(ctx, handle, text)
}

// SendKey is the Launcher method of the same name, over the current runtime.
func (l Lazy) SendKey(ctx context.Context, handle map[string]string, key string) error {
	return l.cur().SendKey(ctx, handle, key)
}

// Stop is the Launcher method of the same name, over the current runtime.
func (l Lazy) Stop(ctx context.Context, handle map[string]string) error {
	return l.cur().Stop(ctx, handle)
}

type adapter struct {
	enabled  bool
	profiles *agentprofiles.Catalog
	runtime  agentruntime.Runtime
}

func (a adapter) Enabled() bool {
	return a.enabled && a.runtime != nil
}

func (a adapter) PreviewCommand(profile, model, effort, prompt string) (string, error) {
	if a.profiles == nil {
		return "", agentruntime.ErrUnknownProfile
	}

	_, argv, _, err := a.profiles.BuildCommand(profile, model, effort, prompt)
	if err != nil {
		return "", err
	}

	return agentprofiles.FormatCommandPreview(observed.Argv(a.runtime, argv)), nil
}

func (a adapter) Launch(ctx context.Context, in scoutdomain.ScoutLaunchInput) (scoutdomain.ScoutLaunchResult, error) {
	if !a.enabled {
		return scoutdomain.ScoutLaunchResult{}, scoutmanage.ErrLaunchDisabled
	}

	if a.runtime == nil {
		return scoutdomain.ScoutLaunchResult{}, scoutmanage.ErrRuntimeUnavailable
	}

	_, argv, profEnv, err := a.profiles.BuildCommand(in.Profile, in.Model, in.Effort, in.Prompt)
	if err != nil {
		return scoutdomain.ScoutLaunchResult{}, err
	}

	mergedEnv := map[string]string{}
	maps.Copy(mergedEnv, profEnv)
	maps.Copy(mergedEnv, in.Env)

	var budget *agentruntime.RunBudget
	if in.Budget != nil {
		budget = &agentruntime.RunBudget{
			MaxTurns: in.Budget.MaxTurns,
			Timeout:  time.Duration(in.Budget.TimeoutMinutes) * time.Minute,
		}
	}

	proj := in.Project
	if proj == "" {
		proj = "scout"
	}

	handle, err := a.runtime.Launch(ctx, agentruntime.LaunchRequest{
		MissionID:      in.ExpeditionID,
		Project:        proj,
		Cwd:            in.Cwd,
		IdempotencyKey: "scout-" + in.ExpeditionID,
		Command:        argv,
		Env:            mergedEnv,
		Title:          in.Title,
		Budget:         budget,
	})
	if err != nil {
		return scoutdomain.ScoutLaunchResult{}, err
	}

	return scoutdomain.ScoutLaunchResult{
		MissionID: in.ExpeditionID,
		Handle:    handle.Data,
	}, nil
}

func (a adapter) Focus(ctx context.Context, handle map[string]string) (api.FocusMissionResponse, error) {
	if a.runtime == nil {
		return api.FocusMissionResponse{}, scoutmanage.ErrRuntimeUnavailable
	}

	res, err := a.runtime.Focus(ctx, agentruntime.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	})
	if err != nil {
		return api.FocusMissionResponse{}, err
	}

	return api.FocusMissionResponse{
		Focused:     res.Focused,
		AppSwitched: res.AppSwitched,
		Hint:        res.Hint,
	}, nil
}

func (a adapter) SendInput(ctx context.Context, handle map[string]string, text string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	err := a.runtime.SendInput(ctx, agentruntime.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	}, text)
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, agentruntime.ErrEmptyPrompt):
		return scoutdomain.ErrEmptyMessage
	case errors.Is(err, agentruntime.ErrMissionNotActive):
		return scoutdomain.ErrExpeditionNotRunning
	case errors.Is(err, agentruntime.ErrRuntimeUnavailable):
		return scoutmanage.ErrRuntimeUnavailable
	default:
		return err
	}
}

func (a adapter) SendKey(ctx context.Context, handle map[string]string, key string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	ks, ok := a.runtime.(agentruntime.KeySender)
	if !ok {
		return scoutmanage.ErrRuntimeUnavailable
	}

	err := ks.SendKey(ctx, agentruntime.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	}, key)
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, agentruntime.ErrEmptyPrompt), errors.Is(err, agentruntime.ErrForbiddenFlag):
		return scoutdomain.ErrEmptyMessage
	case errors.Is(err, agentruntime.ErrMissionNotActive):
		return scoutdomain.ErrExpeditionNotRunning
	case errors.Is(err, agentruntime.ErrRuntimeUnavailable):
		return scoutmanage.ErrRuntimeUnavailable
	default:
		return err
	}
}

func (a adapter) Stop(ctx context.Context, handle map[string]string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	return a.runtime.Stop(ctx, agentruntime.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	})
}
