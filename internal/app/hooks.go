package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deleteactivity"
	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/agents/recordactivity"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
)

const (
	claudeSettingsFile        = "claude-settings.json"
	piExtensionFile           = "pi-agentink-hook.js"
	runtimeNotifyMinInterval  = 400 * time.Millisecond
	eventMissionRuntimeUpdate = "MissionRuntimeUpdated"
)

// wireActivity builds the per-mission activity store and its slice (ADR 0016).
func (a *App) wireActivity() {
	a.activity = activitylog.New(a.cfg.DataDir)
	a.activityLive = httpapi.NewSSEBroker()
	a.recordChanges = recordchanges.New(recordchanges.Options{Activity: a.activity, Missions: a.missions, Workdir: a.missionWorkdir, Logger: a.logger})
	a.recordActivity = recordactivity.New(a.activity, recordactivity.Options{
		Bus:                a.bus,
		Missions:           a.missions,
		Ended:              a.expeditionEnded,
		Live:               a.activityLive,
		OnTelemetryChanged: a.notifyMissionRuntime,
		OnTurnEnd:          a.recordChanges.TurnEnded,
		Logger:             a.logger,
	})
	a.deleteActivity = deleteactivity.New(a.activity, deleteactivity.Options{Bus: a.bus, Missions: a.missions, Logger: a.logger})
}

type runtimeNotifyPending struct {
	project string
	at      time.Time
}

// notifyMissionRuntime publishes a throttled, SSE-only MissionRuntimeUpdated
// nudge when a running mission's active subagent or shell telemetry changes
// (never persisted to events.jsonl and bounded so bursts never flood SSE).
// Any update suppressed inside the 400ms window schedules a single trailing
// flush timer so final state transitions are never dropped (ADR 0023).
func (a *App) notifyMissionRuntime(missionID, project string, at time.Time) {
	if a.sse == nil || strings.TrimSpace(missionID) == "" {
		return
	}

	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	}

	if !a.tryAcquireRuntimeNotify(missionID, project, now, at) {
		return
	}

	a.publishMissionRuntimeSSE(missionID, project, now, at)
}

func (a *App) tryAcquireRuntimeNotify(missionID, project string, now, at time.Time) bool {
	a.runtimeNotifyMu.Lock()
	defer a.runtimeNotifyMu.Unlock()

	if a.runtimeNotifyClosed {
		return false
	}

	if a.runtimeNotified == nil {
		a.runtimeNotified = map[string]time.Time{}
	}

	if last, ok := a.runtimeNotified[missionID]; ok && now.Sub(last) < runtimeNotifyMinInterval {
		a.scheduleMissionRuntimeFlushLocked(missionID, project, now, at, last)

		return false
	}

	if t, ok := a.runtimeNotifyTimers[missionID]; ok {
		t.Stop()
		delete(a.runtimeNotifyTimers, missionID)
	}

	delete(a.runtimeNotifyPending, missionID)
	a.runtimeNotified[missionID] = now
	a.pruneRuntimeNotifiedLocked(now)

	return true
}

func (a *App) scheduleMissionRuntimeFlushLocked(missionID, project string, now, at, last time.Time) {
	if a.runtimeNotifyPending == nil {
		a.runtimeNotifyPending = map[string]runtimeNotifyPending{}
	}

	if a.runtimeNotifyTimers == nil {
		a.runtimeNotifyTimers = map[string]*time.Timer{}
	}

	a.runtimeNotifyPending[missionID] = runtimeNotifyPending{project: project, at: at.UTC()}

	if _, scheduled := a.runtimeNotifyTimers[missionID]; !scheduled {
		wait := max(runtimeNotifyMinInterval-now.Sub(last), time.Millisecond)
		a.runtimeNotifyTimers[missionID] = time.AfterFunc(wait, func() {
			a.flushMissionRuntime(missionID)
		})
	}
}

func (a *App) pruneRuntimeNotifiedLocked(now time.Time) {
	if len(a.runtimeNotified) <= 256 {
		return
	}

	for id, ts := range a.runtimeNotified {
		if now.Sub(ts) > time.Minute {
			delete(a.runtimeNotified, id)
		}
	}
}

func (a *App) flushMissionRuntime(missionID string) {
	a.runtimeNotifyMu.Lock()
	if a.runtimeNotifyClosed {
		a.runtimeNotifyMu.Unlock()

		return
	}

	delete(a.runtimeNotifyTimers, missionID)

	pending, ok := a.runtimeNotifyPending[missionID]
	delete(a.runtimeNotifyPending, missionID)

	if !ok {
		a.runtimeNotifyMu.Unlock()

		return
	}

	now := time.Now().UTC()
	a.runtimeNotified[missionID] = now
	a.runtimeNotifyMu.Unlock()

	a.publishMissionRuntimeSSE(missionID, pending.project, now, pending.at)
}

