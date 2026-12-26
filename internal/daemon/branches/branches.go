// Package branches tells the hub which commit of each spec branch on a registered
// machine is ready, and which commits were made outside a mission's turn; it
// also sweeps the worktrees that are done with (ADR 0022).
package branches

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/missions"
	"github.com/mkubasz/agentink/internal/daemon/projects"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	kindBranch = "branch"

	// readyPrefix names, in a clone, the last commit of a branch that the hub may take.
	readyPrefix = "refs/agentink/ready/"
	// gitHubPrefix holds what the clone knows of GitHub's branches.
	gitHubPrefix = "refs/remotes/origin/"

	// maxOutside is how many commits made outside a turn an item names: more are
	// told by outside_all.
	maxOutside = 1000

	// maxMissions is how many missions of a branch it remembers.
	maxMissions = 100

	// maxSubject caps the subject of a commit in an item; the hub reads its own.
	maxSubject = 120

	// keepFree is how long the directory of a mission without a spec stays after
	// the mission ended.
	keepFree = 7 * 24 * time.Hour

	// branchWait is what the git of one branch may take.
	branchWait = time.Minute

	// tipWait is what reading a branch's commit for a hook may take: the hook
	// answers at once (G32), the rest of its git comes later.
	tipWait = 5 * time.Second

	// maxHooks is how many hooks' work may wait for the branches' git.
	maxHooks = 1000
)

// branchRecord is what the disk knows of a branch of a clone here (section 8). Its
// state belongs to the branch: the missions of a spec share it.
type branchRecord struct {
	Project  string            `json:"project"`
	Name     string            `json:"name"` // the spec, or the mission without one
	Spec     bool              `json:"spec,omitempty"`
	Repo     string            `json:"repo"`
	Dir      string            `json:"dir"`
	Missions []string          `json:"missions"`          // the last is the one the hub hears of
	Turns    map[string]string `json:"turns,omitempty"`   // mission → the commit its open turn began at
	Seen     map[string]string `json:"seen,omitempty"`    // mission → the commit at its last tool in the open turn
	Inside   []string          `json:"inside,omitempty"`  // unpushed commits that appeared in a mission's turn
	Patches  []string          `json:"patches,omitempty"` // of unpushed commits made outside one
	Ready    string            `json:"ready,omitempty"`
	Settled  string            `json:"settled,omitempty"` // named by branch_settled
	Dropped  bool              `json:"dropped,omitempty"`
	Closed   bool              `json:"closed,omitempty"` // the spec was closed on the Mac
	Stays    string            `json:"stays,omitempty"`  // why the directory stays, though it is due
	Ended    time.Time         `json:"ended,omitzero"`   // of its last mission
}

func (r *branchRecord) branch() string  { return projects.BranchPrefix + r.Name }
func (r *branchRecord) key() string     { return r.Project + "/" + r.Name }
func (r *branchRecord) mission() string { return r.Missions[len(r.Missions)-1] }

// waits is true while the hub has a commit to take that it did not settle.
func (r *branchRecord) waits() bool { return r.Ready != "" && r.Ready != r.Settled }

// Manager tells the hub which commit of each branch is ready, and which of its
// commits were made outside a mission's turn. Only the reported commit leaves: work
// of a turn that goes on stays here until the turn ends.
type Manager struct {
	dir      string
	projects *projects.Registry
	missions Missions
	spool    *spool.Spool
	now      func() time.Time
	logger   *slog.Logger

	mu  sync.Mutex // one branch at a time: git, then the file
	all map[string]*branchRecord

	kept atomic.Pointer[[]api.HostKept] // a status never waits for git

	// What the agent's hooks and the missions' ends leave waits here, in order,
	// for follow; while follow does not run, the caller does it.
	queueMu sync.Mutex
	queued  []func(context.Context)
	follows bool
	wake    chan struct{}
}

// errUnchanged tells work that there is nothing to store.
var errUnchanged = errors.New("daemon: branch unchanged")

// Missions is what the branches ask of the missions of the machine.
type Missions interface {
	Lives(id string) bool           // a mission of the id is launching or running
	Busy(project, name string) bool // a mission works in the directory of the spec or mission
}

