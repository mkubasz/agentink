// Package domain is the ink context: the readers, their access, what they
// send back and what the worker made of it (ADR 0001).
package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Event types the context emits about devices.
const (
	EventDeviceAdded   = "DeviceAdded"
	EventDeviceRevoked = "DeviceRevoked"
)

// Device kinds. A reader (an e-ink tablet) signs in to the WebDAV share with its name and
// token; a client (a shell or a tablet application) presents its token as a bearer on the
// remote listener. Each authenticator accepts one kind only (ADR 0068).
const (
	KindReader = "reader"
	KindClient = "client"
)

// DefaultClientProfile is the profile a client device gets when none is given.
const DefaultClientProfile = "shell"

// HubProject is the project slug under which hub-wide events (devices) are
// logged: they belong to no repository.
const HubProject = "hub"

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Errors of the device lifecycle.
var (
	ErrBadName   = errors.New("agentink-cli: device name must be lowercase letters, digits and hyphens")
	ErrNotFound  = errors.New("agentink-cli: no such device")
	ErrExists    = errors.New("agentink-cli: a device with that name exists")
	ErrNoProject = errors.New("agentink-cli: a device needs at least one project")
	ErrBadKind   = errors.New("agentink-cli: device kind must be reader or client")
	// ErrBadScope says a scope is not made of slugs, or is given to a reader.
	ErrBadScope = errors.New("agentink-cli: a device scope needs a user and a profile (slugs) and belongs to a client")
	// ErrNoSuchProfile says a client was to be bound to a profile that does not exist.
	ErrNoSuchProfile = errors.New("agentink-cli: no such profile to bind the device to")
)

// Added is the payload of DeviceAdded. The token itself is never logged:
// only its hash.
type Added struct {
	Name string `json:"name"`
	// Kind is reader or client; an event written before kinds existed has none and is a reader.
	Kind      string   `json:"kind,omitempty"`
	Profile   string   `json:"profile"`
	TokenHash string   `json:"token_hash"`
	Projects  []string `json:"projects"`
	// Scope binds a client token to a user and tenancy profile (INK-69 H6). An event written before
	// scopes has none and replays as the default scope.
	Scope *api.DeviceScope `json:"scope,omitempty"`
}

// Validate checks a registration.
func (a *Added) Validate() error {
	if !nameRe.MatchString(a.Name) {
		return fmt.Errorf("%w: %q", ErrBadName, a.Name)
	}

	switch a.Kind {
	case "", KindReader:
		a.Kind = KindReader

		if a.Scope != nil {
			return ErrBadScope
		}

		if len(a.Projects) == 0 {
			return ErrNoProject
		}

		if a.Profile == "" {
			a.Profile = "supernote-manta"
		}
	case KindClient:
		if a.Profile == "" {
			a.Profile = DefaultClientProfile
		}

		if err := a.normalizeScope(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: %q", ErrBadKind, a.Kind)
	}

	sort.Strings(a.Projects)

	return nil
}

// DefaultScope is what a client bound to nothing is bound to.
func DefaultScope() api.DeviceScope {
	d := tenancy.DefaultScope()

	return api.DeviceScope{User: d.User, Profile: d.Profile}
}

// normalizeScope fills the user of a scope that names only a profile and checks the slugs. A client
// with no scope stays without one: it replays as the default scope.
func (a *Added) normalizeScope() error {
	if a.Scope == nil {
		return nil
	}

	if a.Scope.User == "" {
		a.Scope.User = tenancy.DefaultUser
	}

	if a.Scope.Profile == "" {
		a.Scope.Profile = tenancy.DefaultProfile
	}

	if err := (tenancy.Scope{User: a.Scope.User, Profile: a.Scope.Profile}).Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrBadScope, err)
	}

	return nil
}

// NewToken returns a fresh device token and its hash. The token is shown to
// the owner once, typed into the reader's WebDAV client as the password, and
// never stored in clear.
func NewToken() (token, hash string, err error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("agentink-cli: token: %w", err)
	}

	token = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)

	return token, HashToken(token), nil
}

// HashToken is sha256 in hex: what the log and the projection keep.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// Devices is the projection of every device the hub knows.
type Devices struct {
	mu   sync.RWMutex
	byID map[string]api.Device
	hash map[string]string // name -> token hash

	hookMu sync.Mutex
	hooks  map[uint64]func(name string)
	nextID uint64
}

// NewDevices returns an empty projection.
func NewDevices() *Devices { return &Devices{byID: map[string]api.Device{}, hash: map[string]string{}} }

// Apply folds DeviceAdded and DeviceRevoked. The revocation hooks run after the projection
// changed and its lock is released.
func (ds *Devices) Apply(e eventlog.Envelope) error {
	revoked, err := ds.fold(e)
	if err != nil {
		return err
	}

	if revoked != "" {
		ds.fireRevoked(revoked)
	}

	return nil
}

