package hostd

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

	"github.com/mkubasz/agentink/internal/agents/domain"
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
)

var (
	errOwnLimit   = errors.New("it runs as many missions as it may")
	errSpecBusy   = errors.New("the spec has a mission there already")
	errStopped    = errors.New("the mission was stopped before it started")
	errNotRunning = errors.New("the mission does not run there")
)

// Launcher is what the daemon runs missions with. All of it is this machine's own:
// nothing in it came from the hub.
type Launcher struct {
	Runtime  domain.Runtime // nil refuses every command
	Profiles *domain.ProfilesCatalog
	Skills   *domain.SkillsCatalog
	InkBin   string        // the `ink` that the account's hooks run
	Poll     time.Duration // how often Rex is asked about live missions; 0 is 3 s
	Machine  Machine       // who a process is; nil is this system's own
}

// missionRecord is what the disk knows of a mission here.
type missionRecord struct {
	ID          string               `json:"id"`
	Project     string               `json:"project,omitempty"`
	SpecID      string               `json:"spec_id,omitempty"`
	Workflow    string               `json:"workflow,omitempty"`
	Profile     string               `json:"profile,omitempty"`
	Model       string               `json:"model,omitempty"`
	Effort      string               `json:"effort,omitempty"`
	Status      string               `json:"status"`
	Note        string               `json:"note,omitempty"`
	Reason      string               `json:"reason,omitempty"`
	ExitCode    *int                 `json:"exit_code,omitempty"`
	Dir         string               `json:"dir,omitempty"`
	StartCommit string               `json:"start_commit,omitempty"`
	Skipped     []string             `json:"skipped,omitempty"`
	Asked       bool                 `json:"asked,omitempty"` // Rex was asked for the agent, so there may be one
	Handle      *domain.LaunchHandle `json:"handle,omitempty"`
	Program     *program             `json:"program,omitempty"` // who the agent is: a pane is not the program
	Report      *hostpb.Seq          `json:"report,omitempty"`  // the spool's last item about it
	Created     time.Time            `json:"created"`
	Changed     time.Time            `json:"changed"`
	Told        bool                 `json:"told,omitempty"` // the spool has this state
}

func (r *missionRecord) live() bool {
	return r.Status == domain.MissionStatusLaunching || r.Status == domain.MissionStatusRunning
}

type mission struct {
	changing    sync.Mutex  // held by the one who moves the mission on
	identifying atomic.Bool // its launch still asks Rex for the program: a look leaves it

	// Guarded by missions.mu.
	rec      missionRecord
	quit     context.CancelFunc // ends the preparing; nil when there is none
	stop     bool               // asked to end while it was being prepared
	restored bool               // read from the disk and not looked at since
}

// missions runs the hub's commands about missions (ADR 0022). A mission's record
// changes first on the disk and then goes into the spool, so a crash in between
// repeats a report and loses none.
type missions struct {
	dir      string
	socket   string
	limit    int
	launcher Launcher
	projects *projects
	spool    *Spool
	now      func() time.Time
	logger   *slog.Logger

	mu  sync.Mutex
	all map[string]*mission
}

// openMissions reads the missions of the processes before this one.
func openMissions(m *missions, dataDir string) (*missions, error) {
	m.dir, m.all = filepath.Join(dataDir, "host", "missions"), map[string]*mission{}

	names, err := filepath.Glob(filepath.Join(m.dir, "*"+missionExt))
	if err != nil {
		return nil, fmt.Errorf("hostd: missions: %w", err)
	}

	for _, name := range names {
		raw, err := os.ReadFile(name) //nolint:gosec // in the daemon's own data directory
		if err != nil {
			return nil, fmt.Errorf("hostd: missions: %w", err)
		}

		var rec missionRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("hostd: %s: %w", name, err)
		}

		switch {
		case rec.Status == domain.MissionStatusLaunching && !rec.Asked:
			// Rex was never asked, so no agent runs and none will.
			rec.Status, rec.Note, rec.Told = domain.MissionStatusFailed, "", false
			rec.Reason = "the daemon stopped while it prepared the mission"
		case rec.Status == domain.MissionStatusLaunching && rec.Handle == nil && rec.Note != domain.HostNoteUncertain:
			// Rex was asked and never answered: there may be an agent, and nobody can say.
			rec.Note, rec.Told = domain.HostNoteUncertain, false
		}

		m.all[rec.ID] = &mission{rec: rec, restored: rec.live()}
	}

	return m, nil
}