// Config wires the branches of a machine.
type Config struct {
	Projects *projects.Registry
	Missions Missions
	Spool    *spool.Spool
	Now      func() time.Time
	Logger   *slog.Logger
}

// Open reads the branches that the disk holds.
func Open(c Config, dataDir string) (*Manager, error) {
	b := &Manager{projects: c.Projects, missions: c.Missions, spool: c.Spool, now: c.Now, logger: c.Logger}
	b.dir = branchesDir(dataDir)

	all, err := readBranches(b.dir)
	if err != nil {
		return nil, err
	}

	b.all = all
	b.wake = make(chan struct{}, 1)
	b.publish()

	return b, nil
}

// later hands job to follow, after what waits already. A hook's job beyond
// maxHooks is let go, which can only take commits from the agent: without its
// prompt a turn's commits count as made outside one, and without its Stop only
// those up to the agent's last tool that was kept stay the agent's (turnBegins).
// The hub holds what is outside for the owner.
func (b *Manager) later(ctx context.Context, job func(context.Context), hook bool) {
	b.queueMu.Lock()

	switch {
	case !b.follows:
		b.queueMu.Unlock()
		job(context.WithoutCancel(ctx))

		return
	case hook && len(b.queued) >= maxHooks:
		b.queueMu.Unlock()
		b.logger.Warn("a hook of the agent was let go: the branches' git is busy")

		return
	}

	b.queued = append(b.queued, job)
	b.queueMu.Unlock()

	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// Follow does what waits, in order, until ctx ends; then what is left, until
// jobs ends too. The jobs run with jobs: the daemon's bound for its end. What is
// still left then goes, and the next start reports the branches again (restart).
func (b *Manager) Follow(ctx, jobs context.Context) {
	b.queueMu.Lock()
	b.follows = true
	b.queueMu.Unlock()

	defer b.stopFollowing()

	for jobs.Err() == nil {
		if job := b.next(); job != nil {
			job(jobs)

			continue
		}

		if ctx.Err() != nil {
			return
		}

		select {
		case <-b.wake:
		case <-ctx.Done():
		}
	}
}

// next is the oldest job that waits; nil when none does.
func (b *Manager) next() func(context.Context) {
	b.queueMu.Lock()
	defer b.queueMu.Unlock()

	if len(b.queued) == 0 {
		return nil
	}

	job := b.queued[0]
	b.queued[0] = nil
	b.queued = b.queued[1:]

	return job
}

// stopFollowing lets go what waits: a later job runs at its caller.
func (b *Manager) stopFollowing() {
	b.queueMu.Lock()
	left := len(b.queued)
	b.queued, b.follows = nil, false
	b.queueMu.Unlock()

	if left > 0 {
		b.logger.Warn("the branches' work left at the end goes; the next start reports the branches again", slog.Int("jobs", left))
	}
}

func branchesDir(dataDir string) string { return filepath.Join(dataDir, "host", "branches") }

func readBranches(dir string) (map[string]*branchRecord, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if err != nil {
		return nil, fmt.Errorf("daemon: branches: %w", err)
	}

	all := map[string]*branchRecord{}

	for _, name := range names {
		raw, err := os.ReadFile(name) //nolint:gosec // in the daemon's own data directory
		if err != nil {
			return nil, fmt.Errorf("daemon: branches: %w", err)
		}

		var r branchRecord
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("daemon: branches: %s: %w", name, err)
		}

		if r.Name != "" && len(r.Missions) > 0 {
			all[r.key()] = &r
		}
	}

	return all, nil
}

func (b *Manager) write(r *branchRecord) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("daemon: branch: %w", err)
	}

	dir := filepath.Join(b.dir, r.Project)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("daemon: branch: %w", err)
	}

	if err := atomicfile.Write(filepath.Join(dir, r.Name+".json"), raw); err != nil {
		return fmt.Errorf("daemon: branch: %w", err)
	}

	return nil
}

// of is the branch of a mission with a directory; nil for one without. Callers
// hold mu.
func (b *Manager) of(m missions.Record) *branchRecord {
	name := cmp.Or(m.SpecID, m.ID)
	repo := b.projects.Dir(m.Project)

	if m.Dir == "" || repo == "" || !projects.ValidName(name) {
		return nil
	}

	r, ok := b.all[m.Project+"/"+name]
	if !ok {
		r = &branchRecord{Project: m.Project, Name: name, Spec: m.SpecID != ""}
		b.all[r.key()] = r
	}

	r.Repo, r.Dir = repo, m.Dir
	if !slices.Contains(r.Missions, m.ID) {
		r.Missions = append(r.Missions, m.ID)
		r.Missions = r.Missions[max(0, len(r.Missions)-maxMissions):]
	}

	return r
}

