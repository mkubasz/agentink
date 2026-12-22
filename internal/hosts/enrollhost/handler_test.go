package enrollhost_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	vps1     = "vps-1"
	installA = "install-aaaaaaaaaaaaaaaa"
	installB = "install-bbbbbbbbbbbbbbbb"
)

type memLog struct {
	err    error
	mu     sync.Mutex
	events []eventlog.Envelope
}

func (l *memLog) Append(e eventlog.Envelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.err != nil {
		return l.err
	}

	l.events = append(l.events, e)

	return nil
}

type fakeMissions struct {
	live  int
	ended []string
}

func (m *fakeMissions) Live(string) int { return m.live }

func (m *fakeMissions) End(_ context.Context, host string) error {
	m.ended = append(m.ended, host)

	return nil
}

type hub struct {
	*enrollhost.Handler

	hosts    *domain.Hosts
	log      *memLog
	missions *fakeMissions
	now      time.Time
	out      bytes.Buffer // what it logged
}

func newHub(t *testing.T) *hub {
	t.Helper()

	h := &hub{hosts: domain.NewHosts(), log: &memLog{}, missions: &fakeMissions{}, now: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)}
	b := bus.New(h.log, nil)
	b.Subscribe("hosts", func(_ context.Context, e eventlog.Envelope) error { return h.hosts.Apply(e) })

	known := func(slug string) bool { return slug == "agentink" || slug == "other" }
	h.Handler = enrollhost.New(b, h.hosts, func() time.Time { return h.now }, known, h.missions, slog.New(slog.NewTextHandler(&h.out, nil)))

	return h
}

func (h *hub) code(t *testing.T, name string, projects ...string) string {
	t.Helper()

	c, err := h.Add(t.Context(), enrollhost.Add{Name: name, Projects: projects})
	if err != nil {
		t.Fatal(err)
	}

	return c.Secret
}

func (h *hub) join(t *testing.T, code, install string) enrollhost.Ticket {
	t.Helper()

	ticket, err := h.Join(t.Context(), enrollhost.Join{Code: code, InstallID: install, Version: "v1"})
	if err != nil {
		t.Fatal(err)
	}

	return ticket
}

// call is a call of a machine; it returns the host the hub took it for.
func (h *hub) call(t *testing.T, token, install, protocol string) (string, error) {
	t.Helper()

	md := metadata.Pairs(grpcapi.MetaAuthorization, "Bearer "+token, grpcapi.MetaInstall, install, grpcapi.MetaProtocol, protocol)
	ctx, err := h.Authorize(metadata.NewIncomingContext(t.Context(), md), hostpb.HostLink_Push_FullMethodName)

	return domain.CallingHost(ctx), err
}

func wantRefusal(t *testing.T, err error, code codes.Code, reason string) {
	t.Helper()

	if status.Code(err) != code || grpcapi.Reason(err) != reason {
		t.Fatalf("got %v (%s), want %s %s", err, grpcapi.Reason(err), code, reason)
	}
}

func TestEnrollHost_SecondJoinKeepsOneHost(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	first := h.join(t, h.code(t, vps1, "agentink"), installA)
	code := h.code(t, vps1)

	// Asking for a new code does not cut the machine off.
	if _, err := h.call(t, first.Token, installA, "1"); err != nil {
		t.Fatalf("the old token before the join: %v", err)
	}

	second := h.join(t, code, installA)

	if hosts := h.hosts.List(); len(hosts) != 1 || hosts[0].Name != vps1 || !slices.Equal(hosts[0].Projects, []string{"agentink"}) {
		t.Fatalf("hosts = %+v", hosts)
	}

	if !slices.Equal(second.Projects, []string{"agentink"}) {
		t.Fatalf("projects after the second join = %v", second.Projects)
	}

	if name, err := h.call(t, second.Token, installA, "1"); err != nil || name != vps1 {
		t.Fatalf("the new token: %q, %v", name, err)
	}

	_, err := h.call(t, first.Token, installA, "1")
	wantRefusal(t, err, codes.Unauthenticated, grpcapi.ReasonTokenUnknown)

	// The same installation under another name would be one machine shown twice.
	_, err = h.Join(t.Context(), enrollhost.Join{Code: h.code(t, "vps-2"), InstallID: installA})
	if !errors.Is(err, domain.ErrOtherName) || !strings.Contains(err.Error(), vps1) {
		t.Fatalf("join under another name: %v", err)
	}
}

