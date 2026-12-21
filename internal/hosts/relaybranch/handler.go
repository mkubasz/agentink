package relaybranch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Publisher appends to the log.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Missions is what the worker knows of missions, implemented in internal/app.
type Missions interface {
	Mission(ctx context.Context, id string) (Mission, error)
	// LastLaunch is the machine of the last mission the hub launched on this
	// branch; empty when it launched none.
	LastLaunch(ctx context.Context, project, branch string) string
}

// Projects is what the worker knows of the projects on the Mac.
type Projects interface {
	Checkout(ctx context.Context, slug string) (dir string, err error)
	// SpecsDir is the folder of specs in the repository, such as docs/specs.
	SpecsDir(slug string) string
	SpecClosed(slug, spec string) bool
}

// Commands tells a machine what became of its branch.
type Commands interface {
	BranchSettled(ctx context.Context, host, missionID, commit string, dropped bool) error
}

// Config is what the worker needs; Dir is <data>/hosts.
type Config struct {
	Dir      string
	Hosts    *domain.Hosts
	Missions Missions
	Projects Projects
	Commands Commands
	Bus      Publisher
	Git      *Git
	Now      func() time.Time
	Logger   *slog.Logger
}

// Handler holds every branch's record and the one worker that moves them.
type Handler struct {
	dir      string
	hosts    *domain.Hosts
	missions Missions
	projects Projects
	commands Commands
	bus      Publisher
	git      *Git
	now      func() time.Time
	logger   *slog.Logger

	mu      sync.Mutex
	records map[string]*record
	queue   []string
	gen     uint64
	swept   time.Time

	work      sync.Mutex // one branch at a time
	wake      chan struct{}
	stop      context.CancelFunc
	done      chan struct{}
	startOnce sync.Once
	closeOnce sync.Once
}

var commitRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

const maxOutside = 1000

// New reads every record that earlier starts left, and puts the waiting ones in
// the queue: the hub's start is one of the worker's triggers.
func New(cfg Config) (*Handler, error) {
	h := &Handler{
		dir: cfg.Dir, hosts: cfg.Hosts, missions: cfg.Missions, projects: cfg.Projects, commands: cfg.Commands,
		bus: cfg.Bus, git: cfg.Git, now: cfg.Now, logger: cfg.Logger,
		records: map[string]*record{}, wake: make(chan struct{}, 1), done: make(chan struct{}),
	}

	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	if h.git == nil {
		h.git = &Git{}
	}

	files, _ := filepath.Glob(filepath.Join(h.dir, "branches", "*", "*.json"))

	var errs []error

	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // the hub's own directory
		if err != nil {
			errs = append(errs, err)

			continue
		}

		var r record
		if err := json.Unmarshal(raw, &r); err != nil {
			errs = append(errs, fmt.Errorf("relaybranch: %s: %w", f, err))

			continue
		}

		h.records[r.key()] = &r
		if r.State == api.BranchWaiting {
			h.queue = append(h.queue, r.key())
		}
	}

	return h, errors.Join(errs...)
}

// Start runs the worker until Close.
func (h *Handler) Start() {
	h.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		h.stop = cancel

		go h.loop(ctx)
	})
}

// Close ends the worker and waits for the branch it is on; it is safe to call
// more than once, and without Start.
func (h *Handler) Close() {
	h.closeOnce.Do(func() {
		started := false

		h.startOnce.Do(func() {}) // a Start after Close does nothing

		if h.stop != nil {
			started = true

			h.stop()
		}

		if started {
			<-h.done
		}
	})
}

func (h *Handler) loop(ctx context.Context) {
	defer close(h.done)

	for {
		h.Drain(ctx)

		wait := sweepEvery
		if at, ok := h.nextRetry(); ok {
			wait = min(wait, max(at.Sub(h.now()), 0))
		}

		timer := time.NewTimer(wait)

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-h.wake:
		case <-timer.C:
		}

		timer.Stop()
	}
}