// work runs do on the branch of m, with time enough for git, and stores it.
func (b *Manager) work(ctx context.Context, m missions.Record, what string, do func(context.Context, *branchRecord) error) {
	ctx, cancel := context.WithTimeout(ctx, branchWait)
	defer cancel()

	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.publish()

	r := b.of(m)
	if r == nil {
		return
	}

	err := do(ctx, r)
	if errors.Is(err, errUnchanged) {
		return
	}

	if err == nil {
		err = b.write(r)
	}

	if err != nil {
		b.logger.Warn("a branch was not looked at", slog.String("mission", m.ID), slog.String("when", what), slog.Any("error", err))
	}
}

// TurnBegins remembers where the branch was when the agent was asked: what appears
// after it, until the turn ends, is the agent's. The hook waits only for that
// commit; the rest waits for the branches' git without it.
func (b *Manager) TurnBegins(ctx context.Context, m missions.Record) {
	tip, ok := b.tipNow(ctx, m)
	if !ok {
		return
	}

	b.later(ctx, func(ctx context.Context) {
		b.work(ctx, m, "a turn begins", func(ctx context.Context, r *branchRecord) error {
			// No Stop came for the open turn: the owner interrupted it, or the Stop
			// was lost. What the agent committed in it up to its last tool stays the
			// agent's; what came after, maybe by hand, is outside.
			if start, open := r.Turns[m.ID]; open {
				if err := b.inside(ctx, r, start, cmp.Or(r.Seen[m.ID], start)); err != nil {
					return err
				}
			}

			// What was made since the last turn is outside, also when this turn moves it.
			if _, _, err := b.outside(ctx, r, tip); err != nil {
				return err
			}

			if r.Turns == nil {
				r.Turns = map[string]string{}
			}

			r.Turns[m.ID] = tip
			delete(r.Seen, m.ID)

			return nil
		})
	}, true)
}

// ToolEnds remembers the branch's commit when a tool of the agent ended in a
// turn: what was committed up to there is the agent's, even if no Stop comes.
func (b *Manager) ToolEnds(ctx context.Context, m missions.Record) {
	tip, ok := b.tipNow(ctx, m)
	if !ok {
		return
	}

	b.later(ctx, func(ctx context.Context) {
		b.work(ctx, m, "a tool ends", func(_ context.Context, r *branchRecord) error {
			if _, open := r.Turns[m.ID]; !open || r.Seen[m.ID] == tip {
				return errUnchanged
			}

			if r.Seen == nil {
				r.Seen = map[string]string{}
			}

			r.Seen[m.ID] = tip

			return nil
		})
	}, true)
}

// TurnEnds reports the branch when the turn made a commit.
func (b *Manager) TurnEnds(ctx context.Context, m missions.Record) {
	tip, ok := b.tipNow(ctx, m)
	if !ok {
		return
	}

	b.later(ctx, func(ctx context.Context) {
		b.work(ctx, m, "a turn ends", func(ctx context.Context, r *branchRecord) error { return b.endTurn(ctx, r, m.ID, tip) })
	}, true)
}

// tipNow is the commit of m's branch, read for a hook without the branches'
// lock; false when m has no branch or git does not say.
func (b *Manager) tipNow(ctx context.Context, m missions.Record) (string, bool) {
	r := &branchRecord{Name: cmp.Or(m.SpecID, m.ID), Repo: b.projects.Dir(m.Project)}
	if m.Dir == "" || r.Repo == "" || !projects.ValidName(r.Name) {
		return "", false
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tipWait)
	defer cancel()

	tip, err := tipOf(ctx, r)
	if err != nil {
		b.logger.Warn("a branch was not looked at", slog.String("mission", m.ID), slog.String("when", "a hook"), slog.Any("error", err))

		return "", false
	}

	return tip, true
}