// Execute runs one command of the hub.
func (s *missions) Execute(ctx context.Context, c *hostpb.Command) Outcome {
	switch b := c.GetBody().(type) {
	case *hostpb.Command_Launch:
		return s.launch(ctx, b.Launch)
	case *hostpb.Command_Stop:
		return s.stopMission(ctx, b.Stop)
	case *hostpb.Command_Input:
		return s.input(ctx, b.Input)
	default:
		return refuseAll{}.Execute(ctx, c)
	}
}

func refused(err error) Outcome { return Outcome{State: StateRefused, Reason: err.Error()} }

func (s *missions) launch(ctx context.Context, l *hostpb.Launch) Outcome {
	// Before anything is loaded or made: an unknown profile leaves nothing behind.
	if _, _, _, err := s.command(l, l.GetPrompt()); err != nil {
		return refused(err)
	}

	preparing, quit := context.WithCancel(ctx)
	defer quit()

	m, err := s.reserve(l, quit)
	if errors.Is(err, errStopped) {
		return s.stoppedBefore(l.GetMissionId())
	}

	if err != nil {
		return refused(err)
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
		s.change(m, func(r *missionRecord) { r.Note = domain.HostNoteUncertain })

		return Outcome{State: StateUncertain, Reason: "Rex did not answer: " + err.Error()}
	case err != nil:
		return s.giveUp(ctx, m, err)
	}

	if err := s.keep(m, func(r *missionRecord) { r.Handle = &handle }); err != nil {
		s.logger.Error("the pane of a mission is not stored", slog.String("mission", l.GetMissionId()), slog.Any("error", err))
	}

	return s.identify(ctx, m)
}

// stoppedBefore answers a launch that came after its stop. The stop did what the
// owner wanted, so nothing is refused; the hub hears once more how the mission is.
func (s *missions) stoppedBefore(id string) Outcome {
	m := s.find(id)
	if m == nil {
		return refused(errStopped)
	}

	m.changing.Lock()
	defer m.changing.Unlock()

	s.change(m, func(*missionRecord) {})

	return Outcome{State: StateDone}
}

