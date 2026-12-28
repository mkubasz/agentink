package app

import (
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/app/knowledgebridge"
	knowledgedomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	knowledgereport "github.com/mkubasz/agentink/internal/knowledge/domain/report"
	knowledgemanage "github.com/mkubasz/agentink/internal/knowledge/manage"
	knowledgemodule "github.com/mkubasz/agentink/internal/knowledge/module"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/config"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

func (a *App) initKnowledge() error {
	store, err := knowledgedomain.OpenStore(filepath.Join(a.cfg.DataDir, "decision-graph.jsonl"))
	if err != nil {
		return err
	}

	reportStore, err := knowledgereport.OpenReportStore(filepath.Join(a.cfg.DataDir, "business-reports.jsonl"))
	if err != nil {
		return err
	}

	scoutReports := scoutdomain.NewReportStore(a.cfg.DataDir)

	a.knowledgeStore = store
	a.knowledgeHandler = knowledgemanage.New(knowledgemanage.Options{
		Store:       store,
		ReportStore: reportStore,
		Duck:        a.duck,
		Completer: knowledgebridge.StewardCompleter{
			Vault:   a.stewardVault,
			WorkDir: a.cfg.DataDir,
		},
		GetProject: func(slug string) (knowledgemanage.ProjectInfo, bool) {
			p, err := a.registry.Get(slug)
			if err != nil {
				return knowledgemanage.ProjectInfo{}, false
			}

			return knowledgemanage.ProjectInfo{Slug: p.Slug, Name: p.Name, Path: p.Path}, true
		},
		ListProject: func() []knowledgemanage.ProjectInfo {
			all := a.registry.List()
			out := make([]knowledgemanage.ProjectInfo, 0, len(all))

			for _, p := range all {
				out = append(out, knowledgemanage.ProjectInfo{Slug: p.Slug, Name: p.Name, Path: p.Path})
			}

			return out
		},
		ListPlans: func(project string) []api.PlanView {
			return a.specstore.ListPlans(project)
		},
		ListSpecs: func(project string) []api.SpecSummary {
			return a.specstore.ListSpecs(specdomain.SpecFilter{Project: project, IncludeArchived: true})
		},
		GetMission: a.missions.Get,
		ListMissions: func(project string) []api.MissionView {
			return a.missions.List(mission.Filter{Project: project})
		},
		GetMissionActivity: func(missionID string) []api.MissionActivity {
			if a.activity == nil || strings.TrimSpace(missionID) == "" {
				return nil
			}

			recs, err := a.activity.All(missionID)
			if err != nil {
				return nil
			}

			return recs
		},
		GetScout: func(id string) (api.ScoutExpedition, string, bool) {
			if a.scoutExps == nil {
				return api.ScoutExpedition{}, "", false
			}

			exp, ok := a.scoutExps.Get(id)
			if !ok {
				return api.ScoutExpedition{}, "", false
			}

			repMD, _, _ := scoutReports.Load(id)

			return exp, repMD, true
		},
		ListScouts: func(project string) []api.ScoutExpedition {
			if a.scoutExps == nil {
				return nil
			}

			return a.scoutExps.List(scoutdomain.ExpeditionFilter{Project: project})
		},
	})

	a.knowledgeAuto = knowledgebridge.NewAutoWorker(a.knowledgeHandler, a.stewardVault, a.sse, a.logger, a.knowledgeAutoMode())
	a.knowledgeModule = knowledgemodule.New(knowledgemodule.Deps{
		Handler:    a.knowledgeHandler,
		Guard:      a.launchGuard,
		Auto:       a.knowledgeAuto,
		AutoEvents: []string{mission.EventMissionFinished, specdomain.EventSpecChanged},
	})

	return nil
}

func (a *App) knowledgeAutoMode() string {
	if a.cfg.StewardOffline {
		return "heuristic"
	}

	if !a.cfg.EnableAgentLaunch && (a.cfg.HTTPListen == "" || a.cfg.HTTPListen == config.HTTPOff) {
		return "heuristic"
	}

	return "auto"
}
