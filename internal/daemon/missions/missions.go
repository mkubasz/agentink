// Package missions runs the hub's mission commands on a registered machine:
// launch, stop, input and wake through Rex, the record of each mission on the
// disk, and the check that its agent still runs (ADR 0022).
package missions

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/projects"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	kindMission = "mission"

	noteCloning   = "cloning"
	notePreparing = "preparing the folder"

	missionExt = ".json"

	// keepMissions is how many ended missions stay known: their last hooks come late.
	keepMissions = 1000

	defaultPoll = 3 * time.Second

	// defaultAdopt is how long a resumed session may wait for a hook to name it.
	defaultAdopt = 2 * time.Minute
)

var (
	errOwnLimit   = errors.New("it runs as many missions as it may")
	errSpecBusy   = errors.New("the spec has a mission there already")
	errStopped    = errors.New("the mission was stopped before it started")
	errNotRunning = errors.New("the mission does not run there")
	errNotHeard   = errors.New("the agent's session goes on in a new program that no hook has named yet")
)

// Launcher is what the daemon runs missions with. All of it is this machine's own:
// nothing in it came from the hub.
type Launcher struct {
	Runtime  agentruntime.Runtime // nil refuses every command
	Profiles *agentprofiles.ProfilesCatalog
	Skills   *agentprofiles.SkillsCatalog
	InkBin   string        // the `agentink-cli` that the account's hooks run
	Poll     time.Duration // how often Rex is asked about live missions; 0 is 3 s
	Adopt    time.Duration // how long a resumed session may wait for a hook to name it; 0 is 2 min
	Machine  Machine       // who a process is; nil is this system's own
}

// Record is what the disk knows of a mission here.
type Record struct {
	ID          string                     `json:"id"`
	Project     string                     `json:"project,omitempty"`
	SpecID      string                     `json:"spec_id,omitempty"`
	Workflow    string                     `json:"workflow,omitempty"`
	Profile     string                     `json:"profile,omitempty"`
	Model       string                     `json:"model,omitempty"`
	Effort      string                     `json:"effort,omitempty"`
	Status      string                     `json:"status"`
	Note        string                     `json:"note,omitempty"`
	Reason      string                     `json:"reason,omitempty"`
	ExitCode    *int                       `json:"exit_code,omitempty"`
	Dir         string                     `json:"dir,omitempty"`
	StartCommit string                     `json:"start_commit,omitempty"`
	Skipped     []string                   `json:"skipped,omitempty"`
	Asked       bool                       `json:"asked,omitempty"` // Rex was asked for the agent, so there may be one
	Handle      *agentruntime.LaunchHandle `json:"handle,omitempty"`
	Program     *program                   `json:"program,omitempty"` // who the agent is: a pane is not the program
	Report      *hostpb.Seq                `json:"report,omitempty"`  // the spool's last item about it
	Created     time.Time                  `json:"created"`
	Changed     time.Time                  `json:"changed"`
	Told        bool                       `json:"told,omitempty"` // the spool has this state
}

// Live is true while the mission launches or runs.
func (r *Record) Live() bool {
	return r.Status == agentmission.MissionStatusLaunching || r.Status == agentmission.MissionStatusRunning
}

// Mission is a mission in memory: its record and what moves it on.
type Mission struct {
	changing    sync.Mutex              // held by the one who moves the mission on
	identifying atomic.Bool             // its launch still asks Rex for the program: a look leaves it
	heard       atomic.Pointer[lineage] // whom a hook came from, until the mission is free to take it

	unnamed time.Time // since when its pane holds a session no hook named; guarded by changing

	// Guarded by missions.mu.
	rec      Record
	quit     context.CancelFunc // ends the preparing; nil when there is none
	stop     bool               // asked to end while it was being prepared
	restored bool               // read from the disk and not looked at since
}

// Manager runs the hub's commands about missions (ADR 0022). A mission's record
// changes first on the disk and then goes into the spool, so a crash in between
// repeats a report and loses none.
type Manager struct {
	dir      string
	socket   string
	limit    int
	launcher Launcher
	projects *projects.Registry
	spool    *spool.Spool
	now      func() time.Time
	logger   *slog.Logger
	onEnd    func(Record)

	mu  sync.Mutex
	all map[string]*Mission
}