func TestEnrollHost_CodeDiesAfterFiveTries(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	code := h.code(t, vps1)
	guess := func(code string) error {
		_, err := h.Join(t.Context(), enrollhost.Join{Code: code, InstallID: installA})

		return err
	}

	for range 4 {
		if err := guess("WRONG"); !errors.Is(err, domain.ErrCode) {
			t.Fatal(err)
		}
	}

	// Four wrong tries leave it alive, also in lower case and with spaces round it.
	if err := guess(" " + strings.ToLower(code) + "\n"); err != nil {
		t.Fatalf("after four wrong tries: %v", err)
	}

	if err := guess(code); !errors.Is(err, domain.ErrCode) {
		t.Fatalf("a used code: %v", err)
	}

	code = h.code(t, vps1)

	for range 5 {
		_ = guess("WRONG")
	}

	if err := guess(code); !errors.Is(err, domain.ErrCode) {
		t.Fatalf("after five wrong tries: %v", err)
	}

	if err := guess(h.code(t, vps1)); err != nil {
		t.Fatalf("a new code: %v", err)
	}

	code = h.code(t, vps1)
	h.now = h.now.Add(10 * time.Minute)

	if err := guess(code); !errors.Is(err, domain.ErrCode) {
		t.Fatalf("after ten minutes: %v", err)
	}

	_, err := h.JoinRPC(t.Context(), &hostpb.JoinRequest{Code: "WRONG", InstallId: installA})
	wantRefusal(t, err, codes.InvalidArgument, grpcapi.ReasonCodeInvalid)
}

func TestEnrollHost_CodeIsUsedOnce(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	code := h.code(t, vps1)

	var (
		wg sync.WaitGroup
		mu sync.Mutex
		ok int
	)

	for range 4 {
		wg.Go(func() {
			if _, err := h.Join(context.Background(), enrollhost.Join{Code: code, InstallID: installA}); err == nil {
				mu.Lock()
				defer mu.Unlock()

				ok++
			}
		})
	}

	wg.Wait()

	if ok != 1 {
		t.Fatalf("one code gave %d tokens", ok)
	}
}

func TestEnrollHost_OtherInstallIsRefused(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	ticket := h.join(t, h.code(t, vps1), installA)

	_, err := h.call(t, ticket.Token, installB, "1")
	wantRefusal(t, err, codes.PermissionDenied, grpcapi.ReasonInstallMismatch)

	// It is shown, and the real machine's next call does not hide it.
	if _, err := h.call(t, ticket.Token, installA, "1"); err != nil {
		t.Fatal(err)
	}

	if got := h.hosts.View(vps1).Warnings; !slices.Equal(got, []string{api.HostWarnInstallMismatch}) {
		t.Fatalf("warnings = %v", got)
	}

	// Nor does another installation take the name with a code of its own.
	if _, err := h.Join(t.Context(), enrollhost.Join{Code: h.code(t, vps1), InstallID: installB}); !errors.Is(err, domain.ErrOtherInstall) {
		t.Fatalf("join of another installation: %v", err)
	}

	// After a revoke it may.
	if err := h.Revoke(t.Context(), vps1, false); err != nil {
		t.Fatal(err)
	}

	h.join(t, h.code(t, vps1), installB)

	if got := h.hosts.View(vps1); len(got.Warnings) != 0 || len(got.Projects) != 0 {
		t.Fatalf("a machine registered again = %+v", got)
	}
}

func TestEnrollHost_RevokedTokenIsRefused(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	ticket := h.join(t, h.code(t, vps1, "agentink"), installA)

	if err := h.Revoke(t.Context(), vps1, false); err != nil {
		t.Fatal(err)
	}

	// Also with a wrong install and protocol: it has to learn that it is out.
	_, err := h.call(t, ticket.Token, installB, "9")
	wantRefusal(t, err, codes.PermissionDenied, grpcapi.ReasonHostRevoked)

	if h.hosts.Granted(vps1, "agentink") || h.hosts.View(vps1).Reach != api.HostRevoked {
		t.Fatalf("after revoke: %+v", h.hosts.View(vps1))
	}

	if err := h.Allow(t.Context(), vps1, "agentink"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("allow on a revoked machine: %v", err)
	}

	// The same name registered again does not bring the old token back, and a
	// hub that replays its log still knows it.
	h.join(t, h.code(t, vps1), installA)

	replayed := domain.NewHosts()
	for _, e := range h.log.events {
		if err := replayed.Apply(e); err != nil {
			t.Fatal(err)
		}
	}

	for name, hosts := range map[string]*domain.Hosts{"live": h.hosts, "replayed": replayed} {
		if r, revoked, ok := hosts.ByToken(ticket.Token); !ok || !revoked || r.Name != vps1 {
			t.Errorf("%s: the old token is %v, revoked %v, of %q", name, ok, revoked, r.Name)
		}
	}
}