// Drain moves every branch that waits for the worker, one at a time, and
// returns when none does; a retry not yet due stays.
func (h *Handler) Drain(ctx context.Context) {
	h.work.Lock()
	defer h.work.Unlock()

	h.due()

	for ctx.Err() == nil {
		key, ok := h.pop()
		if !ok {
			break
		}

		h.process(ctx, key)
	}

	h.sweep(ctx)
}

func (h *Handler) pop() (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.queue) == 0 {
		return "", false
	}

	key := h.queue[0]
	h.queue = h.queue[1:]

	return key, true
}

// enqueueLocked puts a branch in the queue once.
func (h *Handler) enqueueLocked(key string) {
	if !slices.Contains(h.queue, key) {
		h.queue = append(h.queue, key)
	}

	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// due puts in the queue every branch whose retry is due.
func (h *Handler) due() {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.now()
	for key, r := range h.records {
		if r.retrying() && !r.RetryAt.After(now) {
			h.enqueueLocked(key)
		}
	}
}

func (h *Handler) nextRetry() (time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	var next time.Time

	for _, r := range h.records {
		if r.retrying() && (next.IsZero() || r.RetryAt.Before(next)) {
			next = r.RetryAt
		}
	}

	return next, !next.IsZero()
}

// Connected wakes the waiting branches of a machine that just connected.
func (h *Handler) Connected(host string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for key, r := range h.records {
		if r.Host == host && r.State == api.BranchWaiting {
			h.enqueueLocked(key)
		}
	}
}

// HandleEvent wakes the waiting branches of a machine whose address was set.
func (h *Handler) HandleEvent(_ context.Context, e eventlog.Envelope) error {
	if e.Type != domain.EventHostAddressSet {
		return nil
	}

	var a domain.AddressSet
	if err := json.Unmarshal(e.Data, &a); err != nil {
		return fmt.Errorf("relaybranch: bad %s: %w", e.Type, err)
	}

	h.Connected(a.Name)

	return nil
}

// Take writes down a machine's word that a branch is ready, before the hub
// answers it.
func (h *Handler) Take(ctx context.Context, host, missionID, project string, payload []byte) (Taken, error) {
	var it api.BranchItem
	if err := json.Unmarshal(payload, &it); err != nil {
		return Taken{Refused: "a branch item is JSON"}, nil //nolint:nilerr // a refusal, final
	}

	if reason := badItem(it); reason != "" {
		return Taken{Refused: reason}, nil
	}

	m, err := h.missions.Mission(ctx, missionID)
	if errors.Is(err, ErrUnknownMission) {
		return Taken{Refused: "the hub does not know mission " + missionID}, nil
	}

	if err != nil {
		return Taken{}, err
	}

	switch {
	case m.Host != host || m.Project != project:
		return Taken{Refused: "mission " + missionID + " is not on " + host + " in " + project}, nil
	case m.Origin == "terminal":
		return Taken{Refused: "a terminal session has no branch of its own"}, nil
	case !goodPart(cmp.Or(m.SpecID, missionID)) || !goodPart(project):
		return Taken{Refused: "no branch can be named after mission " + missionID}, nil
	}

	branch := api.HostBranch(m.SpecID, missionID)
	if owner := cmp.Or(h.missions.LastLaunch(ctx, project, branch), host); owner != host {
		return Taken{Refused: "the branch is on " + owner}, nil
	}

	return h.take(ctx, host, missionID, m, branch, it)
}

func badItem(it api.BranchItem) string {
	switch {
	case !goodRepoDir(it.RepoDir):
		return "repo_dir is an absolute path of letters, digits and ._/- without .."
	case !commitRe.MatchString(it.Commit):
		return "commit is a full commit id"
	case len(it.Outside) > maxOutside:
		return "at most 1000 commits outside a turn, then outside_all"
	}

	for _, o := range it.Outside {
		if !commitRe.MatchString(o.Commit) || (o.Patch != "" && !commitRe.MatchString(o.Patch)) {
			return "an outside commit is a full commit id with its patch id"
		}
	}

	return ""
}

func (h *Handler) take(ctx context.Context, host, missionID string, m Mission, branch string, it api.BranchItem) (Taken, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	key := m.Project + "/" + branch

	r, ok := h.records[key]
	if !ok {
		r = &record{Project: m.Project, Branch: branch, State: api.BranchNone}
	}

	next := *r
	next.Host, next.Mission, next.SpecID, next.NotHere = host, missionID, m.SpecID, !m.Launched

	same := ok && r.sameItem(host, it)
	if same && next.Mission == r.Mission && next.NotHere == r.NotHere {
		return Taken{Duplicate: true}, nil
	}

	// The same commit from a mission the hub did or did not launch changes what
	// holds the branch: it is checked again.
	again := !same || next.NotHere != r.NotHere
	if again {
		next.Copied = next.Copied && it.Commit == r.Commit // a new commit is on the machine only, until the hub fetches it
		next.RepoDir, next.Commit, next.Outside, next.OutsideAll = it.RepoDir, it.Commit, it.Outside, it.OutsideAll
		next.State, next.Error, next.Held, next.Tries, next.RetryAt, next.At = api.BranchWaiting, "", nil, 0, time.Time{}, h.now()
	}

	if err := h.writeLocked(&next); err != nil {
		return Taken{}, err
	}

	if again {
		h.enqueueLocked(key)
		h.changed(ctx, next)
	}

	return Taken{Duplicate: !again}, nil
}

// sameItem says whether the record holds the machine's item as it is.
func (r *record) sameItem(host string, it api.BranchItem) bool {
	return r.Host == host && r.RepoDir == it.RepoDir && r.Commit == it.Commit &&
		slices.Equal(r.Outside, it.Outside) && r.OutsideAll == it.OutsideAll
}

// writeLocked stores a record that is not the worker's own result.
func (h *Handler) writeLocked(r *record) error {
	h.gen++
	r.gen = h.gen

	return h.storeLocked(r)
}

func (h *Handler) storeLocked(r *record) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("relaybranch: %w", err)
	}

	path := h.recordPath(r)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("relaybranch: %w", err)
	}

	if err := atomicfile.Write(path, raw); err != nil {
		return fmt.Errorf("relaybranch: %w", err)
	}

	cp := *r
	h.records[r.key()] = &cp

	return nil
}