// Config wires the missions of a machine.
type Config struct {
	Socket   string
	Limit    int
	Launcher Launcher
	Projects *projects.Registry
	Spool    *spool.Spool
	Now      func() time.Time
	Logger   *slog.Logger
	OnEnd    func(Record) // after a mission's end is stored; nil is nothing
}

// Open reads the missions of the processes before this one.
func Open(c Config, dataDir string) (*Manager, error) {
	m := &Manager{
		socket: c.Socket, limit: c.Limit, launcher: c.Launcher, projects: c.Projects, spool: c.Spool, now: c.Now, logger: c.Logger, onEnd: c.OnEnd,
	}
	m.dir, m.all = filepath.Join(dataDir, "host", "missions"), map[string]*Mission{}

	names, err := filepath.Glob(filepath.Join(m.dir, "*"+missionExt))
	if err != nil {
		return nil, fmt.Errorf("daemon: missions: %w", err)
	}

	for _, name := range names {
		raw, err := os.ReadFile(name) //nolint:gosec // in the daemon's own data directory
		if err != nil {
			return nil, fmt.Errorf("daemon: missions: %w", err)
		}

		var rec Record
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("daemon: %s: %w", name, err)
		}

		switch {
		case rec.Status == agentmission.MissionStatusLaunching && !rec.Asked:
			// Rex was never asked, so no agent runs and none will.
			rec.Status, rec.Note, rec.Told = agentmission.MissionStatusFailed, "", false
			rec.Reason = "the daemon stopped while it prepared the mission"
		case rec.Status == agentmission.MissionStatusLaunching && rec.Handle == nil && rec.Note != agentruntime.HostNoteUncertain:
			// Rex was asked and never answered: there may be an agent, and nobody can say.
			rec.Note, rec.Told = agentruntime.HostNoteUncertain, false
		}

		m.all[rec.ID] = &Mission{rec: rec, restored: rec.Live()}
	}

	return m, nil
}

// Execute runs one command of the hub.
func (s *Manager) Execute(ctx context.Context, c *hostpb.Command) ledger.Outcome {
	switch b := c.GetBody().(type) {
	case *hostpb.Command_Launch:
		return s.launch(ctx, b.Launch)
	case *hostpb.Command_Stop:
		return s.stopMission(ctx, b.Stop)
	case *hostpb.Command_Input:
		return s.input(ctx, b.Input)
	default:
		return ledger.Outcome{State: ledger.StateRefused, Reason: "this version of the daemon cannot do that"}
	}
}

func (s *Manager) launch(ctx context.Context, l *hostpb.Launch) ledger.Outcome {
	// Before anything is loaded or made: an unknown profile leaves nothing behind.
	if _, _, _, err := s.command(l, l.GetPrompt()); err != nil {
		return ledger.Refused(err)
	}

	preparing, quit := context.WithCancel(ctx)
	defer quit()

	m, err := s.reserve(l, quit)
	if errors.Is(err, errStopped) {
		return s.stoppedBefore(l.GetMissionId())
	}

	if err != nil {
		return ledger.Refused(err)
	}

	defer m.changing.Unlock()

	req, err := s.prepare(preparing, m, l)

	var boot string
	if err == nil {
		boot, err = s.machine().Boot(ctx)
	}

	if err == nil {
		err = s.commit(m, boot)
	}

	if err != nil {
		return s.giveUp(ctx, m, err)
	}

	handle, err := s.launcher.Runtime.Launch(ctx, req)

	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// Rex may have made the pane: the mission is uncertain until a Stop settles it.
		s.change(m, func(r *Record) { r.Note = agentruntime.HostNoteUncertain })

		return ledger.Outcome{State: ledger.StateUncertain, Reason: "Rex did not answer: " + err.Error()}
	case err != nil:
		return s.giveUp(ctx, m, err)
	}

	if err := s.Keep(m, func(r *Record) { r.Handle = &handle }); err != nil {
		s.logger.Error("the pane of a mission is not stored", slog.String("mission", l.GetMissionId()), slog.Any("error", err))
	}

	return s.identify(ctx, m)
}

// stoppedBefore answers a launch that came after its stop. The stop did what the
// owner wanted, so nothing is refused; the hub hears once more how the mission is.
func (s *Manager) stoppedBefore(id string) ledger.Outcome {
	m := s.Find(id)
	if m == nil {
		return ledger.Refused(errStopped)
	}

	m.changing.Lock()
	defer m.changing.Unlock()

	s.change(m, func(*Record) {})

	return ledger.Outcome{State: ledger.StateDone}
}

