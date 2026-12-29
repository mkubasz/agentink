package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/grpc/connectivity"

	"github.com/mkubasz/agentink/internal/daemon/branches"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/missions"
	"github.com/mkubasz/agentink/internal/daemon/projects"
	"github.com/mkubasz/agentink/internal/daemon/questions"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/filelock"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// DefaultLimit is how many missions run at once when the owner did not say.
const DefaultLimit = 2

// stopWait is how long the daemon waits for the commands that run when it ends.
const stopWait = 10 * time.Second

// Errors of the start.
var (
	ErrNotJoined = errors.New("daemon: this machine belongs to no hub: run `agentink-cli host join` first")
	ErrRunning   = errors.New("daemon: a daemon already runs on this data directory")
)

// Config wires the daemon.
type Config struct {
	DataDir  string
	Socket   string // `agentink-cli` on this machine talks to it
	Version  string
	Limit    int
	Spool    int64 // bytes the spool may take before activity goes; 0 is spool.DefaultSpoolLimit
	Launcher missions.Launcher
	Executor Executor // instead of the missions of Launcher
	Protocol int      // 0 is this build's
	Now      func() time.Time
	Pause    func(try int) time.Duration // before try n, from 0; nil is 1 to 10 s
	Hello    time.Duration               // how long the hub may stay silent on a new stream; 0 is 30 s
	Logger   *slog.Logger
}

// Daemon is the registered machine's side of the link. Open one, Run it once.
type Daemon struct {
	dataDir  string
	socket   string
	version  string
	limit    int
	spoolCap int64
	protocol int
	now      func() time.Time
	pause    func(int) time.Duration
	hello    time.Duration
	logger   *slog.Logger

	spool     *spool.Spool
	ledger    *ledger.Ledger
	runner    *runner
	projects  *projects.Registry
	missions  *missions.Manager
	questions *questions.Store
	branches  *branches.Manager
	// withdrawing keeps two withdrawals of a question from both reaching the spool.
	withdrawing sync.Mutex
	lock        *filelock.Lock

	mu      sync.Mutex
	id      Identity // a join beside the daemon changes it
	link    string
	problem string
	dialing func() connectivity.State // set while there is no connection
	known   hubFile
	skew    time.Duration           // the hub's clock less this one's, when they differ by more than maxSkew
	end     context.CancelCauseFunc // of the open session
}

// hubFile is what the hub last said; it holds without the hub too.
type hubFile struct {
	Zone        string    `json:"zone"`
	Projects    []string  `json:"projects"`
	LastContact time.Time `json:"last_contact"`
}

func hubPath(dataDir string) string { return filepath.Join(dataDir, "host", "hub.json") }