// MissionEnds reports the branch's commit when the mission ended. A turn still
// open made only what its tools left (D27, as for a lost Stop): what came after
// its last tool is outside. It comes after what the mission's hooks left, and
// before what the next mission of the branch does, which it does not see.
func (b *Manager) MissionEnds(ctx context.Context, m missions.Record) {
	tip, ok := b.tipNow(ctx, m)

	b.later(ctx, func(ctx context.Context) {
		b.work(ctx, m, "a mission ends", func(ctx context.Context, r *branchRecord) error {
			r.Ended = b.now().UTC()

			start, open := r.Turns[m.ID]
			last := cmp.Or(r.Seen[m.ID], start)

			delete(r.Turns, m.ID)
			delete(r.Seen, m.ID)

			if open {
				if err := b.inside(ctx, r, start, last); err != nil {
					return err
				}
			}

			if ok { // else the end was not looked at: the next look reports the branch
				if err := b.ready(ctx, r, tip); err != nil {
					return err
				}
			}

			return b.sweep(ctx, r)
		})
	}, false)
}

func (b *Manager) endTurn(ctx context.Context, r *branchRecord, mission, tip string) error {
	if start, ok := r.Turns[mission]; ok {
		delete(r.Turns, mission)
		delete(r.Seen, mission)

		if err := b.inside(ctx, r, start, tip); err != nil {
			return err
		}
	}

	return b.ready(ctx, r, tip)
}

// inside marks the commits that appeared in a turn, but not those whose patch was
// made outside one: a rebase does not make them the agent's.
func (b *Manager) inside(ctx context.Context, r *branchRecord, start, tip string) error {
	out, err := projects.Git(ctx, r.Repo, "rev-list", start+".."+tip, "--")
	if err != nil {
		return err
	}

	made := strings.Fields(out)

	patches, err := patchesOf(ctx, r.Repo, made)
	if err != nil {
		return err
	}

	for _, c := range made {
		if p := patches[c]; (p == "" || !slices.Contains(r.Patches, p)) && !slices.Contains(r.Inside, c) {
			r.Inside = append(r.Inside, c)
		}
	}

	return nil
}

// ready moves the ready ref to tip and queues the item, when tip has commits that
// GitHub does not.
func (b *Manager) ready(ctx context.Context, r *branchRecord, tip string) error {
	if tip == r.Ready {
		return nil
	}

	unpushed, err := unpushedOf(ctx, r.Repo, tip, "")
	if err != nil || len(unpushed) == 0 {
		return err
	}

	if _, err := projects.Git(ctx, r.Repo, "update-ref", readyPrefix+r.branch(), tip); err != nil {
		return err
	}

	r.Ready = tip

	return b.queue(ctx, r)
}

// queue puts the branch's item into the spool; it replaces the branch's item that
// did not leave yet.
func (b *Manager) queue(ctx context.Context, r *branchRecord) error {
	outside, all, err := b.outside(ctx, r, r.Ready)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(api.BranchItem{RepoDir: r.Repo, Commit: r.Ready, Outside: outside, OutsideAll: all})
	if err != nil {
		return fmt.Errorf("daemon: branch: %w", err)
	}

	_, err = b.spool.Add(&hostpb.Item{Kind: kindBranch, Project: r.Project, MissionId: r.mission(), Payload: payload}, "branch "+r.Project+" "+r.branch())

	return err
}

// outside names the unpushed commits up to tip that did not appear in a mission's
// turn, and remembers their patches. It forgets what GitHub has now.
func (b *Manager) outside(ctx context.Context, r *branchRecord, tip string) ([]api.OutsideCommit, bool, error) {
	unpushed, err := unpushedOf(ctx, r.Repo, tip, "")
	if err != nil {
		return nil, false, err
	}

	r.Inside = slices.DeleteFunc(r.Inside, func(c string) bool { return !slices.Contains(unpushed, c) })

	named := slices.DeleteFunc(slices.Clone(unpushed), func(c string) bool { return slices.Contains(r.Inside, c) })
	all := len(named) > maxOutside
	named = named[:min(len(named), maxOutside)]

	patches, err := patchesOf(ctx, r.Repo, named)
	if err != nil {
		return nil, false, err
	}

	subjects, err := subjectsOf(ctx, r.Repo, named)
	if err != nil {
		return nil, false, err
	}

	out, kept := make([]api.OutsideCommit, 0, len(named)), []string{}

	for _, c := range named {
		out = append(out, api.OutsideCommit{Commit: c, Patch: patches[c], Subject: subjects[c]})
		if p := patches[c]; p != "" && !slices.Contains(kept, p) {
			kept = append(kept, p)
		}
	}

	if !all {
		r.Patches = kept
	} else {
		r.Patches = slices.Compact(slices.Sorted(slices.Values(append(r.Patches, kept...))))
	}

	return out, all, nil
}

