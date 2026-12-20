// Package hostlink is the hub's end of the link to a registered machine
// (ADR 0022): it takes what the machine sends, in order and again only after a
// crash, keeps the commands that wait for it, and knows whether it can be reached.
package hostlink

import (
	"context"
	"errors"
	"time"

	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// What became of an item, and what became of a command.
const (
	Accepted  = "accepted"
	Duplicate = "duplicate"
	Refused   = "refused"

	Done      = "done"
	Uncertain = "uncertain" // the machine stopped halfway: nobody knows whether it ran
)

// Kinds that the link itself takes; every other kind has a Sink.
const (
	kindOutcome = "outcome"
	kindSkipped = "skipped"
	kindGap     = "gap"
)

// Errors of the command queue.
var (
	ErrNoCommand   = errors.New("hostlink: no such command")
	ErrNoHost      = errors.New("hostlink: the machine is not registered")
	ErrNoAttention = errors.New("hostlink: nothing with this id waits for the owner")
)

// Sink takes the items of one kind. Apply wrote everything, or it returns an
// error and wrote nothing: the item then comes again. A refusal is an Outcome and
// is final.
//
// The cursor is stored after the whole batch. When the hub dies before that, the
// items of the batch come once more, up to 200 of them: a sink has to know an item
// that it has written by what is in it, or by its epoch and number.
type Sink interface {
	Apply(ctx context.Context, host string, it Item) (Outcome, error)
}

// Item is what a machine sends.
type Item struct {
	Epoch     string
	N         uint64
	Kind      string
	Project   string // granted to the machine, or empty where the kind allows it
	MissionID string
	At        time.Time
	Payload   []byte // JSON
	Text      []byte // the raw text of a spec, a note or a file
	Base      []byte // the text it was made from
}

// Outcome is an answer with its reason.
type Outcome struct{ State, Reason string }

// Listed hears what a machine lists when it connects, once the commands it never
// got have ended; waiting names the missions with a command still on its way there.
type Listed func(ctx context.Context, host string, missions []*hostpb.HostMission, waiting map[string]bool) error

// Settled is told how a command ended, before the command is forgotten. An error
// means that it will be told again.
type Settled func(ctx context.Context, host string, cmd *hostpb.Command, out Outcome) error
