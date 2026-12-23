package enrollhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

// Publisher is the bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Missions is what revoking needs to know about a machine's missions.
type Missions interface {
	// Live counts the missions that run there, or may.
	Live(host string) int
	// End stops them and marks as failed what did not stop before ctx ended.
	End(ctx context.Context, host string) error
}

// Branches is what revoking needs to know about a machine's branches (INK-19
// contract, section 8).
type Branches interface {
	// NotOut names the machine's branches that are neither pushed nor dropped.
	NotOut(host string) []string
	// Revoked lets them go: a waiting one fails, every one belongs to no machine.
	Revoked(ctx context.Context, host string) error
}

// Handler registers machines and checks their calls.
type Handler struct {
	bus      Publisher
	hosts    *domain.Hosts
	now      func() time.Time
	logger   *slog.Logger
	project  func(slug string) bool
	missions Missions
	branches Branches

	mu    sync.Mutex     // one change at a time: a code is used once
	tries map[string]int // wrong codes since a machine's code was made
}

// New wires the slice. project says whether the hub has a project; with no
// missions a machine is taken to run none.
func New(bus Publisher, hosts *domain.Hosts, now func() time.Time, project func(slug string) bool, missions Missions, logger *slog.Logger) *Handler {
	if now == nil {
		now = time.Now
	}

	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	return &Handler{bus: bus, hosts: hosts, now: now, project: project, missions: missions, logger: logger, tries: map[string]int{}}
}

// SetBranches wires the branches a revoke names; call it before the first call.
func (h *Handler) SetBranches(b Branches) { h.branches = b }

// Add registers a machine and returns its code. For one that is registered
// already it makes a new code and leaves its token working until the next join.
func (h *Handler) Add(ctx context.Context, cmd Add) (Code, error) {
	if err := errors.Join(domain.CheckName(cmd.Name), domain.CheckSSH(cmd.SSH), h.checkProjects(cmd.Projects)); err != nil {
		return Code{}, err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	secret, hash := domain.NewSecret(codeBytes)
	expires := h.now().Add(domain.CodeLife)

	if err := h.publish(ctx, domain.EventHostAdded, cmd.Name, domain.Added{Name: cmd.Name, CodeHash: hash, SSH: cmd.SSH}); err != nil {
		return Code{}, err
	}

	delete(h.tries, cmd.Name)

	if err := h.grant(ctx, cmd.Name, cmd.Projects); err != nil {
		return Code{}, err
	}

	return Code{Secret: secret, ExpiresAt: expires}, nil
}

// Allow lets a machine see one more project.
func (h *Handler) Allow(ctx context.Context, name, project string) error {
	if err := h.checkProjects([]string{project}); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if r, ok := h.hosts.Get(name); !ok || r.Revoked {
		return fmt.Errorf("%w: %q", domain.ErrNotFound, name)
	}

	return h.grant(ctx, name, []string{project})
}

func (h *Handler) checkProjects(slugs []string) error {
	for _, slug := range slugs {
		if h.project == nil || !h.project(slug) {
			return fmt.Errorf("%w: %q", domain.ErrNoProject, slug)
		}
	}

	return nil
}

func (h *Handler) grant(ctx context.Context, name string, projects []string) error {
	r, _ := h.hosts.Get(name)
	all := append(slices.Clone(r.Projects), projects...)
	slices.Sort(all)

	if all = slices.Compact(all); len(all) == len(r.Projects) {
		return nil
	}

	return h.publish(ctx, domain.EventHostProjectsSet, name, domain.ProjectsSet{Name: name, Projects: all})
}

// Revoke ends a machine's access at once; a second time it does nothing. While
// missions run there it refuses, unless stop asks to end them first.
func (h *Handler) Revoke(ctx context.Context, name string, stop bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	r, ok := h.hosts.Get(name)
	if !ok {
		return fmt.Errorf("%w: %q", domain.ErrNotFound, name)
	}

	if r.Revoked {
		return nil
	}

	if err := h.endMissions(ctx, name, stop); err != nil {
		return err
	}

	if err := h.publish(ctx, domain.EventHostRevoked, name, domain.Revoked{Name: name}); err != nil {
		return err
	}

	if h.branches == nil {
		return nil
	}

	if err := h.branches.Revoked(ctx, name); err != nil {
		return fmt.Errorf("enrollhost: the branches of %s: %w", name, err)
	}

	return nil
}

// SetAddress sets where the Mac reaches a machine over SSH: its tunnel and the
// fetch of its branches use it.
func (h *Handler) SetAddress(ctx context.Context, name, ssh string) error {
	if ssh == "" {
		return domain.ErrBadAddress
	}

	if err := domain.CheckSSH(ssh); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if r, ok := h.hosts.Get(name); !ok || r.Revoked {
		return fmt.Errorf("%w: %q", domain.ErrNotFound, name)
	}

	return h.publish(ctx, domain.EventHostAddressSet, name, domain.AddressSet{Name: name, SSH: ssh})
}

func (h *Handler) endMissions(ctx context.Context, name string, stop bool) error {
	live, branches := 0, []string(nil)
	if h.missions != nil {
		live = h.missions.Live(name)
	}

	if h.branches != nil {
		branches = h.branches.NotOut(name)
	}

	if live == 0 && len(branches) == 0 {
		return nil
	}

	if !stop {
		return fmt.Errorf("%w: %s (--stop ends them)", domain.ErrLive, stays(name, live, branches))
	}

	if live == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, stopDeadline)
	defer cancel()

	if err := h.missions.End(ctx, name); err != nil {
		return fmt.Errorf("enrollhost: end the missions of %s: %w", name, err)
	}

	return nil
}