// reserve takes a place under the limit and returns the mission with its changing
// lock held. The hub counts too, but by what it heard last.
func (s *Manager) reserve(l *hostpb.Launch, quit context.CancelFunc) (*Mission, error) {
	if !projects.ValidName(l.GetMissionId()) || !projects.ValidName(l.GetProject()) || !projects.ValidName(dirName(l)) {
		return nil, projects.ErrBadName
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if m, ok := s.all[l.GetMissionId()]; ok {
		if m.rec.Status == agentmission.MissionStatusStopped {
			return nil, errStopped
		}

		return nil, fmt.Errorf("the mission is there already: %s", m.rec.Status)
	}

	live := 0

	for _, m := range s.all {
		if !m.rec.Live() {
			continue
		}

		if live++; l.GetSpecId() != "" && m.rec.Project == l.GetProject() && strings.EqualFold(m.rec.SpecID, l.GetSpecId()) {
			return nil, errSpecBusy
		}
	}

	if live >= s.limit {
		return nil, fmt.Errorf("%w: %d", errOwnLimit, s.limit)
	}

	now := s.now().UTC()
	m := &Mission{quit: quit, rec: Record{
		ID: l.GetMissionId(), Project: l.GetProject(), SpecID: l.GetSpecId(), Workflow: l.GetWorkflow(), Profile: l.GetProfile(),
		Model: l.GetModel(), Effort: l.GetEffort(), Status: agentmission.MissionStatusLaunching, Created: now, Changed: now, Told: true,
	}}

	if err := s.write(&m.rec); err != nil {
		return nil, err
	}

	m.changing.Lock()

	s.all[m.rec.ID] = m
	s.trim()

	return m, nil
}

func dirName(l *hostpb.Launch) string { return cmp.Or(l.GetSpecId(), l.GetMissionId()) }

// prepare makes the directory, then composes the brief and the command for it.
func (s *Manager) prepare(ctx context.Context, m *Mission, l *hostpb.Launch) (agentruntime.LaunchRequest, error) {
	note := notePreparing
	if !projects.IsRepo(s.projects.Dir(l.GetProject())) {
		note = noteCloning
	}

	s.change(m, func(r *Record) { r.Note = note })

	free, err := s.projects.Take(ctx, l.GetProject())
	if err != nil {
		return agentruntime.LaunchRequest{}, err
	}
	defer free()

	repo, err := s.projects.AddLocked(ctx, l.GetProject(), "", l.GetOriginUrl())
	if err != nil {
		return agentruntime.LaunchRequest{}, err
	}

	if note == noteCloning {
		s.change(m, func(r *Record) { r.Note = notePreparing })
	}

	if err := projects.Author(ctx, repo, l.GetAuthorName(), l.GetAuthorEmail()); err != nil {
		return agentruntime.LaunchRequest{}, err
	}

	w, err := s.projects.Worktree(ctx, repo, dirName(l))
	if err != nil {
		return agentruntime.LaunchRequest{}, err
	}

	req, skipped, err := s.compose(l, w.Dir)
	if err != nil {
		return agentruntime.LaunchRequest{}, err
	}

	s.mu.Lock()
	m.rec.Dir, m.rec.StartCommit, m.rec.Skipped = w.Dir, w.Start, skipped
	s.mu.Unlock()

	return req, nil
}

// commit is the point of no return: a stop that came before it finds no agent, one
// that comes after it waits for the agent and ends it.
func (s *Manager) commit(m *Mission, boot string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if m.stop {
		return errStopped
	}

	m.quit, m.rec.Asked, m.rec.Program = nil, true, &program{Boot: boot}

	return s.write(&m.rec)
}

// Keep changes the disk only: the hub hears nothing new.
func (s *Manager) Keep(m *Mission, do func(*Record)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	do(&m.rec)

	return s.write(&m.rec)
}

// giveUp ends a mission that has no agent.
func (s *Manager) giveUp(ctx context.Context, m *Mission, why error) ledger.Outcome {
	s.mu.Lock()
	stopped := m.stop
	s.mu.Unlock()

	if stopped {
		s.End(m, agentmission.MissionStatusStopped, "", nil)

		return ledger.Outcome{State: ledger.StateDone}
	}

	if ctx.Err() != nil {
		why = errors.New("the daemon stopped while it prepared the mission")
	}

	s.End(m, agentmission.MissionStatusFailed, why.Error(), nil)

	return ledger.Refused(why)
}

// stopMission ends the agent, or sees to it that none starts. A mission that this
// machine does not know becomes a stopped one, so that its launch, when it comes
// late, finds it.
func (s *Manager) stopMission(ctx context.Context, c *hostpb.Stop) ledger.Outcome {
	if !projects.ValidName(c.GetMissionId()) {
		return ledger.Refused(projects.ErrBadName)
	}

	m := s.askToStop(c)

	m.changing.Lock()
	defer m.changing.Unlock()

	rec := s.RecordOf(m)

	switch {
	case !rec.Live():
		s.change(m, func(*Record) {}) // said again: the hub asked because it does not know
	case rec.Handle == nil && rec.Asked:
		return s.stopLost(ctx, m, rec)
	case rec.Handle == nil:
		s.End(m, agentmission.MissionStatusStopped, "", nil)
	case !rec.Program.known():
		return s.stopUnknown(ctx, m, rec)
	default:
		// The pane closes whatever is in it now.
		if err := s.launcher.Runtime.Stop(ctx, *rec.Handle); err != nil {
			return ledger.Refused(err)
		}

		s.End(m, agentmission.MissionStatusStopped, "", nil)
	}

	return ledger.Outcome{State: ledger.StateDone}
}

// stopLost ends a mission whose launch Rex never answered: Rex is asked for the
// pane it may have made all the same, and that pane is closed. Called stopped
// without asking, the mission would free its directory for a second agent.
func (s *Manager) stopLost(ctx context.Context, m *Mission, rec Record) ledger.Outcome {
	if s.restarted(ctx, m, rec) {
		return ledger.Outcome{State: ledger.StateDone}
	}

	finder, ok := s.launcher.Runtime.(agentruntime.PaneFinder)
	if !ok {
		return ledger.Refused(errors.New(reasonNeverHeard))
	}

	handle, found, err := finder.FindPane(ctx, agentruntime.LaunchRequest{
		MissionID: rec.ID, Project: rec.Project, Cwd: rec.Dir,
		Title: windowTitle(&hostpb.Launch{Project: rec.Project, SpecId: rec.SpecID, Profile: rec.Profile}),
	}, s.others(rec.ID))
	if err != nil {
		return ledger.Refused(err)
	}

	if !found {
		s.End(m, agentmission.MissionStatusStopped, reasonRexForgot, nil)

		return ledger.Outcome{State: ledger.StateDone}
	}

	if err := s.launcher.Runtime.Stop(ctx, handle); err != nil {
		return ledger.Refused(err)
	}

	s.End(m, agentmission.MissionStatusStopped, "", nil)

	return ledger.Outcome{State: ledger.StateDone}
}

// others are what is known of the other missions, live or ended: a mission without
// a spec has the same label as its project's others, yet none of their panes is its
// own (Rex never gives a block id twice). A program in the directory of one whose
// pane is not known is that one's; one whose pane is known may have a neighbour's
// agent in its directory, so its directory says nothing.
func (s *Manager) others(id string) agentruntime.OtherPanes {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out agentruntime.OtherPanes

	for other, m := range s.all {
		if other == id {
			continue
		}

		switch {
		case m.rec.Handle != nil:
			out.Handles = append(out.Handles, *m.rec.Handle)
		case m.rec.Dir != "":
			out.Dirs = append(out.Dirs, m.rec.Dir)
		}
	}

	return out
}

// stopUnknown ends a mission whose program was never known: Rex is asked about its
// pane first, and a pane it does not know is nothing to close.
func (s *Manager) stopUnknown(ctx context.Context, m *Mission, rec Record) ledger.Outcome {
	res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)
	if err != nil {
		return ledger.Refused(err)
	}

	if res.State == agentruntime.InspectMissing {
		s.End(m, agentmission.MissionStatusStopped, reasonRexForgot, nil)

		return ledger.Outcome{State: ledger.StateDone}
	}

	if err := s.launcher.Runtime.Stop(ctx, *rec.Handle); err != nil {
		return ledger.Refused(err)
	}

	s.End(m, agentmission.MissionStatusStopped, "", nil)

	return ledger.Outcome{State: ledger.StateDone}
}

