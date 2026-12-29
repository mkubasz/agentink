package app

import (
	"log/slog"
	"net/http"
	"sync"

	"github.com/mkubasz/agentink/internal/accounts"
	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	hostsmodule "github.com/mkubasz/agentink/internal/hosts/module"
	inkdomain "github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/layout"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
	"github.com/mkubasz/agentink/internal/platform/webdav"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

// HostRuntime is what every profile of the hub shares (INK-69, ADR 0070): process
// configuration and lifecycle, routes and listeners, the device registry and
// tokens, the session hub, agent runners, catalogs and credential vaults, and the
// registry of enrolled machines. Stateless handlers (workspace, resume) live here
// too; they take paths from the profile of the call (Clarify Q10).
type HostRuntime struct {
	cfg     config.Config
	version string
	logger  *slog.Logger

	onClose func(step string) // tests only: records the order Close stops things in

	closeOnce sync.Once
	closeErr  error

	// instance is the log of the instance (INK-69 H2c): the hub project's devices and
	// machines, shared by every profile, and hostBus is its small bus. The projections of
	// devices and hosts are subscribed to hostBus; a profile's bus never carries them.
	instancePaths layout.Instance
	instance      *eventlog.Store
	hostBus       *bus.Bus

	mux       *http.ServeMux
	webMux    *http.ServeMux
	health    *httpapi.HealthHandler
	render    string // "on", or why rendering is off
	webdavURL string // what readers use, or why the share is off
	httpURL   string // local browser panel URL, or "off"
	share     *webdav.Handler

	bearerMu   sync.Mutex
	bearer     *httpapi.Bearer
	sessionsMu sync.Mutex
	sessions   *session.Hub
	devices    *inkdomain.Devices // projected from the instance's bus

	accounts *accounts.Service // the profiles of the instance (INK-69 H5)

	// runtimes opens a profile's runtime on first use and closes idle ones; feeds maps the scope of
	// every open profile to its event store for the session channel's feed (INK-69 H7).
	runtimes *tenancy.Registry[*ProfileRuntime]
	feeds    sync.Map

	runtime       agentruntime.Runtime
	agentRefs     *agentruntime.Refs
	agentProfiles *agentprofiles.Catalog
	skills        *agentprofiles.SkillsCatalog
	scoutVault    *scoutdomain.EquipmentVault
	stewardVault  *stewardvault.Vault

	hosts       *hostsdomain.Hosts // projected from the instance's bus
	hostsModule *hostsmodule.Module
	enroll      *enrollhost.Handler
	hostAddr    string // the machines' port, empty when it is off
}