func (h *Handler) recordPath(r *record) string {
	return filepath.Join(h.dir, "branches", r.Project, strings.TrimPrefix(r.Branch, api.HostBranchPrefix)+".json")
}

func (h *Handler) repoPath(project string) string {
	return filepath.Join(h.dir, "git", project+".git")
}

// View is the branch of a mission on a machine, as every mission of it shows it;
// none when no commit was reported.
func (h *Handler) View(project, specID, missionID string) api.MissionBranch {
	branch := api.HostBranch(specID, missionID)

	h.mu.Lock()
	defer h.mu.Unlock()

	if r, ok := h.records[project+"/"+branch]; ok {
		return r.view()
	}

	return api.MissionBranch{Name: branch, State: api.BranchNone, Held: []api.BranchFinding{}}
}

// recordOf is the record of a mission's branch.
func (h *Handler) recordOf(ctx context.Context, missionID string) (string, error) {
	m, err := h.missions.Mission(ctx, missionID)
	if err != nil || m.Host == "" {
		return "", fmt.Errorf("%w: %s", ErrNoBranch, missionID)
	}

	key := m.Project + "/" + api.HostBranch(m.SpecID, missionID)
	if _, ok := h.records[key]; !ok {
		return "", fmt.Errorf("%w: %s", ErrNoBranch, missionID)
	}

	return key, nil
}

