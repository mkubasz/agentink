package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// RuntimeKindHost is the runtime of a mission on a registered machine (ADR 0022).
const RuntimeKindHost = "host"

// Where a mission on a machine was started.
const (
	OriginPanel    = "panel"
	OriginTerminal = "terminal"
)

// HostNoteUncertain is the note of a mission whose launch broke off: the agent may
// or may not run there.
const HostNoteUncertain = "uncertain"

// How a command ended on the machine.
const (
	HostDone      = "done"
	HostRefused   = "refused"
	HostUncertain = "uncertain"
)

const (
	handleHost    = "host"
	handleMission = "mission"
	hostOpWait    = 10 * time.Second
)

// Errors of missions on registered machines.
var (
	ErrHostPending      = errors.New("agents: the machine has not answered yet")
	ErrHostOffline      = errors.New("agents: the machine is not connected")
	ErrHostLimit        = errors.New("agents: the machine runs as many missions as it may")
	ErrHostSpecBusy     = errors.New("agents: the spec has a live mission on a machine already")
	ErrHostBranch       = errors.New("agents: the spec's branch is on another machine and not on GitHub")
	ErrHostIncompatible = errors.New("agents: the machine has another version of agentink-cli than the hub")
	ErrHostRefused      = errors.New("agents: the machine refused")
	ErrHostMission      = errors.New("agents: the mission is on another machine")
	ErrUnknownHost      = errors.New("agents: unknown machine")
)

// HostLaunch is what a machine needs to start a mission. It has no directory, no
// argv and no environment: the machine finds its own.
type HostLaunch struct {
	Project         string
	OriginURL       string
	SpecID          string
	Workflow        string
	Profile         string
	Model           string
	Effort          string
	SkipPermissions bool
	Prompt          string
	ModulesBlock    string
	Tags            []string
	IdempotencyKey  string
	AuthorName      string
	AuthorEmail     string
}

// HostInput is typed into the agent's terminal: a text or one key.
type HostInput struct{ Text, Key string }

// HostCommand asks a machine for one thing about one mission; exactly one of
// Launch, Stop and Input is set.
type HostCommand struct {
	MissionID string
	Launch    *HostLaunch
	Stop      bool
	Input     *HostInput
}

// HostOutcome is how a command ended: HostDone, HostRefused or HostUncertain.
type HostOutcome struct{ State, Reason string }

// HostReach is what the hub knows of a machine right now.
type HostReach struct {
	State string // one of api.Host…, empty for a machine nobody registered
	Limit int    // as the machine last said; 0 when it never did
}

// HostCommander hands commands to registered machines.
type HostCommander interface {
	// Enqueue stores the command; from then on it goes out, also after a restart.
	Enqueue(ctx context.Context, host string, cmd HostCommand) (id string, err error)
	// Wait returns how the command ended, or ErrHostPending when ctx ends first.
	Wait(ctx context.Context, host, id string) (HostOutcome, error)
	Reach(host string) HostReach
}

// HostRuntime controls missions on registered machines. A launch has no place in
// LaunchRequest, so dispatchmission sends that one itself.
type HostRuntime struct{ hosts HostCommander }

// NewHostRuntime controls missions through hosts.
func NewHostRuntime(hosts HostCommander) *HostRuntime { return &HostRuntime{hosts: hosts} }

var (
	_ Runtime   = (*HostRuntime)(nil)
	_ KeySender = (*HostRuntime)(nil)
)

// Kind returns "host".
func (*HostRuntime) Kind() string { return RuntimeKindHost }

// Capabilities are those that work through the link: the window itself is on the
// other machine.
func (*HostRuntime) Capabilities() RuntimeCapabilities {
	return RuntimeCapabilities{SupportsStop: true, SupportsSendInput: true, SupportsInteractiveTerminal: true}
}

