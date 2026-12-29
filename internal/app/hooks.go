package app

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deleteactivity"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/app/hookfiles"
	"github.com/mkubasz/agentink/internal/app/resume"
	"github.com/mkubasz/agentink/internal/app/workspace"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
)

const (
	claudeSettingsFile = "claude-settings.json"
	piExtensionFile    = "pi-agentink-hook.js"
)

// wireActivity builds the per-mission activity store and its slice (ADR 0016).
func (a *App) wireActivity() {
	a.activity = activitylog.New(a.profilePaths.Dir())
	a.workspace.Attach(workspace.Deps{
		DataDir: a.profilePaths.Dir(), Registry: a.registry, Modules: a.modules, Missions: a.missions, Reviews: a.reviews,
		Activity: a.activity, Specs: a.specstore, Logger: a.logger,
	})
	a.activityLive = httpapi.NewSSEBroker()
	a.resume.Attach(resume.Deps{Missions: a.missions, Activity: a.activity, Duck: a.duck, Specs: a.specstore, Logger: a.logger, CanRetry: a.canRetryDelivery})
	a.recordChanges = recordchanges.New(recordchanges.Options{Activity: a.activity, Missions: a.missions, Workdir: a.workspace.MissionWorkdir, Logger: a.logger})
	a.workspace.UseRecordChanges(a.recordChanges)
	a.recordActivity = recordactivity.New(a.activity, recordactivity.Options{
		Bus:                a.bus,
		Missions:           a.missions,
		Ended:              a.expeditionEnded,
		Live:               a.activityLive,
		OnTelemetryChanged: a.runtimeNotify.Notify,
		OnTurnEnd:          a.recordChanges.TurnEnded,
		Logger:             a.logger,
	})
	a.deleteActivity = deleteactivity.New(a.activity, deleteactivity.Options{Bus: a.bus, Missions: a.missions, Logger: a.logger})
}

// hydrateRunningMissionTelemetry replays saved activity logs for currently
// active missions on hub startup so subagent and background shell counts survive
// restarts.
func (a *App) hydrateRunningMissionTelemetry() {
	if a.missions == nil || a.activity == nil {
		return
	}

	for _, m := range a.missions.Active() {
		recs, err := a.activity.All(m.MissionID)
		if err != nil {
			continue
		}

		a.missions.HydrateActivityTelemetry(m.MissionID, recs)
	}
}

// expeditionEnded reports when a terminal expedition ended: agy sends no
// session_end, so its timeline shows ended from its status (ADR 0016).
func (a *App) expeditionEnded(id string) (time.Time, bool) {
	exp, ok := a.scoutExps.Get(id)
	if !ok {
		return time.Time{}, false
	}

	switch exp.Status {
	case scoutdomain.StatusDone, scoutdomain.StatusStopped, scoutdomain.StatusFailed:
		if exp.FinishedAt != nil {
			return *exp.FinishedAt, true
		}

		return exp.UpdatedAt, true
	default:
		return time.Time{}, false
	}
}

// observe wraps the live runtime so claude, agy, and pi missions and
// expeditions report their activity. Without an `agentink-cli` binary to run, or when
// the hooks file cannot be written, missions launch as before and the log says
// why.
func (a *App) observe(rt runtime.Runtime) runtime.Runtime {
	ink := a.inkBin()
	if ink == "" {
		a.logger.Warn("mission activity off: no agentink-cli binary (set AGENTINK_BIN)")

		return rt
	}

	settings, err := hookfiles.Write(filepath.Join(a.instancePaths.Hooks(), claudeSettingsFile), observed.ClaudeHookSettings())
	if err != nil {
		a.logger.Warn("mission activity off for claude: hooks file", "err", err)

		settings = ""
	}

	piExt, err := hookfiles.Write(filepath.Join(a.instancePaths.Hooks(), piExtensionFile), observed.PiHookExtension())
	if err != nil {
		a.logger.Warn("mission activity off for pi: hooks extension", "err", err)

		piExt = ""
	}

	return observed.NewObservedRuntime(rt, observed.HookInjection{
		InkBin:         ink,
		Socket:         a.cfg.SocketPath,
		ClaudeSettings: settings,
		PiExtension:    piExt,
		PrepareAgy:     a.prepareAgy,
	})
}

// inkBin is AGENTINK_BIN, else the `agentink-cli` beside agentinkd, else `agentink-cli` on PATH.
func (a *App) inkBin() string { return hookfiles.InkBin(a.cfg.InkBin) }

// markHub writes hub_stopped or hub_started into every live run's timeline
// (AQ4 A). A failure is logged, not returned: a timeline marker never stops
// the hub from starting or closing.
func (a *App) markHub(kind string) {
	if a.recordActivity == nil {
		return
	}

	if err := a.recordActivity.MarkHub(kind, time.Now()); err != nil {
		a.logger.Warn("activity: hub marker", slog.String("kind", kind), slog.Any("err", err))
	}
}

// prepareAgy is HookInjection.PrepareAgy: write the file, log a failure.
func (a *App) prepareAgy(cwd string) {
	if err := observed.EnsureAgyHooks(cwd); err != nil {
		a.logger.Warn("mission activity off for this agy run", slog.Any("err", err))
	}
}