// Release lets exactly the findings shown go out, or tries a failed branch, or
// one the hub did not check whole, again when none are named. The push needs
// only the hub's copy.
func (h *Handler) Release(ctx context.Context, cmd Release) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	key, err := h.recordOf(ctx, cmd.MissionID)
	if err != nil {
		return err
	}

	next := *h.records[key]

	switch {
	case len(cmd.Findings) == 0 && next.again():
		next.State, next.Error, next.Held, next.Tries, next.RetryAt = api.BranchWaiting, "", nil, 0, time.Time{}
	case len(cmd.Findings) > 0 && next.State == api.BranchHeld && sameSet(cmd.Findings, next.Held):
		if slices.ContainsFunc(next.Held, func(f api.BranchFinding) bool { return final(f.Kind) }) {
			return ErrSpecFile
		}

		for _, f := range next.Held {
			next.Released = append(next.Released, f.Finding)
			if f.Kind == api.FindingRemote {
				next.Lease = f.Commit
			}
		}

		next.State, next.Held, next.Error, next.Tries, next.RetryAt = api.BranchWaiting, nil, "", 0, time.Time{}
	default:
		return ErrChanged
	}

	next.At = h.now()
	if err := h.writeLocked(&next); err != nil {
		return err
	}

	h.enqueueLocked(key)
	h.changed(ctx, next)

	return nil
}

func sameSet(ids []string, held []api.BranchFinding) bool {
	if len(ids) != len(held) {
		return false
	}

	for _, f := range held {
		if !slices.Contains(ids, f.Finding) {
			return false
		}
	}

	return true
}

// Drop gives the branch up at the commit shown; the machine hears of it.
func (h *Handler) Drop(ctx context.Context, cmd Drop) error {
	h.mu.Lock()

	key, err := h.recordOf(ctx, cmd.MissionID)
	if err != nil {
		h.mu.Unlock()

		return err
	}

	next := *h.records[key]
	if cmd.Commit == "" || cmd.Commit != next.Commit || next.out() {
		h.mu.Unlock()

		return ErrChanged
	}

	next.State, next.Error, next.Held, next.RetryAt, next.At = api.BranchDropped, "", nil, time.Time{}, h.now()
	if err := h.writeLocked(&next); err != nil {
		h.mu.Unlock()

		return err
	}

	h.changed(ctx, next)
	h.mu.Unlock()

	h.settle(ctx, next, true)

	return nil
}

func (h *Handler) settle(ctx context.Context, r record, dropped bool) {
	if r.Host == "" || h.commands == nil {
		return
	}

	if err := h.commands.BranchSettled(ctx, r.Host, r.Mission, r.Commit, dropped); err != nil {
		h.logger.Warn("a machine was not told about its branch", slog.String("host", r.Host), slog.String("branch", r.Branch), slog.Any("error", err))
	}
}

// NotOut names a machine's branches that are neither pushed nor dropped.
func (h *Handler) NotOut(host string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	var out []string

	for _, r := range h.records {
		if r.Host == host && !r.out() && r.State != api.BranchNone {
			out = append(out, r.Project+" "+r.Branch+" ("+r.State+")")
		}
	}

	slices.Sort(out)

	return out
}

// Holder is the machine whose commits of a branch are neither pushed nor
// dropped, so that the spec is not launched on another one meanwhile; empty
// when there is none.
func (h *Handler) Holder(project, branch string) string {
	h.mu.Lock()
	defer h.mu.Unlock()

	if r, ok := h.records[project+"/"+branch]; ok && !r.out() && r.State != api.BranchNone {
		return r.Host
	}

	return ""
}

// Revoked lets a revoked machine's branches go: a waiting one fails, since its
// commits stay there, and none belongs to the machine any more.
func (h *Handler) Revoked(ctx context.Context, host string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	var errs []error

	for _, r := range h.records {
		if r.Host != host {
			continue
		}

		next := *r
		next.Host = ""

		if next.State == api.BranchWaiting {
			next.State, next.Error, next.RetryAt, next.At = api.BranchFailed, "the commits stay on "+host, time.Time{}, h.now()
		}

		if err := h.writeLocked(&next); err != nil {
			errs = append(errs, err)

			continue
		}

		if next.State != r.State {
			h.changed(ctx, next)
		}
	}

	return errors.Join(errs...)
}