// Launch always fails: a LaunchRequest holds a directory and argv of this machine.
func (*HostRuntime) Launch(context.Context, LaunchRequest) (LaunchHandle, error) {
	return LaunchHandle{}, fmt.Errorf("%w: a mission on a machine starts by a command", ErrUnsupportedOp)
}

// Inspect never asks the machine, which reports its missions by itself.
func (*HostRuntime) Inspect(context.Context, LaunchHandle) (InspectResult, error) {
	return InspectResult{State: InspectUnknown}, nil
}

// Focus names the machine: its window is not here.
func (*HostRuntime) Focus(_ context.Context, h LaunchHandle) (FocusResult, error) {
	return FocusResult{Hint: "the mission runs on " + h.Data[handleHost]}, nil
}

// SendInput types a message into the agent's terminal.
func (r *HostRuntime) SendInput(ctx context.Context, h LaunchHandle, text string) error {
	return r.input(ctx, h, HostInput{Text: text})
}

// SendKey presses one key in the agent's terminal.
func (r *HostRuntime) SendKey(ctx context.Context, h LaunchHandle, key string) error {
	return r.input(ctx, h, HostInput{Key: key})
}

// input goes only to a machine that is there: typed an hour later, the same words
// could answer another question.
func (r *HostRuntime) input(ctx context.Context, h LaunchHandle, in HostInput) error {
	if err := r.hosts.Reach(h.Data[handleHost]).Err(h.Data[handleHost]); err != nil {
		return err
	}

	return r.do(ctx, h, HostCommand{Input: &in})
}

// Stop asks the machine to end the mission, now or when it is back. ErrHostPending
// means that it has not said so yet; the mission is then not stopped.
func (r *HostRuntime) Stop(ctx context.Context, h LaunchHandle) error {
	return r.do(ctx, h, HostCommand{Stop: true})
}

func (r *HostRuntime) do(ctx context.Context, h LaunchHandle, cmd HostCommand) error {
	host := h.Data[handleHost]
	cmd.MissionID = h.Data[handleMission]

	id, err := r.hosts.Enqueue(ctx, host, cmd)
	if err != nil {
		return err //nolint:wrapcheck // the commander's errors name the machine
	}

	ctx, cancel := context.WithTimeout(ctx, hostOpWait)
	defer cancel()

	out, err := r.hosts.Wait(ctx, host, id)
	if err != nil {
		return err //nolint:wrapcheck // the commander's errors name the machine
	}

	return out.Err(host)
}

// Err is nil for a command that was carried out.
func (o HostOutcome) Err(host string) error {
	if o.State == HostDone {
		return nil
	}

	return &HostRefusalError{Host: host, Reason: o.Reason}
}

// HostRefusalError is a machine's answer that it did not carry a command out; it is
// ErrHostRefused.
type HostRefusalError struct{ Host, Reason string }

func (e *HostRefusalError) Error() string {
	return fmt.Sprintf("%v: %s: %s", ErrHostRefused, e.Host, e.Reason)
}

func (e *HostRefusalError) Unwrap() error { return ErrHostRefused }

// Err says why the machine cannot take a command now; nil when it can.
func (r HostReach) Err(host string) error {
	switch r.State {
	case api.HostConnected:
		return nil
	case "", api.HostRevoked:
		return fmt.Errorf("%w: %s", ErrUnknownHost, host)
	case api.HostIncompatible:
		return fmt.Errorf("%w: %s", ErrHostIncompatible, host)
	default:
		return fmt.Errorf("%w: %s", ErrHostOffline, host)
	}
}

// HostHandle addresses a mission on a machine.
func HostHandle(host, missionID string) LaunchHandle {
	return LaunchHandle{RuntimeKind: RuntimeKindHost, Data: map[string]string{handleHost: host, handleMission: missionID}}
}

// WaitingNote is the note of a launch that the machine has not taken up yet.
func WaitingNote(host string) string { return "waiting for " + host }

// StopWaitingNote is the note from Stop until the machine says that it ended the
// mission.
func StopWaitingNote(host string) string { return "stop is waiting for " + host }