// stays says what a revoke would end and leave behind.
func stays(name string, live int, branches []string) string {
	var parts []string
	if live > 0 {
		parts = append(parts, fmt.Sprintf("%d on %s", live, name))
	}

	if len(branches) > 0 {
		parts = append(parts, fmt.Sprintf("branches not on GitHub, whose commits stay on %s: %s", name, strings.Join(branches, ", ")))
	}

	return strings.Join(parts, "; ")
}

// Join exchanges a code for a token. The same installation may join again with a
// new code: its record and token are renewed and the old token stops working.
func (h *Handler) Join(ctx context.Context, cmd Join) (Ticket, error) {
	if err := domain.CheckInstall(cmd.InstallID); err != nil {
		return Ticket{}, err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	r, err := h.spendCode(strings.ToUpper(strings.TrimSpace(cmd.Code)))
	if err != nil {
		return Ticket{}, err
	}

	// One installation is one machine, and the other way round. The code stays
	// open: it was right, only used in the wrong place.
	if r.InstallID != "" && r.InstallID != cmd.InstallID {
		return Ticket{}, fmt.Errorf("%w: revoke %s first", domain.ErrOtherInstall, r.Name)
	}

	if other, ok := h.hosts.ByInstall(cmd.InstallID); ok && other.Name != r.Name {
		return Ticket{}, fmt.Errorf("%w: %s", domain.ErrOtherName, other.Name)
	}

	token, hash := domain.NewSecret(tokenBytes)
	joined := domain.Joined{Name: r.Name, InstallID: cmd.InstallID, TokenHash: hash, Version: clip(cmd.Version)}

	if err := h.publish(ctx, domain.EventHostJoined, r.Name, joined); err != nil {
		return Ticket{}, err
	}

	return Ticket{Host: r.Name, Token: token, Projects: r.Projects}, nil
}

// spendCode finds the machine of a code. A wrong code counts against every open
// one, because nobody can say which was meant.
func (h *Handler) spendCode(code string) (domain.Record, error) {
	r, open, ok := h.hosts.ByCode(code, h.now())
	if ok && h.tries[r.Name] < maxTries {
		return r, nil
	}

	for _, name := range open {
		h.tries[name]++
	}

	return domain.Record{}, domain.ErrCode
}

// clip holds a machine's own words to one short printable line.
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}

		return r
	}, plaintext.Line(s))

	return s[:min(len(s), maxVersion)]
}