func (s *Manager) askToStop(c *hostpb.Stop) *Mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, ok := s.all[c.GetMissionId()]
	if !ok {
		now := s.now().UTC()
		m = &Mission{rec: Record{
			ID: c.GetMissionId(), Project: c.GetProject(), Status: agentmission.MissionStatusStopped, Reason: "this machine does not know the mission", Created: now, Changed: now,
		}}
		s.all[c.GetMissionId()] = m
	}

	if m.quit != nil {
		m.stop = true
		m.quit()
	}

	return m
}

func (s *Manager) input(ctx context.Context, c *hostpb.Input) ledger.Outcome {
	if c.GetKey() == "" {
		return s.typeInto(ctx, c.GetMissionId(), func(h agentruntime.LaunchHandle) error {
			return s.launcher.Runtime.SendInput(ctx, h, c.GetText())
		})
	}

	keys, ok := s.launcher.Runtime.(agentruntime.KeySender)
	if !ok {
		return ledger.Refused(agentruntime.ErrUnsupportedOp)
	}

	return s.typeInto(ctx, c.GetMissionId(), func(h agentruntime.LaunchHandle) error { return keys.SendKey(ctx, h, c.GetKey()) })
}

// Wake types the prompt that tells the mission's agent its answers are there.
func (s *Manager) Wake(ctx context.Context, mission, prompt string) ledger.Outcome {
	if s.launcher.Runtime == nil {
		return ledger.Refused(errNotRunning)
	}

	return s.typeInto(ctx, mission, func(h agentruntime.LaunchHandle) error { return s.launcher.Runtime.SendInput(ctx, h, prompt) })
}