// fold applies one event and returns the name of a device this event just revoked.
func (ds *Devices) fold(e eventlog.Envelope) (string, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	switch e.Type {
	case EventDeviceAdded:
		var a Added
		if err := json.Unmarshal(e.Data, &a); err != nil {
			return "", fmt.Errorf("agentink-cli: bad %s in %s: %w", e.Type, e.ID, err)
		}

		if a.Kind == "" {
			a.Kind = KindReader
		}

		d := api.Device{Name: a.Name, Kind: a.Kind, Profile: a.Profile, Projects: a.Projects, AddedAt: e.At}

		switch {
		case a.Scope != nil:
			sc := *a.Scope
			d.Scope = &sc
		case d.Kind == KindClient:
			def := DefaultScope() // a token made before scopes is bound to the default profile (Q29 = A)
			d.Scope = &def
		}

		ds.byID[a.Name] = d
		ds.hash[a.Name] = a.TokenHash
	case EventDeviceRevoked:
		var r struct {
			Name string `json:"name"`
		}

		if err := json.Unmarshal(e.Data, &r); err != nil {
			return "", fmt.Errorf("agentink-cli: bad %s in %s: %w", e.Type, e.ID, err)
		}

		if d, ok := ds.byID[r.Name]; ok && d.RevokedAt == nil {
			at := e.At
			d.RevokedAt = &at
			ds.byID[r.Name] = d
			delete(ds.hash, r.Name)

			return r.Name, nil
		}
	}

	return "", nil
}

// OnRevoked registers fn to be called with the device name each time a device is revoked.
// fn runs on the goroutine that applied the event, after the projection changed and with no
// lock held, so it may read the projection; it must not block. The returned function removes
// the hook and is safe to call more than once. The session channel and the remote listener
// use it to end what a revoked device still holds open (ADR 0068).
func (ds *Devices) OnRevoked(fn func(name string)) (cancel func()) {
	ds.hookMu.Lock()
	defer ds.hookMu.Unlock()

	if ds.hooks == nil {
		ds.hooks = map[uint64]func(string){}
	}

	ds.nextID++
	id := ds.nextID
	ds.hooks[id] = fn

	return func() {
		ds.hookMu.Lock()
		defer ds.hookMu.Unlock()

		delete(ds.hooks, id)
	}
}

func (ds *Devices) fireRevoked(name string) {
	ds.hookMu.Lock()
	fns := make([]func(string), 0, len(ds.hooks))

	for _, fn := range ds.hooks {
		fns = append(fns, fn)
	}
	ds.hookMu.Unlock()

	for _, fn := range fns {
		fn(name)
	}
}

// Get returns one device.
func (ds *Devices) Get(name string) (api.Device, bool) {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	d, ok := ds.byID[name]

	return d, ok
}

// List returns every device, revoked ones included, sorted by name.
func (ds *Devices) List() []api.Device {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	out := make([]api.Device, 0, len(ds.byID))
	for _, d := range ds.byID {
		out = append(out, d)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// Authenticate checks a WebDAV login: the device name and its token. A
// revoked device never authenticates.
func (ds *Devices) Authenticate(name, token string) (api.Device, bool) {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	want, ok := ds.hash[name]
	if !ok {
		return api.Device{}, false
	}

	got := HashToken(token)
	if subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		return api.Device{}, false
	}

	d := ds.byID[name]
	if d.RevokedAt != nil || d.Kind != KindReader {
		return api.Device{}, false
	}

	return d, true
}

// AuthenticateBearer checks a remote client's token and returns its device. Only a
// non-revoked device of kind client matches. Every stored hash is compared in constant
// time, so the answer does not depend on which device the token is near.
func (ds *Devices) AuthenticateBearer(token string) (api.Device, bool) {
	if token == "" {
		return api.Device{}, false
	}

	got := []byte(HashToken(token))

	ds.mu.RLock()
	defer ds.mu.RUnlock()

	var (
		found string
		match bool
	)

	for name, want := range ds.hash {
		if subtle.ConstantTimeCompare([]byte(want), got) == 1 {
			found, match = name, true
		}
	}

	if !match {
		return api.Device{}, false
	}

	d := ds.byID[found]
	if d.RevokedAt != nil || d.Kind != KindClient {
		return api.Device{}, false
	}

	return d, true
}

// ActiveClients counts the non-revoked client devices: what the remote listener needs at
// least one of before it binds off loopback.
func (ds *Devices) ActiveClients() int {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	n := 0

	for _, d := range ds.byID {
		if d.Kind == KindClient && d.RevokedAt == nil {
			n++
		}
	}

	return n
}

// Allowed says whether the device may see a project's folder.
func Allowed(d api.Device, project string) bool {
	for _, p := range d.Projects {
		if p == project {
			return true
		}
	}

	return false
}

// Now is the clock the slices use; tests replace it.
var Now = time.Now