// reserve takes a place under the limit and returns the mission with its changing
// lock held. The hub counts too, but by what it heard last.
func (s *missions) reserve(l *hostpb.Launch, quit context.CancelFunc) (*mission, error) {
	if !validName(l.GetMissionId()) || !validName(l.GetProject()) || !validName(dirName(l)) {
		return nil, ErrBadName
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if m, ok := s.all[l.GetMissionId()]; ok {
		if m.rec.Status == domain.MissionStatusStopped {
			return nil, errStopped
		}

		return nil, fmt.Errorf("the mission is there already: %s", m.rec.Status)
	}

	live := 0

	for _, m := range s.all {
		if !m.rec.live() {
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
	m := &mission{quit: quit, rec: missionRecord{
		ID: l.GetMissionId(), Project: l.GetProject(), SpecID: l.GetSpecId(), Workflow: l.GetWorkflow(), Profile: l.GetProfile(),
		Model: l.GetModel(), Effort: l.GetEffort(), Status: domain.MissionStatusLaunching, Created: now, Changed: now, Told: true,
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
func (s *missions) prepare(ctx context.Context, m *mission, l *hostpb.Launch) (domain.LaunchRequest, error) {
	note := notePreparing
	if !isRepo(s.projects.dir(l.GetProject())) {
		note = noteCloning
	}

	s.change(m, func(r *missionRecord) { r.Note = note })

	free, err := s.projects.take(ctx, l.GetProject())
	if err != nil {
		return domain.LaunchRequest{}, err
	}
	defer free()

	repo, err := s.projects.addLocked(ctx, l.GetProject(), "", l.GetOriginUrl())
	if err != nil {
		return domain.LaunchRequest{}, err
	}

	if note == noteCloning {
		s.change(m, func(r *missionRecord) { r.Note = notePreparing })
	}

	if err := author(ctx, repo, l.GetAuthorName(), l.GetAuthorEmail()); err != nil {
		return domain.LaunchRequest{}, err
	}

	w, err := s.projects.worktree(ctx, repo, dirName(l))
	if err != nil {
		return domain.LaunchRequest{}, err
	}

	req, skipped, err := s.compose(l, w.Dir)
	if err != nil {
		return domain.LaunchRequest{}, err
	}

	s.mu.Lock()
	m.rec.Dir, m.rec.StartCommit, m.rec.Skipped = w.Dir, w.Start, skipped
	s.mu.Unlock()

	return req, nil
}

// commit is the point of no return: a stop that came before it finds no agent, one
// that comes after it waits for the agent and ends it.
func (s *missions) commit(m *mission, boot string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if m.stop {
		return errStopped
	}

	m.quit, m.rec.Asked, m.rec.Program = nil, true, &program{Boot: boot}

	return s.write(&m.rec)
}

// keep changes the disk only: the hub hears nothing new.
func (s *missions) keep(m *mission, do func(*missionRecord)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	do(&m.rec)

	return s.write(&m.rec)
}

// giveUp ends a mission that has no agent.
func (s *missions) giveUp(ctx context.Context, m *mission, why error) Outcome {
	s.mu.Lock()
	stopped := m.stop
	s.mu.Unlock()

	if stopped {
		s.end(m, domain.MissionStatusStopped, "", nil)

		return Outcome{State: StateDone}
	}

	if ctx.Err() != nil {
		why = errors.New("the daemon stopped while it prepared the mission")
	}

	s.end(m, domain.MissionStatusFailed, why.Error(), nil)

	return refused(why)
}

// stopMission ends the agent, or sees to it that none starts. A mission that this
// machine does not know becomes a stopped one, so that its launch, when it comes
// late, finds it.
func (s *missions) stopMission(ctx context.Context, c *hostpb.Stop) Outcome {
	if !validName(c.GetMissionId()) {
		return refused(ErrBadName)
	}

	m := s.askToStop(c)

	m.changing.Lock()
	defer m.changing.Unlock()

	rec := s.record(m)

	switch {
	case !rec.live():
		s.change(m, func(*missionRecord) {}) // said again: the hub asked because it does not know
	case rec.Handle == nil && rec.Asked:
		return s.stopLost(ctx, m, rec)
	case rec.Handle == nil:
		s.end(m, domain.MissionStatusStopped, "", nil)
	case !rec.Program.known():
		return s.stopUnknown(ctx, m, rec)
	default:
		// The pane closes whatever is in it now.
		if err := s.launcher.Runtime.Stop(ctx, *rec.Handle); err != nil {
			return refused(err)
		}

		s.end(m, domain.MissionStatusStopped, "", nil)
	}

	return Outcome{State: StateDone}
}

// stopLost ends a mission whose launch Rex never answered: Rex is asked for the
// pane it may have made all the same, and that pane is closed. Called stopped
// without asking, the mission would free its directory for a second agent.
func (s *missions) stopLost(ctx context.Context, m *mission, rec missionRecord) Outcome {
	if s.restarted(ctx, m, rec) {
		return Outcome{State: StateDone}
	}

	finder, ok := s.launcher.Runtime.(domain.PaneFinder)
	if !ok {
		return refused(errors.New(reasonNeverHeard))
	}

	handle, found, err := finder.FindPane(ctx, domain.LaunchRequest{
		MissionID: rec.ID, Project: rec.Project, Cwd: rec.Dir,
		Title: windowTitle(&hostpb.Launch{Project: rec.Project, SpecId: rec.SpecID, Profile: rec.Profile}),
	}, s.others(rec.ID))
	if err != nil {
		return refused(err)
	}

	if !found {
		s.end(m, domain.MissionStatusStopped, reasonRexForgot, nil)

		return Outcome{State: StateDone}
	}

	if err := s.launcher.Runtime.Stop(ctx, handle); err != nil {
		return refused(err)
	}

	s.end(m, domain.MissionStatusStopped, "", nil)

	return Outcome{State: StateDone}
}

// others are what is known of the other missions, live or ended: a mission without
// a spec has the same label as its project's others, yet none of their panes is its
// own (Rex never gives a block id twice). A program in the directory of one whose
// pane is not known is that one's; one whose pane is known may have a neighbour's
// agent in its directory, so its directory says nothing.
func (s *missions) others(id string) domain.OtherPanes {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out domain.OtherPanes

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
func (s *missions) stopUnknown(ctx context.Context, m *mission, rec missionRecord) Outcome {
	res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)
	if err != nil {
		return refused(err)
	}

	if res.State == domain.InspectMissing {
		s.end(m, domain.MissionStatusStopped, reasonRexForgot, nil)

		return Outcome{State: StateDone}
	}

	if err := s.launcher.Runtime.Stop(ctx, *rec.Handle); err != nil {
		return refused(err)
	}

	s.end(m, domain.MissionStatusStopped, "", nil)

	return Outcome{State: StateDone}
}

func (s *missions) askToStop(c *hostpb.Stop) *mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, ok := s.all[c.GetMissionId()]
	if !ok {
		now := s.now().UTC()
		m = &mission{rec: missionRecord{
			ID: c.GetMissionId(), Project: c.GetProject(), Status: domain.MissionStatusStopped, Reason: "this machine does not know the mission", Created: now, Changed: now,
		}}
		s.all[c.GetMissionId()] = m
	}

	if m.quit != nil {
		m.stop = true
		m.quit()
	}

	return m
}

func (s *missions) input(ctx context.Context, c *hostpb.Input) Outcome {
	m := s.find(c.GetMissionId())
	if m == nil {
		return refused(errNotRunning)
	}

	m.changing.Lock()
	defer m.changing.Unlock()

	rec := s.record(m)
	if rec.Status != domain.MissionStatusRunning || rec.Handle == nil {
		return refused(errNotRunning)
	}

	// Nothing is typed into a pane whose program is another: a shell would take it
	// for a command.
	if why := s.verify(ctx, rec, nil, true); why != "" {
		s.end(m, domain.MissionStatusFailed, why, nil)

		return refused(errors.New(why))
	}

	if c.GetKey() == "" {
		return outcomeOf(s.launcher.Runtime.SendInput(ctx, *rec.Handle, c.GetText()))
	}

	keys, ok := s.launcher.Runtime.(domain.KeySender)
	if !ok {
		return refused(domain.ErrUnsupportedOp)
	}

	return outcomeOf(keys.SendKey(ctx, *rec.Handle, c.GetKey()))
}

func outcomeOf(err error) Outcome {
	if err != nil {
		return refused(err)
	}

	return Outcome{State: StateDone}
}

// watch follows the live missions until ctx ends.
func (s *missions) watch(ctx context.Context) {
	tick := time.NewTicker(cmp.Or(s.launcher.Poll, defaultPoll))
	defer tick.Stop()

	for {
		for _, m := range s.list() {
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
func (s *missions) look(ctx context.Context, m *mission) {
	rec := s.record(m)
	if !rec.Told {
		s.change(m, func(*missionRecord) {})
	}

	if !rec.live() || s.launcher.Runtime == nil {
		return
	}

	// Another boot proves the agent is gone without asking Rex, which may be down,
	// and whether or not Rex ever answered the launch.
	if s.restarted(ctx, m, rec) {
		return
	}

	// A launch cut after Rex answered and before the program was known.
	cut := rec.Status == domain.MissionStatusLaunching && !rec.Program.known()
	if rec.Handle == nil || (rec.Status != domain.MissionStatusRunning && !cut) || (cut && m.identifying.Load()) {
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
func (s *missions) restarted(ctx context.Context, m *mission, rec missionRecord) bool {
	why := reasonOf(rec, s.bootNow(ctx))
	if why != "" {
		s.end(m, domain.MissionStatusFailed, why, nil)
	}

	return why != ""
}

// bootNow is the machine's boot, or "" when the system does not say.
func (s *missions) bootNow(ctx context.Context) string {
	boot, err := s.machine().Boot(ctx)
	if err != nil {
		return ""
	}

	return boot
}

// judge takes what Rex said of a mission's pane: ended, taken up after a cut launch,
// or compared with the program that was launched.
func (s *missions) judge(ctx context.Context, m *mission, rec missionRecord, res domain.InspectResult, cut bool) {
	deep := s.restored(m)

	switch {
	case res.State != domain.InspectRunning:
		boot, _ := s.machine().Boot(ctx) // without it the pane is only gone
		s.ended(m, res, reasonOf(rec, boot))
	case cut:
		s.adopt(ctx, m, res)
	case rec.Program != nil && (deep || res.Child != nil):
		if why := s.verify(ctx, rec, res.Child, deep); why != "" {
			s.end(m, domain.MissionStatusFailed, why, nil)
		}
	}
}

// restored is true at the first look after the daemon read the mission from the disk.
func (s *missions) restored(m *mission) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	was := m.restored
	m.restored = false

	return was
}

// ended takes what Rex said of a pane that has no program in it any more. why, when
// set, is said in the place of what Rex said.
func (s *missions) ended(m *mission, res domain.InspectResult, why string) {
	if res.State == domain.InspectMissing {
		s.end(m, domain.MissionStatusFailed, cmp.Or(why, res.Reason, "its window is gone"), nil)

		return
	}

	code := 0
	if res.ExitCode != nil {
		code = *res.ExitCode
	}

	if code == 0 {
		s.end(m, domain.MissionStatusFinished, "", &code)
	} else {
		s.end(m, domain.MissionStatusFailed, cmp.Or(res.Reason, fmt.Sprintf("the agent ended with code %d", code)), &code)
	}
}

func (s *missions) end(m *mission, status, reason string, code *int) {
	s.change(m, func(r *missionRecord) { r.Status, r.Reason, r.ExitCode, r.Note = status, reason, code, "" })
}

// change moves a mission on and reports it. What fails here is tried again by
// watch: the agent is where it is, whatever the disk says.
func (s *missions) change(m *mission, do func(*missionRecord)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	do(&m.rec)

	m.rec.Changed, m.rec.Told = s.now().UTC(), false
	if !m.rec.live() {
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

func (s *missions) tell(r *missionRecord) error {
	seq, err := s.report(r)
	if err == nil {
		r.Report = seq
	}

	return err
}

func (s *missions) report(r *missionRecord) (*hostpb.Seq, error) {
	payload, err := json.Marshal(api.HostMissionItem{
		Status: r.Status, Note: r.Note, Reason: r.Reason, ExitCode: r.ExitCode, RemoteDir: r.Dir, StartCommit: r.StartCommit, Skipped: r.Skipped,
	})
	if err != nil {
		return nil, fmt.Errorf("hostd: mission: %w", err)
	}

	return s.spool.Add(&hostpb.Item{
		Kind: kindMission, Project: r.Project, MissionId: r.ID, At: r.Changed.Format(api.HostTime), Payload: payload,
	}, "")
}

func (s *missions) write(r *missionRecord) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("hostd: mission: %w", err)
	}

	if err := atomicfile.Write(filepath.Join(s.dir, r.ID+missionExt), raw); err != nil {
		return fmt.Errorf("hostd: mission: %w", err)
	}

	return nil
}

// trim forgets the missions that ended first.
func (s *missions) trim() {
	ended := make([]*mission, 0, len(s.all))

	for _, m := range s.all {
		if !m.rec.live() && m.rec.Told {
			ended = append(ended, m)
		}
	}

	if len(ended) <= keepMissions {
		return
	}

	slices.SortFunc(ended, func(a, b *mission) int { return a.rec.Changed.Compare(b.rec.Changed) })

	for _, m := range ended[:len(ended)-keepMissions] {
		if err := os.Remove(filepath.Join(s.dir, m.rec.ID+missionExt)); err != nil {
			s.logger.Warn("an old mission stays", slog.String("mission", m.rec.ID), slog.Any("error", err))

			continue
		}

		delete(s.all, m.rec.ID)
	}
}

func (s *missions) find(id string) *mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.all[id]
}

func (s *missions) record(m *mission) missionRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	return m.rec
}

// list returns the missions from the oldest.
func (s *missions) list() []*mission {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]*mission, 0, len(s.all))
	for _, m := range s.all {
		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b *mission) int {
		return cmp.Or(a.rec.Created.Compare(b.rec.Created), strings.Compare(a.rec.ID, b.rec.ID))
	})

	return out
}