// typeInto types into a running mission's pane, once its program is known to be
// the one launched: a shell would take the text for a command (ADR 0022: a pane is
// not the program). Another program ends the mission, and nothing is typed.
func (s *Manager) typeInto(ctx context.Context, mission string, do func(agentruntime.LaunchHandle) error) ledger.Outcome {
	m := s.Find(mission)
	if m == nil {
		return ledger.Refused(errNotRunning)
	}

	m.changing.Lock()
	defer m.changing.Unlock()

	rec := s.RecordOf(m)
	if rec.Status != agentmission.MissionStatusRunning || rec.Handle == nil {
		return ledger.Refused(errNotRunning)
	}

	if s.takeHeard(ctx, m, rec) {
		rec = s.RecordOf(m)
	}

	// Who is in the pane is known before anything is typed: when Rex does not say,
	// nothing is, and the input stays where it came from.
	res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)
	if err != nil {
		return ledger.Refused(fmt.Errorf("rex did not say what runs in the pane: %w", err))
	}

	if res.State != agentruntime.InspectRunning {
		return ledger.Refused(errNotRunning) // watch ends it, with what Rex said
	}

	if s.resumed(ctx, rec, res.Child) {
		return ledger.Refused(errNotHeard)
	}

	if why := s.verify(ctx, rec, res.Child, true); why != "" {
		s.End(m, agentmission.MissionStatusFailed, why, nil)

		return ledger.Refused(errors.New(why))
	}

	return ledger.OutcomeOf(do(*rec.Handle))
}

// resumed is true when the pane holds the profile's program on the same boot, in
// a process other than the one known, and the one known is gone: the agent's
// session went on in it. Until a hook from under it names it, nothing is typed
// into it, and the mission stays.
func (s *Manager) resumed(ctx context.Context, rec Record, child *agentruntime.InspectChild) bool {
	if child == nil || !rec.Program.known() || child.PID == rec.Program.PID || !s.isProgramOf(rec.Profile, child) {
		return false
	}

	if boot, err := s.machine().Boot(ctx); err != nil || boot != rec.Program.Boot {
		return false
	}

	start, err := s.machine().Started(ctx, rec.Program.PID)

	return err != nil || start != rec.Program.Start // a system that does not say is no proof it runs
}

// unnamedTooLong is true when the pane has held a session that no hook named for
// longer than a resume takes. The caller holds m.changing.
func (s *Manager) unnamedTooLong(m *Mission) bool {
	now := s.now()
	if m.unnamed.IsZero() {
		m.unnamed = now
	}

	return now.Sub(m.unnamed) > cmp.Or(s.launcher.Adopt, defaultAdopt)
}

