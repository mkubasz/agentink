package app

import (
	"context"
	"maps"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	scoutmanage "github.com/mkubasz/agentink/internal/scout/manage"
)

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

func (a scoutLauncherAdapter) Stop(ctx context.Context, handle map[string]string) error {
	if a.runtime == nil {
		return scoutmanage.ErrRuntimeUnavailable
	}

	return a.runtime.Stop(ctx, agentsdomain.LaunchHandle{
		RuntimeKind: a.runtime.Kind(),
		Data:        handle,
	})
}
