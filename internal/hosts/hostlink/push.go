package hostlink

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// projectKinds are the kinds that mean nothing outside a project. The others may
// come without one, from a session opened by hand outside any.
var projectKinds = []string{"mission", "changes", "file", "branch", "spec", "note", "question", "withdraw"}

// Push applies a batch in order and stops at the first item that cannot be
// applied now: the reply then ends before it, and the machine sends the rest
// again. So the cursor never passes an item that was not settled.
func (h *Handler) Push(ctx context.Context, req *hostpb.PushRequest) (*hostpb.PushReply, error) {
	host := domain.CallingHost(ctx)
	l := h.link(host)

	l.settling.Lock()
	defer l.settling.Unlock()

	reply, revoked := &hostpb.PushReply{}, false

	for _, it := range req.GetItems() {
		// A machine taken off halfway keeps the rest in its spool. Without projects it
		// would hear a refusal, and that is final.
		if r, _ := h.hosts.Get(host); r.Revoked {
			revoked = true

			break
		}

		out, err := h.take(ctx, host, l, it)
		if err != nil {
			h.logger.Error("an item of a machine was not applied", slog.String("host", host), slog.String("kind", oneLine(it.GetKind(), maxWord)),
				slog.Uint64("n", it.GetSeq().GetN()), slog.Any("error", err))

			break
		}

		reply.Results = append(reply.Results, &hostpb.ItemResult{Seq: it.GetSeq(), State: out.State, Reason: out.Reason})
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	h.see(l, req.GetState())

	// The machine counted before it knew what becomes of this batch.
	if req.GetState() != nil {
		l.record.Waiting = max(0, l.record.Waiting-len(reply.GetResults()))
	}

	// Stored also after a batch that moved nothing: when the disk is full the call
	// fails, and a failed call does not make the machine set its item aside.
	if err := h.save(host, l); err != nil {
		h.logger.Error("the cursor of a machine was not stored", slog.String("host", host), slog.Any("error", err))

		return nil, status.Error(codes.Unavailable, "the hub cannot store now")
	}

	if revoked {
		return nil, errRevoked
	}

	return reply, nil
}

func (h *Handler) take(ctx context.Context, host string, l *link, it *hostpb.Item) (Outcome, error) {
	epoch, n := it.GetSeq().GetEpoch(), it.GetSeq().GetN()
	if n == 0 || !eventlog.ValidID(epoch) {
		return Outcome{State: Refused, Reason: "the item has no number"}, nil
	}

	l.mu.Lock()
	settled, before := l.record.Cursors.Settled(epoch, n), l.record.replay(epoch, n)
	l.mu.Unlock()

	if settled {
		return before, nil
	}

	// A call that was cancelled must not look like an item that failed.
	if err := ctx.Err(); err != nil {
		return Outcome{}, err //nolint:wrapcheck // only logged
	}

	out, err := h.apply(ctx, host, l, it)
	if err != nil {
		return Outcome{}, err
	}

	l.mu.Lock()
	l.record.Cursors.Settle(epoch, n)
	l.record.Cursors.Trim(epoch)

	if out.State == Refused {
		l.record.refuse(epoch, n, oneLine(out.Reason, maxReason))
	}
	l.mu.Unlock()

	return out, nil
}

func (h *Handler) apply(ctx context.Context, host string, l *link, it *hostpb.Item) (out Outcome, err error) {
	// One bad item must not cost the machine the whole call for ever: after a few
	// replies that end before it the machine sets it aside.
	defer func() {
		if rec := recover(); rec != nil {
			h.logger.Error("a sink panicked", slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))

			err = fmt.Errorf("hostlink: panic at %s", oneLine(it.GetKind(), maxWord))
		}
	}()

	switch project := it.GetProject(); {
	case it.GetKind() == kindOutcome:
		return h.takeOutcome(ctx, host, l, it)
	case it.GetKind() == kindSkipped:
		return h.takeSkipped(host, it), nil
	case it.GetKind() == kindGap:
		return h.takeGap(host, l, it), nil
	case project == "" && slices.Contains(projectKinds, it.GetKind()):
		return Outcome{State: Refused, Reason: "the item names no project"}, nil
	case project != "" && !h.hosts.Granted(host, project):
		return Outcome{State: Refused, Reason: "the machine may not see this project: agentink-cli host allow"}, nil
	}

	sink, ok := h.sinks[it.GetKind()]
	if !ok {
		return Outcome{State: Refused, Reason: "this hub does not take such items"}, nil
	}

	out, err = sink.Apply(ctx, host, h.item(it))
	if err != nil {
		return Outcome{}, fmt.Errorf("hostlink: %w", err)
	}

	switch out.State {
	case Accepted, Duplicate, Refused:
		return out, nil
	default:
		return Outcome{}, fmt.Errorf("hostlink: the sink answered %q", out.State)
	}
}

func (h *Handler) item(it *hostpb.Item) Item {
	at, err := time.Parse(time.RFC3339, it.GetAt())
	if err != nil {
		at = h.now()
	}

	return Item{
		Epoch: it.GetSeq().GetEpoch(), N: it.GetSeq().GetN(), Kind: it.GetKind(), Project: it.GetProject(), MissionID: it.GetMissionId(),
		At: at.UTC(), Payload: it.GetPayload(), Text: it.GetText(), Base: it.GetBase(),
	}
}

// takeOutcome ends the command that the machine has finished with.
func (h *Handler) takeOutcome(ctx context.Context, host string, l *link, it *hostpb.Item) (Outcome, error) {
	var p struct {
		CommandID string `json:"command_id"`
		State     string `json:"state"`
		Reason    string `json:"reason"`
	}

	if err := json.Unmarshal(it.GetPayload(), &p); err != nil || !slices.Contains([]string{Done, Refused, Uncertain}, p.State) {
		return Outcome{State: Refused, Reason: "not an outcome"}, nil //nolint:nilerr // final: the same bytes would come again
	}

	known, err := h.end(ctx, host, l, p.CommandID, Outcome{State: p.State, Reason: oneLine(p.Reason, maxReason)})
	if err != nil {
		return Outcome{}, err
	}

	if !known {
		return Outcome{State: Duplicate}, nil
	}

	return Outcome{State: Accepted}, nil
}

// takeSkipped records that an item is missing. The item itself is among the
// refused ones that the machine lists, so the owner sees it there.
func (h *Handler) takeSkipped(host string, it *hostpb.Item) Outcome {
	var p struct {
		Kind      string `json:"kind"`
		MissionID string `json:"mission_id"`
		Reason    string `json:"reason"`
	}

	_ = json.Unmarshal(it.GetPayload(), &p) // what cannot be read is logged as empty

	h.logger.Warn("a machine set an item aside", slog.String("host", host), slog.Uint64("n", it.GetSeq().GetN()),
		slog.String("kind", oneLine(p.Kind, maxWord)), slog.String("mission", oneLine(p.MissionID, maxWord)), slog.String("reason", oneLine(p.Reason, maxReason)))

	return Outcome{State: Accepted}
}