// Follow takes, as the mission's program, the process in its pane that a hook
// came from under: a resumed session is the new program. peer is the process
// that sent the hook. The hook's process ends with its call, so whom it came from
// is read now, while it runs. A busy mission keeps that for whoever holds it next.
func (s *Manager) Follow(ctx context.Context, mission string, peer int) {
	m := s.Find(mission)
	if m == nil || peer <= 0 || s.launcher.Runtime == nil {
		return
	}

	rec := s.RecordOf(m)
	if rec.Status != agentmission.MissionStatusRunning || rec.Handle == nil || !rec.Program.known() {
		return
	}

	// Each hook calls: while the program launched runs, nobody took over its pane.
	if start, err := s.machine().Started(ctx, rec.Program.PID); err == nil && start == rec.Program.Start {
		return
	}

	line := s.lineageOf(ctx, peer)
	m.heard.Store(&line)

	if !m.changing.TryLock() {
		return // the look or the wake that holds it takes it, or the next look
	}
	defer m.changing.Unlock()

	s.takeHeard(ctx, m, s.RecordOf(m))
}

// takeHeard takes, as the mission's program, the process a hook came from under,
// when it is the resumed session in its pane: true when it did. The caller holds
// m.changing.
func (s *Manager) takeHeard(ctx context.Context, m *Mission, rec Record) bool {
	line := m.heard.Swap(nil)
	if line == nil || rec.Status != agentmission.MissionStatusRunning || rec.Handle == nil || !rec.Program.known() {
		return false
	}

	p, found := s.newProgram(ctx, rec, *line)
	if found == notYet {
		m.heard.CompareAndSwap(nil, line) // the next look or wake asks again

		return false
	}

	if found != takenOver {
		return false
	}

	if err := s.Keep(m, func(r *Record) { r.Program = &p }); err != nil {
		s.logger.Warn("a mission's new program is not stored", slog.String("mission", rec.ID), slog.Any("error", err))
		m.heard.CompareAndSwap(nil, line)

		return false
	}

	m.unnamed = time.Time{}

	s.logger.Info("a mission's session goes on in a new program", slog.String("mission", rec.ID), slog.Int("pid", p.PID))

	return true
}

// What a hook's process is to a mission's pane.
type takeover int

const (
	notIt     takeover = iota // the program launched runs, or the hook is not from under the pane's
	notYet                    // Rex or the system did not answer: ask again
	takenOver                 // the session resumed in the pane, and the hook came from under it
)

// newProgram is the program that took over the mission's pane, when the hook came
// from under it: a resumed session in the same pane.
func (s *Manager) newProgram(ctx context.Context, rec Record, line lineage) (program, takeover) {
	start, err := s.machine().Started(ctx, rec.Program.PID)
	if err != nil {
		return program{}, notYet
	}

	if start == rec.Program.Start {
		return program{}, notIt // the program launched still runs
	}

	res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)
	if err != nil {
		return program{}, notYet
	}

	if res.State != agentruntime.InspectRunning || !s.resumed(ctx, rec, res.Child) {
		return program{}, notIt
	}

	start, err = s.machine().Started(ctx, res.Child.PID)

	switch {
	case err != nil:
		return program{}, notYet
	case start == "" || !line.holds(res.Child.PID, start):
		return program{}, notIt // gone already, or not the one the hook came from under
	default:
		return program{Boot: rec.Program.Boot, PID: res.Child.PID, Start: start, Name: res.Child.Name}, takenOver
	}
}

// maxDepth is how far up from a hook its agent's program may be.
const maxDepth = 16

// forebear is a process a hook came from under; its start time names it for as
// long as it runs.
type forebear struct {
	PID   int
	Start string
}

// lineage is the parents of a hook's process, the nearest first.
type lineage []forebear

// lineageOf reads the parents of peer while it runs.
func (s *Manager) lineageOf(ctx context.Context, peer int) lineage {
	var line lineage

	for pid, depth := peer, 0; pid > 1 && depth < maxDepth; depth++ {
		parent, err := s.machine().Parent(ctx, pid)
		if err != nil || parent <= 1 {
			break
		}

		start, err := s.machine().Started(ctx, parent)
		if err != nil || start == "" {
			break
		}

		line = append(line, forebear{PID: parent, Start: start})
		pid = parent
	}

	return line
}