// Again queues, after the hub said hello, the item of each branch with a commit
// that the hub did not settle: a hub that has it answers duplicate, a restored one
// learns it again. Then it removes the directories that are due.
func (b *Manager) Again(ctx context.Context) {
	b.each(ctx, "a branch was not reported again", func(ctx context.Context, r *branchRecord) error {
		if r.waits() {
			if err := b.queue(ctx, r); err != nil {
				return err
			}
		}

		return b.sweep(ctx, r)
	})
}

// tidy removes the directories that are due; the daemon looks every hour.
func (b *Manager) tidy(ctx context.Context) {
	b.each(ctx, "a directory was not looked at", b.sweep)
}

// Keep looks every hour until ctx ends.
func (b *Manager) Keep(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			b.tidy(ctx)
		}
	}
}

// each runs do on every branch, one after the other, and stores it.
func (b *Manager) each(ctx context.Context, failed string, do func(context.Context, *branchRecord) error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.publish()

	for _, key := range slices.Sorted(maps.Keys(b.all)) {
		r := b.all[key]

		one, cancel := context.WithTimeout(context.WithoutCancel(ctx), branchWait)
		err := do(one, r)

		cancel()

		if err == nil {
			err = b.write(r)
		}

		if err != nil {
			b.logger.Warn(failed, slog.String("branch", r.branch()), slog.Any("error", err))
		}
	}
}

// Restart reports, when the daemon starts, the last commit of each branch whose
// missions have no turn open, and removes the directories that are due.
func (b *Manager) Restart(ctx context.Context) {
	b.each(ctx, "a branch was not looked at", b.restartOne)
}

func (b *Manager) restartOne(ctx context.Context, r *branchRecord) error {
	for id := range r.Turns {
		if !b.missions.Lives(id) {
			delete(r.Turns, id) // its turn ended with it, unseen: what it made is outside
			delete(r.Seen, id)
		}
	}

	if !projects.IsRepo(r.Dir) {
		return nil
	}

	if len(r.Turns) == 0 {
		tip, err := tipOf(ctx, r)
		if err != nil {
			return err
		}

		if err := b.ready(ctx, r, tip); err != nil {
			return err
		}
	}

	return b.sweep(ctx, r)
}

// Settle is the hub's word: the commit is on GitHub, or the owner gave it up.
func (b *Manager) Settle(ctx context.Context, c *hostpb.BranchSettled) ledger.Outcome {
	ctx, cancel := context.WithTimeout(ctx, branchWait)
	defer cancel()

	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.publish()

	var r *branchRecord

	for _, key := range slices.Sorted(maps.Keys(b.all)) {
		if slices.Contains(b.all[key].Missions, c.GetMissionId()) {
			r = b.all[key]
		}
	}

	if r == nil {
		return ledger.Outcome{State: ledger.StateDone} // no branch of it here: nothing is held
	}

	commit := c.GetCommit()
	if _, err := projects.Git(ctx, r.Repo, "rev-parse", "--verify", "--quiet", commit+"^{commit}"); err != nil {
		return ledger.Refused(fmt.Errorf("this clone has no commit %q", commit))
	}

	if !c.GetDropped() {
		if _, err := projects.Git(ctx, r.Repo, "update-ref", gitHubPrefix+r.branch(), commit); err != nil {
			return ledger.OutcomeOf(err)
		}
	}

	r.Settled, r.Dropped = commit, c.GetDropped()

	err := b.sweep(ctx, r)
	if err == nil {
		err = b.write(r)
	}

	return ledger.OutcomeOf(err)
}

