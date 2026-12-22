// Package domain is the hosts context: the machines that may run agents for this
// hub, what each may see, and how it proves who it is (ADR 0022).
package domain

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Event types about machines.
const (
	EventHostAdded       = "HostAdded"
	EventHostJoined      = "HostJoined"
	EventHostRevoked     = "HostRevoked"
	EventHostProjectsSet = "HostProjectsSet"
	EventHostAddressSet  = "HostAddressSet"
)

// HubProject is the log of hub-wide events: a machine belongs to no repository.
const HubProject = "hub"

// CodeLife is how long a one-use code can be exchanged for a token.
const CodeLife = 10 * time.Minute

var (
	nameRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	installRe = regexp.MustCompile(`^[A-Za-z0-9-]{16,64}$`)
	// The address becomes an argument of ssh, so neither part may start with a hyphen.
	sshRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*@([A-Za-z0-9][A-Za-z0-9.-]*|\[[0-9A-Fa-f:]+\])(:[0-9]{1,5})?$`)
)

// Errors of the machine's life.
var (
	ErrBadName      = errors.New("hosts: a machine's name is lowercase letters, digits and hyphens, at most 32")
	ErrBadAddress   = errors.New("hosts: want an SSH address such as user@vps.example:22")
	ErrNotFound     = errors.New("hosts: no such machine")
	ErrNoProject    = errors.New("hosts: no such project")
	ErrLive         = errors.New("hosts: the machine has running missions")
	ErrCode         = errors.New("hosts: the code is wrong, used or older than 10 minutes, or dead after 5 wrong tries; `agentink-cli host add` gives a new one")
	ErrBadInstall   = errors.New("hosts: bad installation id")
	ErrOtherInstall = errors.New("hosts: another installation holds this name")
	ErrOtherName    = errors.New("hosts: this installation is registered under another name")
)

// Added is the payload of HostAdded. The code itself is never logged.
type Added struct {
	Name     string `json:"name"`
	CodeHash string `json:"code_hash"`
	SSH      string `json:"ssh,omitempty"`
}

// Joined is the payload of HostJoined. The token itself is never logged.
type Joined struct {
	Name      string `json:"name"`
	InstallID string `json:"install_id"`
	TokenHash string `json:"token_hash"`
	Version   string `json:"version"`
}

// Revoked is the payload of HostRevoked.
type Revoked struct {
	Name string `json:"name"`
}

// AddressSet is the payload of HostAddressSet: where the Mac reaches the machine
// over SSH, for its tunnel and for the fetch of its branches.
type AddressSet struct {
	Name string `json:"name"`
	SSH  string `json:"ssh"`
}

// ProjectsSet is the payload of HostProjectsSet: the whole list.
type ProjectsSet struct {
	Name     string   `json:"name"`
	Projects []string `json:"projects"`
}

// CheckName checks a machine's name.
func CheckName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrBadName, name)
	}

	return nil
}

// CheckSSH checks an SSH address; none is fine.
func CheckSSH(addr string) error {
	if addr != "" && !sshRe.MatchString(addr) {
		return fmt.Errorf("%w: got %q", ErrBadAddress, addr)
	}

	return nil
}

// CheckInstall checks the id that an installation made for itself.
func CheckInstall(id string) error {
	if !installRe.MatchString(id) {
		return ErrBadInstall
	}

	return nil
}

// NewSecret returns a random secret of n bytes in base32, and its hash.
func NewSecret(n int) (secret, hash string) {
	raw := make([]byte, n)
	_, _ = rand.Read(raw) // never fails: it ends the program instead

	secret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)

	return secret, Hash(secret)
}

// Hash is sha256 in hex: what the log keeps of a code or a token.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}

// Record is what the log says about one machine.
type Record struct {
	Name      string
	SSH       string
	InstallID string // empty until it joined
	Version   string
	Projects  []string
	Revoked   bool

	tokenHash string
	codeHash  string // empty once used
	codeAt    time.Time
}

// seen is what the hub noticed since it started; it is not in the log.
type seen struct {
	protocol        int
	incompatible    bool // the last call spoke a protocol the hub cannot read
	installMismatch bool
}

// Hosts is the projection of every machine, with what was seen of them.
type Hosts struct {
	mu       sync.RWMutex
	byName   map[string]Record
	replaced map[string]string // hash of a token that a later join replaced -> name
	revoked  map[string]string // hash of a revoked token, or of one it had replaced -> name
	seen     map[string]seen
}

// NewHosts returns an empty projection.
func NewHosts() *Hosts {
	return &Hosts{byName: map[string]Record{}, replaced: map[string]string{}, revoked: map[string]string{}, seen: map[string]seen{}}
}

// Apply folds the events about machines.
func (hs *Hosts) Apply(e eventlog.Envelope) error {
	switch e.Type {
	case EventHostAdded:
		return fold(hs, e, hs.added)
	case EventHostJoined:
		return fold(hs, e, hs.joined)
	case EventHostRevoked:
		return fold(hs, e, hs.revoke)
	case EventHostAddressSet:
		return fold(hs, e, func(a AddressSet, _ time.Time) {
			if r, ok := hs.byName[a.Name]; ok {
				r.SSH = a.SSH
				hs.byName[a.Name] = r
			}
		})
	case EventHostProjectsSet:
		return fold(hs, e, func(p ProjectsSet, _ time.Time) {
			if r, ok := hs.byName[p.Name]; ok {
				r.Projects = p.Projects
				hs.byName[p.Name] = r
			}
		})
	}

	return nil
}

func fold[T any](hs *Hosts, e eventlog.Envelope, apply func(T, time.Time)) error {
	var payload T
	if err := json.Unmarshal(e.Data, &payload); err != nil {
		return fmt.Errorf("hosts: bad %s in %s: %w", e.Type, e.ID, err)
	}

	hs.mu.Lock()
	defer hs.mu.Unlock()

	apply(payload, e.At)

	return nil
}

func (hs *Hosts) added(a Added, at time.Time) {
	r, ok := hs.byName[a.Name]
	if !ok || r.Revoked {
		r = Record{Name: a.Name, SSH: r.SSH}
	}

	r.codeHash, r.codeAt = a.CodeHash, at
	if a.SSH != "" {
		r.SSH = a.SSH
	}

	hs.byName[a.Name] = r
}

func (hs *Hosts) joined(j Joined, _ time.Time) {
	r, ok := hs.byName[j.Name]
	if !ok {
		return
	}

	if r.tokenHash != "" {
		hs.replaced[r.tokenHash] = j.Name
	}

	r.InstallID, r.tokenHash, r.Version, r.codeHash = j.InstallID, j.TokenHash, j.Version, ""
	hs.byName[j.Name] = r
	delete(hs.seen, j.Name)
}

func (hs *Hosts) revoke(v Revoked, _ time.Time) {
	r, ok := hs.byName[v.Name]
	if !ok {
		return
	}

	if r.tokenHash != "" {
		hs.revoked[r.tokenHash] = v.Name
	}

	// The reply of the last join may have been lost. The machine then still holds
	// the token before it, and has to learn of the revoke all the same.
	for hash, name := range hs.replaced {
		if name == v.Name {
			hs.revoked[hash] = name
			delete(hs.replaced, hash)
		}
	}

	r.Revoked, r.tokenHash, r.codeHash, r.Projects = true, "", "", nil
	hs.byName[v.Name] = r
	delete(hs.seen, v.Name)
}

// Get returns one machine's record.
func (hs *Hosts) Get(name string) (Record, bool) {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	r, ok := hs.byName[name]
	r.Projects = slices.Clone(r.Projects)

	return r, ok
}

// Granted says whether a machine may see a project.
func (hs *Hosts) Granted(name, project string) bool {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	return slices.Contains(hs.byName[name].Projects, project)
}

// ByToken finds whose token it is. revoked is true for a token that was valid
// once and was taken away, which the machine treats unlike an unknown one.
func (hs *Hosts) ByToken(token string) (r Record, revoked, ok bool) {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	got := Hash(token)

	for _, rec := range hs.byName {
		if same(rec.tokenHash, got) {
			return rec, false, true
		}
	}

	for hash, name := range hs.revoked {
		if same(hash, got) {
			return Record{Name: name}, true, true
		}
	}

	return Record{}, false, false
}

// ByInstall finds the machine that an installation is registered as.
func (hs *Hosts) ByInstall(id string) (Record, bool) {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	for _, r := range hs.byName {
		if r.InstallID == id && !r.Revoked {
			return r, true
		}
	}

	return Record{}, false
}

// ByCode finds the machine whose open code it is, and names every machine that
// has an open code, since a wrong guess counts against each of them.
func (hs *Hosts) ByCode(code string, now time.Time) (r Record, open []string, ok bool) {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	got := Hash(code)

	for name, rec := range hs.byName {
		if rec.codeHash == "" || now.Sub(rec.codeAt) >= CodeLife {
			continue
		}

		open = append(open, name)

		if same(rec.codeHash, got) {
			r, ok = rec, true
		}
	}

	return r, open, ok
}

func same(want, got string) bool {
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// SawProtocol notes the protocol of a machine's call and whether the hub reads it.
func (hs *Hosts) SawProtocol(name string, protocol int, readable bool) {
	hs.note(name, func(s *seen) { s.protocol, s.incompatible = protocol, !readable })
}

// SawOtherInstall notes that another installation came with the machine's token.
func (hs *Hosts) SawOtherInstall(name string) {
	hs.note(name, func(s *seen) { s.installMismatch = true })
}

func (hs *Hosts) note(name string, change func(*seen)) {
	hs.mu.Lock()
	defer hs.mu.Unlock()

	s := hs.seen[name]
	change(&s)
	hs.seen[name] = s
}

// List returns every machine, revoked ones included, sorted by name.
func (hs *Hosts) List() []api.Host {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	out := make([]api.Host, 0, len(hs.byName))
	for name, r := range hs.byName {
		out = append(out, view(r, hs.seen[name]))
	}

	slices.SortFunc(out, func(a, b api.Host) int { return strings.Compare(a.Name, b.Name) })

	return out
}

// View returns one machine as the API shows it.
func (hs *Hosts) View(name string) api.Host {
	hs.mu.RLock()
	defer hs.mu.RUnlock()

	return view(hs.byName[name], hs.seen[name])
}

func view(r Record, s seen) api.Host {
	h := api.Host{
		Name: r.Name, Reach: api.HostUnknown, Version: r.Version, Protocol: s.protocol, SSH: r.SSH,
		Projects: append([]string{}, r.Projects...), Attention: []api.HostAttention{}, Warnings: []string{},
	}

	switch {
	case r.Revoked:
		h.Reach = api.HostRevoked
	case r.InstallID == "":
		h.Reach = api.HostNeverJoined
	case s.incompatible:
		h.Reach = api.HostIncompatible
	}

	if s.installMismatch {
		h.Warnings = append(h.Warnings, api.HostWarnInstallMismatch)
	}

	return h
}

type hostKey struct{}

// WithHost marks a call as coming from a machine that proved who it is.
func WithHost(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, hostKey{}, name)
}

// CallingHost is the machine behind a call, or "" when nobody checked.
func CallingHost(ctx context.Context) string {
	name, _ := ctx.Value(hostKey{}).(string)

	return name
}