// holds is true when the process pid that started at start is among the parents.
func (l lineage) holds(pid int, start string) bool {
	return slices.Contains(l, forebear{PID: pid, Start: start})
}

// Watch follows the live missions until ctx ends.
func (s *Manager) Watch(ctx context.Context) {
	tick := time.NewTicker(cmp.Or(s.launcher.Poll, defaultPoll))
	defer tick.Stop()

	for {
		for _, m := range s.List() {
			if ctx.Err() == nil && m.changing.TryLock() {
				s.look(ctx, m)
				m.changing.Unlock()
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// look asks Rex about a running mission, and reports what is not in the spool yet.
// Only what Rex says ends a mission: a Rex that does not answer may still run it.
func (s *Manager) look(ctx context.Context, m *Mission) {
	rec := s.RecordOf(m)
	if !rec.Told {
		s.change(m, func(*Record) {})
	}

	if !rec.Live() || s.launcher.Runtime == nil {
		return
	}

	// Another boot proves the agent is gone without asking Rex, which may be down,
	// and whether or not Rex ever answered the launch.
	if s.restarted(ctx, m, rec) {
		return
	}

	// A launch cut after Rex answered and before the program was known.
	cut := rec.Status == agentmission.MissionStatusLaunching && !rec.Program.known()
	if rec.Handle == nil || (rec.Status != agentmission.MissionStatusRunning && !cut) || (cut && m.identifying.Load()) {
		return
	}

	res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)
	if err != nil {
		s.logger.Warn("Rex did not say how a mission is", slog.String("mission", rec.ID), slog.Any("error", err))

		return
	}

	s.judge(ctx, m, rec, res, cut)
}

// restarted ends a mission launched before the machine last started: true when it did.
func (s *Manager) restarted(ctx context.Context, m *Mission, rec Record) bool {
	why := reasonOf(rec, s.bootNow(ctx))
	if why != "" {
		s.End(m, agentmission.MissionStatusFailed, why, nil)
	}

	return why != ""
}

// bootNow is the machine's boot, or "" when the system does not say.
func (s *Manager) bootNow(ctx context.Context) string {
	boot, err := s.machine().Boot(ctx)
	if err != nil {
		return ""
	}

	return boot
}

// judge takes what Rex said of a mission's pane: ended, taken up after a cut launch,
// or compared with the program that was launched.
func (s *Manager) judge(ctx context.Context, m *Mission, rec Record, res agentruntime.InspectResult, cut bool) {
	deep := s.restored(m)

	switch {
	case res.State != agentruntime.InspectRunning:
		boot, _ := s.machine().Boot(ctx) // without it the pane is only gone
		s.ended(m, res, reasonOf(rec, boot))
	case cut:
		s.adopt(ctx, m, res)
	case s.resumed(ctx, rec, res.Child):
		// The session went on in a new process of the same program: its hook names
		// it, or, when none does in time, the program is gone.
		if !s.takeHeard(ctx, m, rec) && s.unnamedTooLong(m) {
			s.End(m, agentmission.MissionStatusFailed, reasonProgramGone, nil)
		}
	case rec.Program != nil && (deep || res.Child != nil):
		m.unnamed = time.Time{} // the pane holds no unnamed session now

		if why := s.verify(ctx, rec, res.Child, deep); why != "" {
			s.End(m, agentmission.MissionStatusFailed, why, nil)
		}
	}
}

// restored is true at the first look after the daemon read the mission from the disk.
func (s *Manager) restored(m *Mission) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	was := m.restored
	m.restored = false

	return was
}

// ended takes what Rex said of a pane that has no program in it any more. why, when
// set, is said in the place of what Rex said.
func (s *Manager) ended(m *Mission, res agentruntime.InspectResult, why string) {
	if res.State == agentruntime.InspectMissing {
		s.End(m, agentmission.MissionStatusFailed, cmp.Or(why, res.Reason, "its window is gone"), nil)

		return
	}

	code := 0
	if res.ExitCode != nil {
		code = *res.ExitCode
	}

	if code == 0 {
		s.End(m, agentmission.MissionStatusFinished, "", &code)
	} else {
		s.End(m, agentmission.MissionStatusFailed, cmp.Or(res.Reason, fmt.Sprintf("the agent ended with code %d", code)), &code)
	}
}

// End stores the end of a mission with its status, reason and exit code.
func (s *Manager) End(m *Mission, status, reason string, code *int) {
	s.change(m, func(r *Record) { r.Status, r.Reason, r.ExitCode, r.Note = status, reason, code, "" })

	if s.onEnd != nil {
		s.onEnd(s.RecordOf(m))
	}
}

// Lives is true while the mission is launching or running.
func (s *Manager) Lives(id string) bool {
	m := s.Find(id)
	if m == nil {
		return false
	}

	r := s.RecordOf(m)

	return r.Live()
}

// Busy is true while a mission works in the directory of a spec, or of a mission
// without one.
func (s *Manager) Busy(project, name string) bool {
	for _, m := range s.List() {
		r := s.RecordOf(m)
		if r.Live() && r.Project == project && cmp.Or(r.SpecID, r.ID) == name {
			return true
		}
	}

	return false
}

// change moves a mission on and reports it. What fails here is tried again by
// watch: the agent is where it is, whatever the disk says.
func (s *Manager) change(m *Mission, do func(*Record)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	do(&m.rec)

	m.rec.Changed, m.rec.Told = s.now().UTC(), false
	if !m.rec.Live() {
		m.quit = nil
	}

	err := s.write(&m.rec)
	if err == nil {
		err = s.tell(&m.rec)
	}

	if err != nil {
		s.logger.Error("a mission's state is not stored", slog.String("mission", m.rec.ID), slog.Any("error", err))

		return
	}

	m.rec.Told = true
	if err := s.write(&m.rec); err != nil {
		s.logger.Warn("a mission's state will be reported again", slog.String("mission", m.rec.ID), slog.Any("error", err))
	}
}

func (s *Manager) tell(r *Record) error {
	seq, err := s.report(r)
	if err == nil {
		r.Report = seq
	}

	return err
}

func (s *Manager) report(r *Record) (*hostpb.Seq, error) {
	payload, err := json.Marshal(api.HostMissionItem{
		Status: r.Status, Note: r.Note, Reason: r.Reason, ExitCode: r.ExitCode, RemoteDir: r.Dir, StartCommit: r.StartCommit, Skipped: r.Skipped,
	})
	if err != nil {
		return nil, fmt.Errorf("daemon: mission: %w", err)
	}

	return s.spool.Add(&hostpb.Item{
		Kind: kindMission, Project: r.Project, MissionId: r.ID, At: r.Changed.Format(api.HostTime), Payload: payload,
	}, "")
}

func (s *Manager) write(r *Record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("daemon: mission: %w", err)
	}

	if err := atomicfile.Write(filepath.Join(s.dir, r.ID+missionExt), raw); err != nil {
		return fmt.Errorf("daemon: mission: %w", err)
	}

	return nil
}

// trim forgets the missions that ended first.
func (s *Manager) trim() {
	ended := make([]*Mission, 0, len(s.all))

	for _, m := range s.all {
		if !m.rec.Live() && m.rec.Told {
			ended = append(ended, m)
		}
	}

	if len(ended) <= keepMissions {
		return
	}

	slices.SortFunc(ended, func(a, b *Mission) int { return a.rec.Changed.Compare(b.rec.Changed) })

	for _, m := range ended[:len(ended)-keepMissions] {
		if err := os.Remove(filepath.Join(s.dir, m.rec.ID+missionExt)); err != nil {
			s.logger.Warn("an old mission stays", slog.String("mission", m.rec.ID), slog.Any("error", err))

			continue
		}

		delete(s.all, m.rec.ID)
	}
}

// Find is the mission of an id, or nil.
func (s *Manager) Find(id string) *Mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.all[id]
}

// RecordOf is a copy of the mission's record.
func (s *Manager) RecordOf(m *Mission) Record {
	s.mu.Lock()
	defer s.mu.Unlock()

	return m.rec
}

// List returns the missions from the oldest.
func (s *Manager) List() []*Mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]*Mission, 0, len(s.all))
	for _, m := range s.all {
		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b *Mission) int {
		return cmp.Or(a.rec.Created.Compare(b.rec.Created), strings.Compare(a.rec.ID, b.rec.ID))
	})

	return out
}