func TestEnrollHost_RevokeRefusesWithRunningMission(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	ticket := h.join(t, h.code(t, vps1), installA)
	h.missions.live = 1

	if err := h.Revoke(t.Context(), vps1, false); !errors.Is(err, domain.ErrLive) {
		t.Fatalf("revoke with a running mission: %v", err)
	}

	if _, err := h.call(t, ticket.Token, installA, "1"); err != nil {
		t.Fatalf("the refused revoke took the token: %v", err)
	}

	if err := h.Revoke(t.Context(), vps1, true); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(h.missions.ended, []string{vps1}) || h.hosts.View(vps1).Reach != api.HostRevoked {
		t.Fatalf("--stop: ended %v, %+v", h.missions.ended, h.hosts.View(vps1))
	}
}

func TestEnrollHost_ProtocolMismatchIsShown(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	ticket := h.join(t, h.code(t, vps1), installA)

	for _, protocol := range []string{"2", "", "x"} {
		_, err := h.call(t, ticket.Token, installA, protocol)
		wantRefusal(t, err, codes.FailedPrecondition, grpcapi.ReasonProtocolMismatch)

		if got := h.hosts.View(vps1).Reach; got != api.HostIncompatible {
			t.Fatalf("protocol %q: reach %q", protocol, got)
		}
	}

	if _, err := h.call(t, ticket.Token, installA, "1"); err != nil || h.hosts.View(vps1).Reach == api.HostIncompatible {
		t.Fatalf("after an upgrade: %v, %+v", err, h.hosts.View(vps1))
	}
}