// Open reads what the machine knows and takes the data directory for itself.
func Open(cfg Config) (*Daemon, error) {
	id, err := LoadIdentity(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	if id.Token == "" {
		return nil, ErrNotJoined
	}

	d := &Daemon{
		id: id, dataDir: cfg.DataDir, socket: cfg.Socket, version: cfg.Version, limit: cfg.Limit, spoolCap: cfg.Spool, protocol: cfg.Protocol,
		now: cfg.Now, pause: cfg.Pause, hello: cfg.Hello, logger: cfg.Logger, link: api.LinkConnecting,
	}
	d.defaults()

	if d.lock, err = lockDir(cfg.DataDir); err != nil {
		return nil, err
	}

	if err := d.load(cfg.Launcher, cfg.Executor); err != nil {
		return nil, errors.Join(err, d.Close())
	}

	return d, nil
}

func (d *Daemon) defaults() {
	if d.limit <= 0 {
		d.limit = DefaultLimit
	}

	if d.protocol == 0 {
		d.protocol = grpcapi.Protocol
	}

	if d.now == nil {
		d.now = time.Now
	}

	if d.pause == nil {
		d.pause = pause
	}

	if d.hello == 0 {
		d.hello = helloWait
	}

	if d.logger == nil {
		d.logger = slog.New(slog.DiscardHandler)
	}
}

func (d *Daemon) load(launcher missions.Launcher, exec Executor) error {
	raw, err := os.ReadFile(hubPath(d.dataDir))
	if err == nil {
		err = json.Unmarshal(raw, &d.known)
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("daemon: %s: %w", hubPath(d.dataDir), err)
	}

	if d.spool, err = spool.OpenSpool(d.dataDir, d.now); err != nil {
		return err
	}

	if d.spoolCap > 0 {
		d.spool.SetLimit(d.spoolCap)
	}

	if d.questions, err = questions.Open(d.dataDir, d.now, d.logger); err != nil {
		return err
	}

	d.questions.Reconcile(d.spool)
	d.spool.OnTold(d.questions.Told)

	if d.ledger, err = ledger.OpenLedger(d.dataDir); err != nil {
		return err
	}

	if d.projects, err = projects.OpenRegistry(d.dataDir); err != nil {
		return err
	}

	// The missions end into the branches, which are opened after them.
	onEnd := func(r missions.Record) { d.branches.MissionEnds(context.Background(), r) }

	d.missions, err = missions.Open(missions.Config{
		Socket: d.socket, Limit: d.limit, Launcher: launcher, Projects: d.projects, Spool: d.spool, Now: d.now, Logger: d.logger, OnEnd: onEnd,
	}, d.dataDir)
	if err != nil {
		return err
	}

	d.branches, err = branches.Open(branches.Config{
		Projects: d.projects, Missions: d.missions, Spool: d.spool, Now: d.now, Logger: d.logger,
	}, d.dataDir)
	if err != nil {
		return err
	}

	switch {
	case exec != nil:
	case launcher.Runtime != nil:
		exec = d.missions
	default:
		exec = refuseAll{}
	}

	exec = answering{Executor: exec, d: d}

	d.runner = &runner{
		exec: exec, ledger: d.ledger, spool: d.spool, now: d.now, logger: d.logger, failed: d.endSession, pause: d.pause,
		places: make(chan struct{}, maxRunning), lanes: map[string][]*hostpb.Command{},
	}

	return nil
}

// lockDir makes sure that one daemon writes the spool and the ledger.
func lockDir(dataDir string) (*filelock.Lock, error) {
	f, err := filelock.Try(filepath.Join(dataDir, "host", "daemon.lock"))
	if errors.Is(err, filelock.ErrHeld) {
		return nil, ErrRunning
	}

	return f, err //nolint:wrapcheck // the error names the lock
}

// Close lets the data directory go.
func (d *Daemon) Close() error { return d.lock.Close() } //nolint:wrapcheck // only a close

// Run serves the socket and holds the link until ctx ends. It returns ErrRevoked,
// and nothing but it, when the hub took the machine off and everything here ended
// well; the token is then gone, and what the spool holds stays.
func (d *Daemon) Run(ctx context.Context) error {
	ln, err := d.listen(ctx)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// stop bounds what still runs when ctx ends, the branches' queue and the
	// commands: stopWait after it, it ends too.
	stop, cut := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cut(nil)
	defer context.AfterFunc(ctx, func() { time.AfterFunc(stopWait, func() { cut(context.DeadlineExceeded) }) })()

	d.runner.ctx = ctx
	d.branches.Restart(ctx)

	served := make(chan error, 1)

	go func() {
		defer cancel() // without its socket the daemon is of no use to `agentink-cli`

		served <- d.serve(ctx, ln)
	}()

	var watching sync.WaitGroup

	watching.Go(func() { d.missions.Watch(ctx) })
	watching.Go(func() { d.branches.Keep(ctx) })
	watching.Go(func() { d.branches.Follow(ctx, stop) })

	linkErr := d.keepLinked(ctx)

	cancel()

	// The commands end beside the branches' queue, within the same bound.
	ran := make(chan error, 1)
	go func() { ran <- d.runner.wait(stop) }()

	watching.Wait()

	if err := errors.Join(<-served, <-ran, d.saveKnown()); err != nil {
		return err
	}

	return linkErr
}

// listen takes the socket of `agentink-cli`, unless somebody answers on it: on a machine
// with a hub of its own that is agentinkd.
func (d *Daemon) listen(ctx context.Context) (net.Listener, error) {
	if conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", d.socket); err == nil {
		_ = conn.Close()

		return nil, fmt.Errorf("daemon: something already answers on %s: stop it, or give this daemon another --socket", d.socket)
	}

	return httpapi.ListenUnix(ctx, d.socket) //nolint:wrapcheck // the error names the socket
}

func (d *Daemon) identity() Identity {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.id
}

func (d *Daemon) setIdentity(id Identity) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.id = id
}

// state is what the machine tells the hub about itself.
func (d *Daemon) state() *hostpb.HostState {
	return &hostpb.HostState{
		Version: d.version, Limit: uint32(d.limit), WaitingItems: uint64(d.spool.Waiting()), Refused: d.spool.Refused(), //nolint:gosec // both are small and positive
	}
}

func (d *Daemon) setLink(link, problem string, dialing func() connectivity.State) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.link, d.problem, d.dialing = link, problem, dialing
}

// setSession keeps what ends the open session; nil when there is none.
func (d *Daemon) setSession(end context.CancelCauseFunc) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.end = end
}

// endSession makes the hub send again what this machine could not settle.
func (d *Daemon) endSession(why error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.end != nil {
		d.end(why)
	}
}

func (d *Daemon) contact() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.known.LastContact = d.now().UTC().Round(0)
}

func (d *Daemon) met(h *hostpb.Hello) {
	now := d.now()

	d.mu.Lock()
	d.known = hubFile{Zone: h.GetZone(), Projects: h.GetProjects(), LastContact: now.UTC().Round(0)}

	// The hub's time is the one on the timeline (ADR 0022): what this machine says
	// happened is moved by the difference when the clocks disagree.
	d.skew = 0

	if hub, err := time.Parse(api.HostTime, h.GetHubTime()); err == nil {
		if diff := hub.Sub(now); diff > maxSkew || diff < -maxSkew {
			d.skew = diff
		}
	}
	d.mu.Unlock()

	d.keepKnown()
}

func (d *Daemon) granted(projects []string) {
	d.mu.Lock()
	d.known.Projects = projects
	d.mu.Unlock()

	d.keepKnown()
}

// keepKnown stores what the hub said. On a full disk the link goes on without it:
// what waits in the spool needs no space to go out, and gives some back.
func (d *Daemon) keepKnown() {
	if err := d.saveKnown(); err != nil {
		d.logger.Warn("what the hub said was not stored", slog.Any("error", err))
	}
}

func (d *Daemon) saveKnown() error {
	d.mu.Lock()
	raw, err := json.Marshal(d.known)
	d.mu.Unlock()

	if err != nil {
		return fmt.Errorf("daemon: %w", err)
	}

	if err := atomicfile.Write(hubPath(d.dataDir), raw); err != nil {
		return fmt.Errorf("daemon: what the hub said: %w", err)
	}

	return nil
}