// Closed is the hub's word that specs were closed on the Mac.
func (b *Manager) Closed(ctx context.Context, project string, ids []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), branchWait)
	defer cancel()

	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.publish()

	for _, id := range ids {
		r, ok := b.all[project+"/"+id]
		if !ok || !r.Spec {
			continue
		}

		r.Closed = true

		err := b.sweep(ctx, r)
		if err == nil {
			err = b.write(r)
		}

		if err != nil {
			b.logger.Warn("a closed spec's directory was not looked at", slog.String("branch", r.branch()), slog.Any("error", err))
		}
	}
}

// sweep removes the branch's directory, and its ready ref, when it is due: the
// spec is closed, or the mission without a spec ended 7 days ago. Only a clean one
// goes, whose last commit is on GitHub or was named by branch_settled, so a mission
// that committed nothing leaves none; otherwise it stays.
func (b *Manager) sweep(ctx context.Context, r *branchRecord) error {
	due := (r.Spec && r.Closed) || (!r.Spec && !r.Ended.IsZero() && b.now().Sub(r.Ended) >= keepFree)
	if !due || !projects.IsRepo(r.Dir) {
		r.Stays = ""

		return nil
	}

	if b.missions.Busy(r.Project, r.Name) {
		return nil
	}

	// A launch that makes the directory waits for nothing here: the next look removes it.
	free, ok := b.projects.TryTake(r.Project)
	if !ok {
		return nil
	}
	defer free()

	why, err := b.stays(ctx, r)
	if r.Stays = why; err != nil || why != "" {
		return err
	}

	if _, err := projects.Git(ctx, r.Repo, "worktree", "remove", "--", r.Dir); err != nil {
		return err
	}

	if _, err := projects.Git(ctx, r.Repo, "update-ref", "-d", readyPrefix+r.branch()); err != nil {
		return err
	}

	r.Ready, r.Turns = "", nil

	return nil
}

// stays says why a directory that is due stays; empty when it may go.
func (b *Manager) stays(ctx context.Context, r *branchRecord) (string, error) {
	changed, err := projects.Git(ctx, r.Dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return "", err
	}

	if changed != "" {
		return "a file is not committed", nil
	}

	for _, at := range []string{"HEAD", "refs/heads/" + r.branch()} {
		c, err := projects.Git(ctx, r.Dir, "rev-parse", "--verify", "--quiet", at)
		if err != nil || c == r.Settled {
			continue // no branch: the directory holds HEAD only
		}

		left, err := unpushedOf(ctx, r.Repo, c, r.Settled)
		if err != nil {
			return "", err
		}

		if n := len(left); n == 1 {
			return "1 commit is not on GitHub", nil
		} else if n > 1 {
			return strconv.Itoa(n) + " commits are not on GitHub", nil
		}
	}

	return "", nil
}

// publish shows the directories that stay to `agentink-cli host status`. Callers hold mu.
func (b *Manager) publish() {
	out := []api.HostKept{}

	for _, r := range b.all {
		if r.Stays != "" {
			out = append(out, api.HostKept{Dir: r.Dir, Branch: r.branch(), Reason: r.Stays})
		}
	}

	slices.SortFunc(out, func(x, y api.HostKept) int { return strings.Compare(x.Dir, y.Dir) })
	b.kept.Store(&out)
}

// KeptNow is what publish showed last.
func (b *Manager) KeptNow() []api.HostKept {
	if p := b.kept.Load(); p != nil {
		return slices.Clone(*p)
	}

	return nil
}

// tipOf is the last commit of the branch.
func tipOf(ctx context.Context, r *branchRecord) (string, error) {
	return projects.Git(ctx, r.Repo, "rev-parse", "--verify", "refs/heads/"+r.branch())
}

// unpushedOf lists the commits up to tip that are on no branch of GitHub, nor
// before settled, from the oldest.
func unpushedOf(ctx context.Context, repo, tip, settled string) ([]string, error) {
	args := []string{"rev-list", "--reverse", "--topo-order", tip, "--not", "--remotes=origin"}
	if settled != "" {
		args = append(args, settled)
	}

	out, err := projects.Git(ctx, repo, append(args, "--")...)
	if err != nil {
		return nil, err
	}

	return strings.Fields(out), nil
}