func TestEnrollHost_DoubledOrMissingTokenIsUnknown(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	ticket := h.join(t, h.code(t, vps1), installA)
	h.code(t, "vps-2") // registered and never joined: no token of its own

	for name, md := range map[string]metadata.MD{
		"none":      {},
		"empty":     metadata.Pairs(grpcapi.MetaAuthorization, "Bearer "),
		"no bearer": metadata.Pairs(grpcapi.MetaAuthorization, ticket.Token),
		"twice":     metadata.Pairs(grpcapi.MetaAuthorization, "Bearer "+ticket.Token, grpcapi.MetaAuthorization, "Bearer "+ticket.Token),
	} {
		_, err := h.Authorize(metadata.NewIncomingContext(t.Context(), md), "")
		if grpcapi.Reason(err) != grpcapi.ReasonTokenUnknown {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEnrollHost_RefusesBadInput(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	for name, tc := range map[string]struct {
		cmd  enrollhost.Add
		want error
	}{
		"name":           {enrollhost.Add{Name: "VPS 1"}, domain.ErrBadName},
		"ssh option":     {enrollhost.Add{Name: vps1, SSH: "-oProxyCommand=x@h"}, domain.ErrBadAddress},
		"ssh host":       {enrollhost.Add{Name: vps1, SSH: "vps@-x"}, domain.ErrBadAddress},
		"ssh with space": {enrollhost.Add{Name: vps1, SSH: "vps@h -x"}, domain.ErrBadAddress},
		"project":        {enrollhost.Add{Name: vps1, Projects: []string{"nope"}}, domain.ErrNoProject},
	} {
		if _, err := h.Add(t.Context(), tc.cmd); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if len(h.log.events) != 0 {
		t.Errorf("a refused machine left %d events", len(h.log.events))
	}

	for _, addr := range []string{"vps@vps-1.example:22", "vps@10.0.0.4", "vps@[::1]:2222"} {
		if err := domain.CheckSSH(addr); err != nil {
			t.Errorf("%s: %v", addr, err)
		}
	}

	if _, err := h.Join(t.Context(), enrollhost.Join{Code: h.code(t, vps1), InstallID: "x"}); !errors.Is(err, domain.ErrBadInstall) {
		t.Errorf("bad install id: %v", err)
	}
}

// TestEnrollHost_RevokeReachesMachineWithOlderToken: the reply of the last join
// was lost, so the machine still holds the token before it.
func TestEnrollHost_RevokeReachesMachineWithOlderToken(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	held := h.join(t, h.code(t, vps1), installA)
	h.join(t, h.code(t, vps1), installA)

	// Another machine in the same trouble, which nobody revokes.
	const vps2 = "vps-2"

	other := h.join(t, h.code(t, vps2), installB)
	h.join(t, h.code(t, vps2), installB)

	if err := h.Revoke(t.Context(), vps1, false); err != nil {
		t.Fatal(err)
	}

	_, err := h.call(t, held.Token, installA, "1")
	wantRefusal(t, err, codes.PermissionDenied, grpcapi.ReasonHostRevoked)

	_, err = h.call(t, other.Token, installB, "1")
	wantRefusal(t, err, codes.Unauthenticated, grpcapi.ReasonTokenUnknown)
}

// TestEnrollHost_CodeAgesWhileTheMacSleeps: Go's other clock stands still in
// sleep, so the stored time must be the wall clock alone.
func TestEnrollHost_CodeAgesWhileTheMacSleeps(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	h.now = time.Now()
	h.code(t, vps1)

	if at := h.log.events[0].At; strings.Contains(at.String(), "m=") {
		t.Fatalf("the time of the code is %s", at)
	}
}

func TestEnrollHost_StorageErrorIsLoggedNotSent(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	code := h.code(t, vps1)
	h.log.err = errors.New("no space left on device")

	_, err := h.JoinRPC(t.Context(), &hostpb.JoinRequest{Code: code, InstallId: installA})
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "space") {
		t.Fatalf("the machine got %v", err)
	}

	if !strings.Contains(h.out.String(), "no space left") {
		t.Fatalf("the hub logged %q", h.out.String())
	}
}

func TestEnrollHost_KeepsAddressAndCleansVersion(t *testing.T) {
	t.Parallel()

	h := newHub(t)

	const addr = "vps@vps-1.example:22"

	if _, err := h.Add(t.Context(), enrollhost.Add{Name: vps1, SSH: addr}); err != nil {
		t.Fatal(err)
	}

	_, err := h.Join(t.Context(), enrollhost.Join{Code: h.code(t, vps1), InstallID: installA, Version: "v1\x1b[2J\n" + strings.Repeat("x", 100)})
	if err != nil {
		t.Fatal(err)
	}

	if got := h.hosts.View(vps1); got.SSH != addr || !strings.HasPrefix(got.Version, "v1[2Jx") || len(got.Version) != 64 {
		t.Fatalf("host = %+v", got)
	}

	// Registered again after a revoke it is still the machine at that address.
	if err := h.Revoke(t.Context(), vps1, false); err != nil {
		t.Fatal(err)
	}

	h.code(t, vps1)

	if got := h.hosts.View(vps1); got.SSH != addr || got.Version != "" {
		t.Fatalf("host registered again = %+v", got)
	}
}

// `agentink-cli host ssh` (contract section 9): the address the tunnel and the branch fetch use
// comes from the owner, is checked like the one of `add`, and is in the log.
func TestEnrollHost_AddressIsSetByTheOwner(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	h.code(t, vps1)

	if err := h.SetAddress(t.Context(), vps1, "vps@vps-1.example:2222"); err != nil {
		t.Fatal(err)
	}

	if got := h.hosts.View(vps1).SSH; got != "vps@vps-1.example:2222" {
		t.Fatalf("ssh = %q", got)
	}

	last := h.log.events[len(h.log.events)-1]
	if last.Type != domain.EventHostAddressSet || last.Subject != "host/"+vps1 || string(last.Data) != `{"name":"vps-1","ssh":"vps@vps-1.example:2222"}` {
		t.Fatalf("logged %s %s %s", last.Type, last.Subject, last.Data)
	}

	if err := h.SetAddress(t.Context(), vps1, "-oProxyCommand=x@y"); !errors.Is(err, domain.ErrBadAddress) {
		t.Fatalf("an address that is an option: %v", err)
	}

	if err := h.SetAddress(t.Context(), "vps-9", "vps@vps-9.example"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an unknown machine: %v", err)
	}
}

type fakeBranches struct {
	notOut  []string
	revoked []string
}

func (b *fakeBranches) NotOut(string) []string { return b.notOut }

func (b *fakeBranches) Revoked(_ context.Context, host string) error {
	b.revoked = append(b.revoked, host)

	return nil
}

// Contract section 8, Revoke: every branch not out is named, and without --stop
// the machine stays.
func TestEnrollHost_RevokeNamesBranchesNotOut(t *testing.T) {
	t.Parallel()

	h := newHub(t)
	h.join(t, h.code(t, vps1), installA)

	branches := &fakeBranches{notOut: []string{"agentink/INK-30 (waiting)", "agentink/INK-31 (held)"}}
	h.SetBranches(branches)

	err := h.Revoke(t.Context(), vps1, false)
	if !errors.Is(err, domain.ErrLive) || !strings.Contains(err.Error(), "agentink/INK-30 (waiting)") || !strings.Contains(err.Error(), "agentink/INK-31 (held)") {
		t.Fatalf("revoke with branches not out: %v", err)
	}

	if h.hosts.View(vps1).Reach == api.HostRevoked || len(branches.revoked) > 0 {
		t.Fatal("the refused revoke took the machine")
	}

	if err := h.Revoke(t.Context(), vps1, true); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(branches.revoked, []string{vps1}) || h.hosts.View(vps1).Reach != api.HostRevoked {
		t.Fatalf("--stop: branches told %v, %+v", branches.revoked, h.hosts.View(vps1))
	}
}