func (a *App) publishMissionRuntimeSSE(missionID, project string, now, at time.Time) {
	if a.sse == nil {
		return
	}

	a.sse.Publish(api.EventStreamMessage{
		ID:      eventlog.NewID(now),
		Type:    eventMissionRuntimeUpdate,
		Project: agentsdomain.StreamProject(project),
		Subject: "mission/" + missionID,
		At:      at.UTC(),
	})
}

func (a *App) closeRuntimeNotify() {
	a.runtimeNotifyMu.Lock()
	defer a.runtimeNotifyMu.Unlock()

	a.runtimeNotifyClosed = true

	for id, t := range a.runtimeNotifyTimers {
		t.Stop()
		delete(a.runtimeNotifyTimers, id)
	}

	clear(a.runtimeNotifyPending)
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

// activityRoutes: agents post over the Unix socket only; the timeline is
// read on the socket and, on TCP, only behind LocalLaunchGuard, because it
// holds full tool inputs and results.
func (a *App) activityRoutes() {
	read := http.HandlerFunc(a.recordActivity.ServeRead)
	stream := http.HandlerFunc(a.serveActivityStream)

	a.mux.Handle("POST /v1/missions/{id}/activity", a.recordActivity)
	a.mux.Handle("GET /v1/missions/{id}/activity", read)
	a.mux.Handle("GET /v1/missions/{id}/activity/stream", stream)
	a.mux.Handle("DELETE /v1/missions/{id}/activity", a.deleteActivity)

	guard := func(h http.Handler) http.Handler { return httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h) }
	a.webMux.Handle("GET /v1/missions/{id}/activity", guard(read))
	a.webMux.Handle("GET /v1/missions/{id}/activity/stream", guard(stream))
	a.webMux.Handle("DELETE /v1/missions/{id}/activity", guard(a.deleteActivity))
}

// serveActivityStream is GET /v1/missions/{id}/activity/stream: the
// activity broker, apart from the main stream, narrowed to one run. Each
// event is a nudge (the record's seq); the timeline reads it through GET.
func (a *App) serveActivityStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !activitylog.ValidID(id) {
		httpapi.WriteError(w, http.StatusBadRequest, activitylog.ErrBadID)

		return
	}

	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = url.Values{"subject": {"mission/" + id}}.Encode()
	a.activityLive.ServeHTTP(w, r2)
}

// observe wraps the live runtime so claude, agy, and pi missions and
// expeditions report their activity. Without an `ink` binary to run, or when
// the hooks file cannot be written, missions launch as before and the log says
// why.
func (a *App) observe(rt agentsdomain.Runtime) agentsdomain.Runtime {
	ink := a.inkBin()
	if ink == "" {
		a.logger.Warn("mission activity off: no ink binary (set AGENTINK_BIN)")

		return rt
	}

	settings, err := writeHooksFile(filepath.Join(a.cfg.DataDir, "hooks", claudeSettingsFile), agentsdomain.ClaudeHookSettings())
	if err != nil {
		a.logger.Warn("mission activity off for claude: hooks file", "err", err)

		settings = ""
	}

	piExt, err := writeHooksFile(filepath.Join(a.cfg.DataDir, "hooks", piExtensionFile), agentsdomain.PiHookExtension())
	if err != nil {
		a.logger.Warn("mission activity off for pi: hooks extension", "err", err)

		piExt = ""
	}

	return agentsdomain.NewObservedRuntime(rt, agentsdomain.HookInjection{
		InkBin:         ink,
		Socket:         a.cfg.SocketPath,
		ClaudeSettings: settings,
		PiExtension:    piExt,
		PrepareAgy:     a.prepareAgy,
	})
}

// inkBin is AGENTINK_BIN, else the `ink` beside inkd, else `ink` on PATH.
func (a *App) inkBin() string {
	if a.cfg.InkBin != "" {
		return a.cfg.InkBin
	}

	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "ink")
		if info, err := os.Stat(sibling); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return sibling
		}
	}

	if p, err := exec.LookPath("ink"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}

	return ""
}

// writeHooksFile writes content at p (0600) unless it is already there byte
// for byte, and returns p.
func writeHooksFile(p string, content []byte) (string, error) {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, content) { //nolint:gosec // p is under the hub's data dir
		return p, nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("app: read %s: %w", p, err)
	}

	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", fmt.Errorf("app: hooks dir: %w", err)
	}

	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return "", fmt.Errorf("app: write %s: %w", tmp, err)
	}

	if err := os.Rename(tmp, p); err != nil {
		return "", fmt.Errorf("app: rename %s: %w", p, err)
	}

	return p, nil
}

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