// patchesOf is the stable patch id of each commit that is not a merge.
func patchesOf(ctx context.Context, repo string, commits []string) (map[string]string, error) {
	out := map[string]string{}
	if len(commits) == 0 {
		return out, nil
	}

	diffs, err := projects.GitFed(ctx, repo, strings.Join(commits, "\n")+"\n",
		"-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false", "log", "--stdin", "--no-walk=unsorted", "--no-merges",
		"--patch", "--no-color", "--no-ext-diff", "--no-textconv", "--format=commit %H")
	if err != nil || strings.TrimSpace(diffs) == "" {
		return out, err
	}

	ids, err := projects.GitFed(ctx, repo, diffs+"\n", "patch-id", "--stable")
	if err != nil {
		return nil, err
	}

	for line := range strings.Lines(ids) {
		if patch, commit, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			out[commit] = patch
		}
	}

	return out, nil
}

// subjectsOf is each commit's subject, masked and short.
func subjectsOf(ctx context.Context, repo string, commits []string) (map[string]string, error) {
	out := map[string]string{}
	if len(commits) == 0 {
		return out, nil
	}

	said, err := projects.GitFed(ctx, repo, strings.Join(commits, "\n")+"\n", "log", "--stdin", "--no-walk=unsorted", "--format=%H %s")
	if err != nil {
		return nil, err
	}

	for line := range strings.Lines(said) {
		commit, subject, _ := strings.Cut(strings.TrimSpace(line), " ")

		subject = strings.Join(strings.Fields(redact.Patterns(subject)), " ")
		if s := []rune(subject); len(s) > maxSubject {
			subject = string(s[:maxSubject-1]) + "…"
		}

		out[commit] = subject
	}

	return out, nil
}

// Waits is true when mission is the one the hub hears of for a branch with a
// commit it did not settle: the machine lists it at connect.
func (b *Manager) Waits(mission string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, r := range b.all {
		if r.waits() && r.mission() == mission {
			return true
		}
	}

	return false
}

// Unpushed is a branch whose commits are on this machine only.
type Unpushed struct {
	Project string
	Branch  string
	Commits int
}

// UnpushedBranches names, for `agentink-cli host uninstall`, each branch of a clone here
// with commits that are on no branch of GitHub and that no branch_settled named.
// The daemon need not run.
func UnpushedBranches(ctx context.Context, dataDir string) ([]Unpushed, error) {
	clones := map[string]string{}

	raw, err := os.ReadFile(filepath.Join(dataDir, "host", "projects.json")) //nolint:gosec // the daemon's own data directory
	if err == nil {
		err = json.Unmarshal(raw, &clones)
	}

	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("daemon: projects: %w", err)
	}

	records, err := readBranches(branchesDir(dataDir))
	if err != nil {
		return nil, err
	}

	var out []Unpushed

	for _, project := range slices.Sorted(maps.Keys(clones)) {
		found, err := unpushedIn(ctx, project, clones[project], records)
		if err != nil {
			return nil, err
		}

		out = append(out, found...)
	}

	return out, nil
}

func unpushedIn(ctx context.Context, project, repo string, records map[string]*branchRecord) ([]Unpushed, error) {
	if !projects.IsRepo(repo) {
		return nil, nil
	}

	refs, err := projects.Git(ctx, repo, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/"+projects.BranchPrefix)
	if err != nil {
		return nil, err
	}

	var out []Unpushed

	for _, branch := range strings.Fields(refs) {
		settled := ""
		if r, ok := records[project+"/"+strings.TrimPrefix(branch, projects.BranchPrefix)]; ok {
			settled = r.Settled
		}

		left, err := unpushedOf(ctx, repo, "refs/heads/"+branch, settled)
		if err != nil {
			return nil, err
		}

		if len(left) > 0 {
			out = append(out, Unpushed{Project: project, Branch: branch, Commits: len(left)})
		}
	}

	return out, nil
}

// String is the branch as `agentink-cli host uninstall` names it.
func (u Unpushed) String() string {
	if u.Commits == 1 {
		return u.Project + " " + u.Branch + " (1 commit)"
	}

	return u.Project + " " + u.Branch + " (" + strconv.Itoa(u.Commits) + " commits)"
}

// Hold keeps the lock of the branches, as a long git of a sweep does, until the
// returned func. A test uses it to stand for such a sweep.
func (b *Manager) Hold() func() {
	b.mu.Lock()

	return b.mu.Unlock
}
