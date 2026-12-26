package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const kindOutcome = "outcome"

// maxRunning is how many commands run at once. A stop does not wait for a place.
const maxRunning = 8

// Executor does what the hub asks. It is called once for a command, and puts the
// state that the command changed into the spool before it returns.
//
// A stop does not wait for the mission's other commands, so it may come before a
// launch that the hub sent first. Whoever runs launches has to remember the stop:
// no agent may start after it.
type Executor interface {
	Execute(ctx context.Context, c *hostpb.Command) ledger.Outcome
}

// refuseAll is the executor of a daemon that cannot run anything yet.
type refuseAll struct{}

func (refuseAll) Execute(context.Context, *hostpb.Command) ledger.Outcome {
	return ledger.Outcome{State: ledger.StateRefused, Reason: "this version of the daemon cannot do that"}
}

// runner runs commands: those of one mission in order, missions beside each other.
type runner struct {
	ctx    context.Context //nolint:containedctx // of the daemon, not of the stream a command came by
	exec   Executor
	ledger *ledger.Ledger
	spool  *spool.Spool
	now    func() time.Time
	logger *slog.Logger
	failed func(error) // the hub has to send the command again
	pause  func(try int) time.Duration

	places chan struct{}
	wg     sync.WaitGroup

	mu    sync.Mutex
	lanes map[string][]*hostpb.Command // a key exists while its goroutine runs
}

// take records a command and runs it, or answers for one that ran already.
func (r *runner) take(c *hostpb.Command) error {
	run, out, err := r.ledger.Receive(c)
	if err != nil {
		return err
	}

	if !run {
		if out.State == "" {
			return nil // it runs now and will answer by itself
		}

		return r.answer(c.GetId(), out)
	}

	lane := laneOf(c)

	r.mu.Lock()
	defer r.mu.Unlock()

	waiting, busy := r.lanes[lane]
	r.lanes[lane] = append(waiting, c)

	if !busy {
		r.wg.Go(func() { r.drain(lane) })
	}

	return nil
}

// laneOf keeps the order inside one mission or one spec. A stop goes past the
// launch it has to end.
func laneOf(c *hostpb.Command) string {
	switch b := c.GetBody().(type) {
	case *hostpb.Command_Launch:
		return b.Launch.GetMissionId()
	case *hostpb.Command_Stop:
		return "stop " + b.Stop.GetMissionId()
	case *hostpb.Command_Answers:
		return b.Answers.GetMissionId()
	case *hostpb.Command_Input:
		return b.Input.GetMissionId()
	case *hostpb.Command_GetFile:
		return b.GetFile.GetMissionId()
	case *hostpb.Command_BranchSettled:
		return b.BranchSettled.GetMissionId()
	case *hostpb.Command_SpecText:
		return "spec " + b.SpecText.GetProject() + " " + b.SpecText.GetSpecId()
	default:
		return ""
	}
}

func (r *runner) drain(lane string) {
	for {
		r.mu.Lock()

		waiting := r.lanes[lane]
		if len(waiting) == 0 {
			delete(r.lanes, lane)
			r.mu.Unlock()

			return
		}

		c := waiting[0]
		r.lanes[lane] = waiting[1:]
		r.mu.Unlock()

		if err := r.run(c); err != nil {
			r.logger.Error("a command of the hub is not settled", slog.String("id", c.GetId()), slog.Any("error", err))
			r.failed(err)
		}
	}
}

func (r *runner) run(c *hostpb.Command) error {
	if c.GetStop() == nil {
		select {
		case r.places <- struct{}{}:
			defer func() { <-r.places }()
		case <-r.ctx.Done():
		}
	}

	if !r.start(c) {
		r.ledger.Release(c.GetId())

		return nil
	}

	out := r.execute(c)
	if err := r.ledger.Finish(c.GetId(), out); err != nil {
		return err
	}

	return r.answer(c.GetId(), out)
}

// start writes down that a command runs. While the disk is full it tries again: the
// commands behind this one belong to the same mission and must not go first. It
// returns false when the daemon ends.
func (r *runner) start(c *hostpb.Command) bool {
	for try := 0; r.ctx.Err() == nil; try++ {
		err := r.ledger.Start(c.GetId())
		if err == nil {
			return true
		}

		r.logger.Error("a command of the hub has to wait", slog.String("id", c.GetId()), slog.Any("error", err))
		sleep(r.ctx, r.pause(try))
	}

	return false
}

func (r *runner) execute(c *hostpb.Command) (out ledger.Outcome) {
	defer func() {
		if rec := recover(); rec != nil {
			r.logger.Error("a command panicked", slog.String("id", c.GetId()), slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))

			out = ledger.Outcome{State: ledger.StateUncertain, Reason: "an error in the daemon"}
		}
	}()

	return r.exec.Execute(r.ctx, c)
}

// answer tells the hub how a command ended. Told again, it replaces what has not
// gone out yet.
func (r *runner) answer(id string, out ledger.Outcome) error {
	payload, err := json.Marshal(struct {
		CommandID string `json:"command_id"`
		ledger.Outcome
	}{id, out})
	if err != nil {
		return fmt.Errorf("daemon: outcome: %w", err)
	}

	_, err = r.spool.Add(&hostpb.Item{Kind: kindOutcome, At: r.now().UTC().Format(api.HostTime), Payload: payload}, kindOutcome+" "+id)

	return err
}

// wait returns when nothing runs any more, or with ctx's error.
func (r *runner) wait(ctx context.Context) error {
	done := make(chan struct{})

	go func() {
		defer close(done)

		r.wg.Wait()
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("daemon: commands still running: %w", context.Cause(ctx))
	}
}
