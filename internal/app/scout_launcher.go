package app

import (
	"context"
	"errors"
	"maps"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmanage "github.com/mkubasz/agentink/internal/scout/manage"
)

// lazyScoutLauncher resolves the runtime on each call: the scout module is
// built before the runtime exists (wireOptionalWorkers sets it later).
type lazyScoutLauncher struct{ app *App }

func (l lazyScoutLauncher) cur() scoutLauncherAdapter {
	return scoutLauncherAdapter{enabled: l.app.cfg.EnableAgentLaunch, profiles: l.app.profiles, runtime: l.app.runtime}
}

func (l lazyScoutLauncher) Enabled() bool { return l.cur().Enabled() }

func (l lazyScoutLauncher) PreviewCommand(profile, model, effort, prompt string) (string, error) {
	return l.cur().PreviewCommand(profile, model, effort, prompt)
}

func (l lazyScoutLauncher) Launch(ctx context.Context, in scoutdomain.ScoutLaunchInput) (scoutdomain.ScoutLaunchResult, error) {
	return l.cur().Launch(ctx, in)
}

func (l lazyScoutLauncher) Focus(ctx context.Context, handle map[string]string) (api.FocusMissionResponse, error) {
	return l.cur().Focus(ctx, handle)
}

func (l lazyScoutLauncher) SendInput(ctx context.Context, handle map[string]string, text string) error {
	return l.cur().SendInput(ctx, handle, text)
}

func (l lazyScoutLauncher) SendKey(ctx context.Context, handle map[string]string, key string) error {
	return l.cur().SendKey(ctx, handle, key)
}

func (l lazyScoutLauncher) Stop(ctx context.Context, handle map[string]string) error {
	return l.cur().Stop(ctx, handle)
}

type scoutLauncherAdapter struct {
	enabled  bool
	profiles *agentsdomain.ProfilesCatalog
	runtime  agentsdomain.Runtime
}

func (a scoutLauncherAdapter) Enabled() bool {
	return a.enabled && a.runtime != nil
}

func (a scoutLauncherAdapter) PreviewCommand(profile, model, effort, prompt string) (string, error) {
	if a.profiles == nil {
		return "", agentsdomain.ErrUnknownProfile
	}

	_, argv, _, err := a.profiles.BuildCommand(profile, model, effort, prompt)
	if err != nil {
		return "", err
	}

	return agentsdomain.FormatCommandPreview(agentsdomain.ObservedArgv(a.runtime, argv)), nil
}

func (a scoutLauncherAdapter) Launch(ctx context.Context, in scoutdomain.ScoutLaunchInput) (scoutdomain.ScoutLaunchResult, error) {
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

	var budget *agentsdomain.RunBudget
	if in.Budget != nil {
		budget = &agentsdomain.RunBudget{
			MaxTurns: in.Budget.MaxTurns,
			Timeout:  time.Duration(in.Budget.TimeoutMinutes) * time.Minute,
		}
	}

	proj := in.Project
	if proj == "" {
		proj = "scout"
	}

	handle, err := a.runtime.Launch(ctx, agentsdomain.LaunchRequest{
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

func (a scoutLauncherAdapter) Focus(ctx context.Context, handle map[string]string) (api.FocusMissionResponse, error) {
	if a.runtime == nil {
		return api.FocusMissionResponse{}, scoutmanage.ErrRuntimeUnavailable
	}

	res, err := a.runtime.Focus(ctx, agentsdomain.LaunchHandle{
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

func (a scoutLauncherAdapter) SendInput(ctx context.Context, handle map[string]string, text string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	err := a.runtime.SendInput(ctx, agentsdomain.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	}, text)
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, agentsdomain.ErrEmptyPrompt):
		return scoutdomain.ErrEmptyMessage
	case errors.Is(err, agentsdomain.ErrMissionNotActive):
		return scoutdomain.ErrExpeditionNotRunning
	case errors.Is(err, agentsdomain.ErrRuntimeUnavailable):
		return scoutmanage.ErrRuntimeUnavailable
	default:
		return err
	}
}

func (a scoutLauncherAdapter) SendKey(ctx context.Context, handle map[string]string, key string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	ks, ok := a.runtime.(agentsdomain.KeySender)
	if !ok {
		return scoutmanage.ErrRuntimeUnavailable
	}

	err := ks.SendKey(ctx, agentsdomain.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	}, key)
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, agentsdomain.ErrEmptyPrompt), errors.Is(err, agentsdomain.ErrForbiddenFlag):
		return scoutdomain.ErrEmptyMessage
	case errors.Is(err, agentsdomain.ErrMissionNotActive):
		return scoutdomain.ErrExpeditionNotRunning
	case errors.Is(err, agentsdomain.ErrRuntimeUnavailable):
		return scoutmanage.ErrRuntimeUnavailable
	default:
		return err
	}
}

func (a scoutLauncherAdapter) Stop(ctx context.Context, handle map[string]string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	return a.runtime.Stop(ctx, agentsdomain.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	})
}