// agyHooksPath is agy's workspace hooks file, relative to the launch's cwd.
var agyHooksPath = filepath.Join(".agents", "hooks.json")

// errForeignAgyHooks: the workspace already has a hooks.json the hub did not
// write; it is left alone and the mission runs without a timeline.
var errForeignAgyHooks = errors.New("agy hooks: .agents/hooks.json exists and is not the hub's; left as it is")

// prepareAgy is HookInjection.PrepareAgy: write the file, log a failure.
func (a *App) prepareAgy(cwd string) {
	if err := ensureAgyHooks(cwd); err != nil {
		a.logger.Warn("mission activity off for this agy run", slog.Any("err", err))
	}
}

// ensureAgyHooks writes `<cwd>/.agents/hooks.json` for agy (DP3 A) unless it
// is there already, never over a file the hub did not write, and lists it in
// the repository's info/exclude so it stays out of git status. A folder in
// no repository gets the file alone.
func ensureAgyHooks(cwd string) error {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return fmt.Errorf("agy hooks: cwd %q is not absolute", cwd)
	}

	want := agentsdomain.AgyHookFile()
	path := filepath.Join(cwd, agyHooksPath)

	switch have, err := os.ReadFile(path); { //nolint:gosec // the launch's own cwd
	case err == nil && !bytes.Equal(have, want):
		if !agentsdomain.IsHubManagedAgyHooksFile(have) {
			return errForeignAgyHooks
		}
	case errors.Is(err, fs.ErrNotExist):
		if err := writeNewFile(path, want); err != nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("agy hooks: %w", err)
	}

	return excludeFromGit(cwd, agyHooksPath)
}

// writeNewFile creates path with b; an existing file is never replaced.
func writeNewFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a project folder, read by agy
		return fmt.Errorf("agy hooks: %w", err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // project config agy reads, no secret in it
	if err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	_, werr := f.Write(b)

	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	return nil
}

// excludeFromGit adds rel (relative to dir) to the info/exclude of the
// repository dir is in, once. It reads .git itself, so no git binary runs:
// a .git folder is a checkout; a .git file names a worktree's gitdir, whose
// commondir holds the shared info/exclude.
func excludeFromGit(dir, rel string) error {
	root, gitDir, ok := findGitDir(dir)
	if !ok {
		return nil
	}

	prefix, err := filepath.Rel(root, dir)
	if err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	line := "/" + filepath.ToSlash(filepath.Join(prefix, rel))
	exclude := filepath.Join(gitDir, "info", "exclude")

	have, err := os.ReadFile(exclude) //nolint:gosec // the repository's own exclude file
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("agy hooks: %w", err)
	}

	if slices.Contains(strings.Split(string(have), "\n"), line) {
		return nil
	}

	if len(have) > 0 && !bytes.HasSuffix(have, []byte("\n")) {
		line = "\n" + line
	}

	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil { //nolint:gosec // git's own folder
		return fmt.Errorf("agy hooks: %w", err)
	}

	f, err := os.OpenFile(exclude, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644) //nolint:gosec // git's own exclude file
	if err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	_, werr := f.WriteString(line + "\n")

	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}

	return nil
}

// findGitDir walks up from dir to the repository root and returns the
// folder whose info/exclude git reads.
func findGitDir(dir string) (root, gitDir string, ok bool) {
	for d := dir; ; d = filepath.Dir(d) {
		dotGit := filepath.Join(d, ".git")

		info, err := os.Stat(dotGit)
		if err == nil && info.IsDir() {
			return d, dotGit, true
		}

		if err == nil {
			if common, ok := worktreeCommonDir(dotGit); ok {
				return d, common, true
			}

			return "", "", false
		}

		if filepath.Dir(d) == d {
			return "", "", false
		}
	}
}

// worktreeCommonDir reads a worktree's `.git` file (`gitdir: <path>`) and
// that gitdir's commondir.
func worktreeCommonDir(dotGit string) (string, bool) {
	b, err := os.ReadFile(dotGit) //nolint:gosec // the repository's own .git file
	if err != nil {
		return "", false
	}

	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "", false
	}

	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(filepath.Dir(dotGit), gitdir)
	}

	c, err := os.ReadFile(filepath.Join(gitdir, "commondir")) //nolint:gosec // git's own file
	if err != nil {
		return gitdir, true
	}

	common := strings.TrimSpace(string(c))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitdir, common)
	}

	return filepath.Clean(common), true
}
