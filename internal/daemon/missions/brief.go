package missions

import (
	"cmp"
	"fmt"

	agentobserved "github.com/mkubasz/agentink/internal/agents/domain/observed"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// command builds the agent's command from this machine's own profile of that name.
func (s *Manager) command(l *hostpb.Launch, prompt string) (agentprofiles.ProfileConfig, []string, map[string]string, error) {
	return s.launcher.Profiles.BuildCommandWithOptions(l.GetProfile(), l.GetModel(), l.GetEffort(), prompt, //nolint:wrapcheck // the error names the profile
		agentprofiles.CommandOptions{SkipPermissions: l.GetSkipPermissions()})
}

// compose writes the brief as the hub does, with the directories, documents and
// skills of this machine. What is not here is left out and named.
func (s *Manager) compose(l *hostpb.Launch, dir string) (agentruntime.LaunchRequest, []string, error) {
	prof, err := s.launcher.Profiles.Get(l.GetProfile())
	if err != nil {
		return agentruntime.LaunchRequest{}, nil, err //nolint:wrapcheck // the error names the profile
	}

	_, skipped, skills := s.launcher.Skills.Resolve(agentprofiles.SkillMatchContext{ProjectPath: dir, Workflow: l.GetWorkflow(), Tags: l.GetTags()})

	prompt := agentprofiles.InjectPreamble(skills, l.GetPrompt())

	if agentobserved.AgentOf([]string{prof.Binary}) != "" {
		protocol := agentprofiles.MissionProtocolContext{
			ProjectSlug: l.GetProject(), Cwd: dir, SpecID: l.GetSpecId(), Workflow: l.GetWorkflow(), Modules: l.GetModulesBlock(),
		}
		prompt = agentprofiles.InjectPreamble(agentprofiles.ComposeMissionContextPreamble(skills, protocol), l.GetPrompt())

		if len(prompt) > agentprofiles.MaxPromptBytes && protocol.Modules != "" {
			protocol.Modules = ""
			prompt = agentprofiles.InjectPreamble(agentprofiles.ComposeMissionContextPreamble(skills, protocol), l.GetPrompt())

			skipped = append(skipped, "the map of modules: the prompt has no room for it")
		}
	}

	_, argv, env, err := s.command(l, prompt)
	if err != nil {
		return agentruntime.LaunchRequest{}, nil, err
	}

	req := agentruntime.LaunchRequest{
		MissionID: l.GetMissionId(), Project: l.GetProject(), Cwd: dir, IdempotencyKey: cmp.Or(l.GetIdempotencyKey(), l.GetMissionId()),
		Command: argv, Env: env, Title: windowTitle(l),
	}

	// The hooks are the whole account's, so nothing is added to the command: only what
	// tells them which mission this is, and where the daemon listens.
	return agentobserved.ObserveLaunch(req, agentobserved.HookInjection{InkBin: s.launcher.InkBin, Socket: s.socket}), skipped, nil
}

func windowTitle(l *hostpb.Launch) string {
	if l.GetSpecId() != "" {
		return fmt.Sprintf("%s · %s (%s)", l.GetSpecId(), l.GetProject(), l.GetProfile())
	}

	return fmt.Sprintf("%s (%s)", l.GetProject(), l.GetProfile())
}
