package hostd

import (
	"cmp"
	"fmt"

	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// command builds the agent's command from this machine's own profile of that name.
func (s *missions) command(l *hostpb.Launch, prompt string) (profiles.ProfileConfig, []string, map[string]string, error) {
	return s.launcher.Profiles.BuildCommandWithOptions(l.GetProfile(), l.GetModel(), l.GetEffort(), prompt, //nolint:wrapcheck // the error names the profile
		profiles.CommandOptions{SkipPermissions: l.GetSkipPermissions()})
}

// compose writes the brief as the hub does, with the directories, documents and
// skills of this machine. What is not here is left out and named.
func (s *missions) compose(l *hostpb.Launch, dir string) (runtime.LaunchRequest, []string, error) {
	prof, err := s.launcher.Profiles.Get(l.GetProfile())
	if err != nil {
		return runtime.LaunchRequest{}, nil, err //nolint:wrapcheck // the error names the profile
	}

	_, skipped, skills := s.launcher.Skills.Resolve(profiles.SkillMatchContext{ProjectPath: dir, Workflow: l.GetWorkflow(), Tags: l.GetTags()})

	prompt := profiles.InjectPreamble(skills, l.GetPrompt())

	if observed.AgentOf([]string{prof.Binary}) != "" {
		protocol := profiles.MissionProtocolContext{
			ProjectSlug: l.GetProject(), Cwd: dir, SpecID: l.GetSpecId(), Workflow: l.GetWorkflow(), Modules: l.GetModulesBlock(),
		}
		prompt = profiles.InjectPreamble(profiles.ComposeMissionContextPreamble(skills, protocol), l.GetPrompt())

		if len(prompt) > profiles.MaxPromptBytes && protocol.Modules != "" {
			protocol.Modules = ""
			prompt = profiles.InjectPreamble(profiles.ComposeMissionContextPreamble(skills, protocol), l.GetPrompt())

			skipped = append(skipped, "the map of modules: the prompt has no room for it")
		}
	}

	_, argv, env, err := s.command(l, prompt)
	if err != nil {
		return runtime.LaunchRequest{}, nil, err
	}

	req := runtime.LaunchRequest{
		MissionID: l.GetMissionId(), Project: l.GetProject(), Cwd: dir, IdempotencyKey: cmp.Or(l.GetIdempotencyKey(), l.GetMissionId()),
		Command: argv, Env: env, Title: windowTitle(l),
	}

	// The hooks are the whole account's, so nothing is added to the command: only what
	// tells them which mission this is, and where the daemon listens.
	return observed.ObserveLaunch(req, observed.HookInjection{InkBin: s.launcher.InkBin, Socket: s.socket}), skipped, nil
}

func windowTitle(l *hostpb.Launch) string {
	if l.GetSpecId() != "" {
		return fmt.Sprintf("%s · %s (%s)", l.GetSpecId(), l.GetProject(), l.GetProfile())
	}

	return fmt.Sprintf("%s (%s)", l.GetProject(), l.GetProfile())
}
